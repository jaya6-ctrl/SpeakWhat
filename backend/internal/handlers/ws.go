package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"speakwhat/internal/auth"
	"speakwhat/internal/config"
	"speakwhat/internal/livekit"
)

type Hub struct {
	db           *pgxpool.Pool
	rdb          *redis.Client
	cfg          config.Config
	muter        livekit.ParticipantMuter
	wg           sync.WaitGroup
	shuttingDown atomic.Bool
	mu           sync.RWMutex
	moderationMu sync.Mutex
	rooms        map[string]map[*Client]bool
	hosts        map[string]string
	muted        map[string]map[string]bool
	voiceMuted   map[string]map[string]bool
}

type Client struct {
	hub      *Hub
	conn     *websocket.Conn
	send     chan []byte
	kickCh   chan string
	userID   string
	username string
	nickname string
	nameMu   sync.RWMutex
	roomID   string
	kicked   atomic.Bool
	done     chan struct{}
	closeOne sync.Once
}

type wsIncoming struct {
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload"`
}

type wsOutgoing struct {
	Type    string `json:"type"`
	Payload any    `json:"payload"`
}

type historyMessage struct {
	ID        string    `json:"id"`
	UserID    string    `json:"user_id"`
	Nickname  string    `json:"nickname"`
	Type      string    `json:"type"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
}

type systemMessage struct {
	ID        string    `json:"id"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
}

type presenceUser struct {
	UserID     string `json:"user_id"`
	Nickname   string `json:"nickname"`
	Role       string `json:"role"`
	Muted      bool   `json:"muted"`
	VoiceMuted bool   `json:"voice_muted"`
}

type presencePayload struct {
	OnlineCount int            `json:"online_count"`
	HostID      string         `json:"host_user_id"`
	Users       []presenceUser `json:"users"`
}

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
}

func NewHub(db *pgxpool.Pool, rdb *redis.Client, cfg config.Config, muter livekit.ParticipantMuter) *Hub {
	return &Hub{
		db:         db,
		rdb:        rdb,
		cfg:        cfg,
		muter:      muter,
		rooms:      make(map[string]map[*Client]bool),
		hosts:      make(map[string]string),
		muted:      make(map[string]map[string]bool),
		voiceMuted: make(map[string]map[string]bool),
	}
}

func (h *Hub) ServeWS(c *gin.Context) {
	claims, err := auth.ParseToken(h.cfg.JWTSecret, c.Query("token"))
	if err != nil || claims.RoomID == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid room token"})
		return
	}
	h.moderationMu.Lock()
	joining := true
	defer func() {
		if joining {
			h.moderationMu.Unlock()
		}
	}()
	loadCtx, loadCancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
	var maxParticipants int
	var nickname string
	if err := h.db.QueryRow(loadCtx, `SELECT r.max_participants,u.nickname FROM rooms r JOIN users u ON u.id=$2 WHERE r.id=$1 AND r.status='active'`, claims.RoomID, claims.UserID).Scan(&maxParticipants, &nickname); err != nil {
		loadCancel()
		if errors.Is(err, pgx.ErrNoRows) {
			// A browser cannot inspect a failed handshake body. An authenticated
			// expired room session receives a terminal close without joining.
			if conn, upgradeErr := upgrader.Upgrade(c.Writer, c.Request, nil); upgradeErr == nil {
				_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "房间不存在"), time.Now().Add(time.Second))
				_ = conn.Close()
			}
		} else {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "暂时无法检查房间状态"})
		}
		return
	}
	err = h.loadModeration(loadCtx, claims.RoomID, claims.UserID)
	loadCancel()
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "load room permissions"})
		return
	}

	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}

	// Join registration is serialized by moderationMu. In the single-instance
	// deployment, live connections count accounts rather than browser tabs.
	if !h.hasUser(claims.RoomID, claims.UserID) && h.onlineUsersCount(claims.RoomID) >= maxParticipants {
		_ = conn.WriteMessage(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "房间已满"))
		_ = conn.Close()
		return
	}

	client := &Client{
		hub:      h,
		conn:     conn,
		send:     make(chan []byte, 32),
		kickCh:   make(chan string, 1),
		done:     make(chan struct{}),
		userID:   claims.UserID,
		username: claims.Username,
		nickname: nickname,
		roomID:   claims.RoomID,
	}

	h.register(client)
	h.wg.Add(1)

	loadCtx, loadCancel = context.WithTimeout(context.Background(), 3*time.Second)
	_, _ = h.loadHost(loadCtx, client.roomID)
	h.moderationMu.Unlock()
	joining = false
	loadCancel()

	h.sendHistory(client)
	h.broadcastPresence(client.roomID)
	h.broadcastSystem(client.roomID, client.displayName()+" 进入房间")

	go client.writePump()
	client.readPump()
}

func (h *Hub) register(c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.rooms[c.roomID] == nil {
		h.rooms[c.roomID] = make(map[*Client]bool)
	}
	h.rooms[c.roomID][c] = true
}

func (h *Hub) unregister(c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if clients, ok := h.rooms[c.roomID]; ok {
		delete(clients, c)
		if len(clients) == 0 {
			delete(h.rooms, c.roomID)
		}
	}
}

func (h *Hub) loadHost(ctx context.Context, roomID string) (string, error) {
	var host string
	if err := h.db.QueryRow(ctx, `SELECT host_user_id FROM rooms WHERE id = $1`, roomID).Scan(&host); err != nil {
		return "", err
	}
	h.mu.Lock()
	h.hosts[roomID] = host
	h.mu.Unlock()
	return host, nil
}

func (h *Hub) hostOf(ctx context.Context, roomID string) (string, error) {
	h.mu.RLock()
	host, ok := h.hosts[roomID]
	h.mu.RUnlock()
	if ok {
		return host, nil
	}
	return h.loadHost(ctx, roomID)
}

func (h *Hub) isHost(ctx context.Context, roomID, userID string) bool {
	host, err := h.hostOf(ctx, roomID)
	return err == nil && host == userID
}

func (h *Hub) isMuted(roomID, userID string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.muted[roomID] != nil && h.muted[roomID][userID]
}

func (h *Hub) setMuted(roomID, userID string, muted bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.muted[roomID] == nil {
		h.muted[roomID] = make(map[string]bool)
	}
	if muted {
		h.muted[roomID][userID] = true
	} else {
		delete(h.muted[roomID], userID)
	}
}

func (h *Hub) isVoiceMuted(roomID, userID string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.voiceMuted[roomID] != nil && h.voiceMuted[roomID][userID]
}

func (h *Hub) setVoiceMuted(roomID, userID string, muted bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.voiceMuted[roomID] == nil {
		h.voiceMuted[roomID] = make(map[string]bool)
	}
	if muted {
		h.voiceMuted[roomID][userID] = true
	} else {
		delete(h.voiceMuted[roomID], userID)
	}
}

func (h *Hub) broadcast(roomID string, msg wsOutgoing) {
	h.mu.RLock()
	targets := make([]*Client, 0, len(h.rooms[roomID]))
	for c := range h.rooms[roomID] {
		targets = append(targets, c)
	}
	h.mu.RUnlock()

	data, err := json.Marshal(msg)
	if err != nil {
		return
	}
	for _, c := range targets {
		select {
		case c.send <- data:
		default:
		}
	}
}

func (h *Hub) broadcastPresence(roomID string) {
	h.mu.RLock()
	host := h.hosts[roomID]
	clients := h.rooms[roomID]
	users := make([]presenceUser, 0, len(clients))
	seen := map[string]bool{}
	for c := range clients {
		if c.kicked.Load() || seen[c.userID] {
			continue
		}
		seen[c.userID] = true
		role := "participant"
		if c.userID == host {
			role = "host"
		}
		muted := h.muted[roomID] != nil && h.muted[roomID][c.userID]
		voiceMuted := h.voiceMuted[roomID] != nil && h.voiceMuted[roomID][c.userID]
		users = append(users, presenceUser{
			UserID:     c.userID,
			Nickname:   c.displayName(),
			Role:       role,
			Muted:      muted,
			VoiceMuted: voiceMuted,
		})
	}
	h.mu.RUnlock()

	h.broadcast(roomID, wsOutgoing{
		Type: "presence",
		Payload: presencePayload{
			OnlineCount: len(users),
			HostID:      host,
			Users:       users,
		},
	})
}

func (h *Hub) broadcastSystem(roomID, content string) {
	h.broadcast(roomID, wsOutgoing{
		Type: "system",
		Payload: systemMessage{
			ID:        uuid.NewString(),
			Content:   content,
			CreatedAt: time.Now().UTC(),
		},
	})
}

// Close 关闭所有 WebSocket 连接并等待其清理完成，供服务停机时调用。
func (h *Hub) Close() {
	h.shuttingDown.Store(true)

	h.mu.RLock()
	var clients []*Client
	for _, roomClients := range h.rooms {
		for c := range roomClients {
			clients = append(clients, c)
		}
	}
	h.mu.RUnlock()

	for _, c := range clients {
		_ = c.conn.Close()
	}
	h.wg.Wait()
}

func (h *Hub) nicknameOf(roomID, userID string) string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.rooms[roomID] {
		if c.userID == userID {
			return c.displayName()
		}
	}
	return "用户"
}

func (h *Hub) hasUser(roomID, userID string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.rooms[roomID] {
		if c.userID == userID && !c.kicked.Load() {
			return true
		}
	}
	return false
}

func (c *Client) operationError(message string) {
	c.sendOutgoing(wsOutgoing{Type: "operation_error", Payload: map[string]string{"message": message}})
}

func (h *Hub) kick(roomID, targetUserID string) {
	h.mu.RLock()
	var targets []*Client
	nickname := "用户"
	for c := range h.rooms[roomID] {
		if c.userID == targetUserID {
			targets = append(targets, c)
			nickname = c.displayName()
		}
	}
	h.mu.RUnlock()

	for _, c := range targets {
		c.kicked.Store(true)
		select {
		case c.kickCh <- "你已被移出房间":
		default:
		}
	}
	h.broadcastSystem(roomID, fmt.Sprintf("%s 被移出房间", nickname))
}

func (h *Hub) transferHost(ctx context.Context, roomID, newHostID string) error {
	if _, err := h.db.Exec(ctx,
		`UPDATE rooms SET host_user_id = $1 WHERE id = $2`, newHostID, roomID,
	); err != nil {
		return err
	}
	h.mu.Lock()
	h.hosts[roomID] = newHostID
	h.mu.Unlock()
	h.broadcast(roomID, wsOutgoing{
		Type:    "host_changed",
		Payload: map[string]any{"host_user_id": newHostID},
	})
	h.broadcastSystem(roomID, fmt.Sprintf("房主已变更为 %s", h.nicknameOf(roomID, newHostID)))
	return nil
}

func (h *Hub) sendHistory(c *Client) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	rows, err := h.db.Query(ctx,
		`SELECT m.id, m.user_id, u.nickname, m.type, m.content, m.created_at
		 FROM messages m
		 JOIN users u ON u.id = m.user_id
		 WHERE m.room_id = $1
		 ORDER BY m.created_at DESC
		 LIMIT 50`,
		c.roomID,
	)
	if err != nil {
		log.Printf("load history for %s: %v", c.roomID, err)
		return
	}
	defer rows.Close()

	var history []historyMessage
	for rows.Next() {
		var m historyMessage
		if err := rows.Scan(&m.ID, &m.UserID, &m.Nickname, &m.Type, &m.Content, &m.CreatedAt); err != nil {
			log.Printf("scan history: %v", err)
			continue
		}
		history = append(history, m)
	}
	if len(history) > 0 {
		data, _ := json.Marshal(wsOutgoing{Type: "history", Payload: history})
		select {
		case c.send <- data:
		default:
		}
	}
}

func (c *Client) sendOutgoing(msg wsOutgoing) {
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}
	select {
	case c.send <- data:
	default:
	}
}

func (c *Client) readPump() {
	defer func() {
		c.hub.unregister(c)
		_ = c.conn.Close()
		if !c.hub.shuttingDown.Load() {
			c.hub.broadcastPresence(c.roomID)
			if !c.kicked.Load() {
				c.hub.broadcastSystem(c.roomID, c.displayName()+" 离开房间")
			}
		}
		c.closeOne.Do(func() { close(c.done) })
		c.hub.wg.Done()
	}()

	c.conn.SetReadLimit(16 * 1024)
	_ = c.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	c.conn.SetPongHandler(func(string) error {
		return c.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	})

	for {
		_, data, err := c.conn.ReadMessage()
		if err != nil {
			return
		}
		var in wsIncoming
		if err := json.Unmarshal(data, &in); err != nil {
			continue
		}
		c.handleIncoming(in)
	}
}

func (c *Client) writePump() {
	ticker := time.NewTicker(30 * time.Second)
	defer func() {
		ticker.Stop()
		_ = c.conn.Close()
	}()

	for {
		select {
		case <-c.done:
			return
		case reason := <-c.kickCh:
			_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			_ = c.conn.WriteMessage(websocket.CloseMessage,
				websocket.FormatCloseMessage(websocket.ClosePolicyViolation, reason))
			return
		case msg, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if !ok {
				_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

func (c *Client) handleIncoming(in wsIncoming) {
	if c.kicked.Load() {
		return
	}
	// Serialize authority checks with host transfers and media permission updates.
	if in.Type != "chat" {
		c.hub.moderationMu.Lock()
		defer c.hub.moderationMu.Unlock()
		if c.kicked.Load() {
			return
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	switch in.Type {
	case "voice_ready":
		muted := c.hub.isVoiceMuted(c.roomID, c.userID)
		if c.hub.muter == nil {
			c.operationError("语音服务尚未配置")
			return
		}
		if err := c.hub.muter.MuteParticipantAudio(ctx, c.roomID, c.userID, muted); err != nil {
			c.operationError("语音权限同步失败，请点击重试语音连接")
			return
		}
		c.sendOutgoing(wsOutgoing{Type: "voice_ready", Payload: map[string]bool{"muted": muted}})
	case "chat":
		if c.hub.isMuted(c.roomID, c.userID) {
			c.sendOutgoing(wsOutgoing{
				Type: "system",
				Payload: systemMessage{
					ID:        uuid.NewString(),
					Content:   "你已被禁言",
					CreatedAt: time.Now().UTC(),
				},
			})
			return
		}

		var p struct {
			Content string `json:"content"`
		}
		if err := json.Unmarshal(in.Payload, &p); err != nil {
			return
		}
		content := strings.TrimSpace(p.Content)
		if content == "" || len([]rune(content)) > 2000 {
			return
		}

		msgID := uuid.NewString()
		now := time.Now().UTC()
		_, err := c.hub.db.Exec(ctx,
			`INSERT INTO messages(id, room_id, user_id, type, content, created_at) VALUES($1, $2, $3, 'text', $4, $5)`,
			msgID, c.roomID, c.userID, content, now,
		)
		if err != nil {
			log.Printf("insert message: %v", err)
			return
		}
		c.hub.broadcast(c.roomID, wsOutgoing{
			Type: "chat",
			Payload: historyMessage{
				ID:        msgID,
				UserID:    c.userID,
				Nickname:  c.displayName(),
				Type:      "text",
				Content:   content,
				CreatedAt: now,
			},
		})

	case "kick":
		if !c.hub.isHost(ctx, c.roomID, c.userID) {
			return
		}
		var p struct {
			UserID string `json:"user_id"`
		}
		if err := json.Unmarshal(in.Payload, &p); err != nil || p.UserID == "" || p.UserID == c.userID {
			return
		}
		if !c.hub.hasUser(c.roomID, p.UserID) {
			c.operationError("该用户已离开房间")
			return
		}
		if c.hub.muter != nil {
			if err := c.hub.muter.MuteParticipantAudio(ctx, c.roomID, p.UserID, true); err != nil {
				c.operationError("移出失败：无法撤销该用户的语音权限，请重试")
				return
			}
		}
		c.hub.kick(c.roomID, p.UserID)

	case "mute":
		if !c.hub.isHost(ctx, c.roomID, c.userID) {
			return
		}
		var p struct {
			UserID string `json:"user_id"`
			Muted  bool   `json:"muted"`
		}
		if err := json.Unmarshal(in.Payload, &p); err != nil || p.UserID == "" || p.UserID == c.userID {
			return
		}
		if !c.hub.hasUser(c.roomID, p.UserID) {
			c.operationError("该用户已离开房间")
			return
		}
		if err := c.hub.storeModeration(ctx, c.roomID, p.UserID, false, p.Muted); err != nil {
			c.operationError("文字权限保存失败，请重试")
			return
		}
		c.hub.broadcastPresence(c.roomID)
		action := "禁言"
		if !p.Muted {
			action = "解除禁言"
		}
		c.hub.broadcastSystem(c.roomID, fmt.Sprintf("%s 已被%s", c.hub.nicknameOf(c.roomID, p.UserID), action))

	case "voice_mute":
		if !c.hub.isHost(ctx, c.roomID, c.userID) {
			return
		}
		var p struct {
			UserID string `json:"user_id"`
			Muted  bool   `json:"muted"`
		}
		if err := json.Unmarshal(in.Payload, &p); err != nil || p.UserID == "" || p.UserID == c.userID {
			return
		}
		if !c.hub.hasUser(c.roomID, p.UserID) {
			c.operationError("该用户已离开房间")
			return
		}
		if c.hub.muter == nil {
			c.operationError("语音服务尚未配置")
			return
		}
		if err := c.hub.muter.MuteParticipantAudio(ctx, c.roomID, p.UserID, p.Muted); err != nil {
			log.Printf("voice mute %s: %v", p.UserID, err)
			c.sendOutgoing(wsOutgoing{
				Type: "system",
				Payload: systemMessage{
					ID:        uuid.NewString(),
					Content:   "语音权限操作失败，请确认对方语音连接正常后重试",
					CreatedAt: time.Now().UTC(),
				},
			})
			return
		}
		if err := c.hub.storeModeration(ctx, c.roomID, p.UserID, true, p.Muted); err != nil {
			_ = c.hub.muter.MuteParticipantAudio(ctx, c.roomID, p.UserID, c.hub.isVoiceMuted(c.roomID, p.UserID))
			c.operationError("语音权限保存失败，请重试")
			return
		}
		action := "禁麦"
		if !p.Muted {
			action = "解除禁麦"
		}
		c.hub.broadcastPresence(c.roomID)
		c.hub.broadcastSystem(c.roomID, fmt.Sprintf("%s 已被%s", c.hub.nicknameOf(c.roomID, p.UserID), action))

	case "transfer_host":
		if !c.hub.isHost(ctx, c.roomID, c.userID) {
			return
		}
		var p struct {
			UserID string `json:"user_id"`
		}
		if err := json.Unmarshal(in.Payload, &p); err != nil || p.UserID == "" || p.UserID == c.userID {
			return
		}
		if !c.hub.hasUser(c.roomID, p.UserID) {
			c.operationError("该用户已离开房间")
			return
		}
		if c.hub.isMuted(c.roomID, p.UserID) || c.hub.isVoiceMuted(c.roomID, p.UserID) {
			c.operationError("请先解除该成员的文字禁言和语音禁麦，再转交房主")
			return
		}
		if err := c.hub.transferHost(ctx, c.roomID, p.UserID); err != nil {
			log.Printf("transfer host: %v", err)
		}

	default:
		// 未知消息类型忽略。
	}
}
