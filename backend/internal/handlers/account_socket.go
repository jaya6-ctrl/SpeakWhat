package handlers

import (
	"context"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/redis/go-redis/v9"
	"speakwhat/internal/auth"
	"strconv"
	"sync/atomic"
	"time"
)

type accountClient struct {
	conn    *websocket.Conn
	send    chan []byte
	done    chan struct{}
	seen    atomic.Int64
	session string
}

func (s *SocialHandler) push(user string, event any) {
	data, _ := json.Marshal(event)
	s.mu.RLock()
	defer s.mu.RUnlock()
	for client := range s.clients[user] {
		select {
		case client.send <- data:
		default:
			client.conn.Close()
		}
	}
}
func (s *SocialHandler) isOnline(user string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for client := range s.clients[user] {
		if time.Now().Unix()-client.seen.Load() < 70 {
			return true
		}
	}
	return false
}
func (s *SocialHandler) notifyFriends(user string, force bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if !force {
		var visibility string
		if s.db.QueryRow(ctx, `SELECT visibility FROM users WHERE id=$1`, user).Scan(&visibility) != nil || visibility == "invisible" {
			return
		}
	}
	rows, err := s.db.Query(ctx, `SELECT CASE WHEN user_a=$1 THEN user_b ELSE user_a END FROM friendships WHERE (user_a=$1 OR user_b=$1) AND status='accepted'`, user)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var peer string
		if rows.Scan(&peer) == nil {
			s.push(peer, gin.H{"type": "contacts_changed"})
		}
	}
}
func (s *SocialHandler) ServeAccountWS(c *gin.Context) {
	claims, err := auth.ParseToken(s.cfg.JWTSecret, c.Query("token"))
	if err != nil || claims.RoomID != "" {
		c.JSON(401, gin.H{"error": "登录已过期"})
		return
	}
	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	client := &accountClient{conn: conn, send: make(chan []byte, 32), done: make(chan struct{}), session: uuid.NewString()}
	client.seen.Store(time.Now().Unix())
	user := claims.UserID
	heartbeat := func() {
		client.seen.Store(time.Now().Unix())
		if s.rdb != nil {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			key := "account-presence:" + user
			pipe := s.rdb.Pipeline()
			pipe.ZRemRangeByScore(ctx, key, "-inf", strconv.FormatInt(time.Now().Unix(), 10))
			pipe.ZAdd(ctx, key, redis.Z{Score: float64(time.Now().Add(70 * time.Second).Unix()), Member: client.session})
			pipe.Expire(ctx, key, 90*time.Second)
			_, _ = pipe.Exec(ctx)
		}
	}
	s.mu.Lock()
	if s.clients[user] == nil {
		s.clients[user] = map[*accountClient]bool{}
	}
	s.clients[user][client] = true
	s.mu.Unlock()
	heartbeat()
	s.notifyFriends(user, false)
	defer func() {
		close(client.done)
		conn.Close()
		s.mu.Lock()
		delete(s.clients[user], client)
		if len(s.clients[user]) == 0 {
			delete(s.clients, user)
		}
		s.mu.Unlock()
		if s.rdb != nil {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			s.rdb.ZRem(ctx, "account-presence:"+user, client.session)
			cancel()
		}
		s.notifyFriends(user, false)
	}()
	conn.SetReadLimit(2048)
	conn.SetReadDeadline(time.Now().Add(65 * time.Second))
	conn.SetPongHandler(func(string) error { heartbeat(); return conn.SetReadDeadline(time.Now().Add(65 * time.Second)) })
	go func() {
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		defer conn.Close()
		for {
			select {
			case <-client.done:
				return
			case data := <-client.send:
				conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
				if conn.WriteMessage(websocket.TextMessage, data) != nil {
					return
				}
			case <-ticker.C:
				if claims.ExpiresAt != nil && time.Now().After(claims.ExpiresAt.Time) {
					conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4001, "登录已过期"), time.Now().Add(time.Second))
					return
				}
				conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
				if conn.WriteMessage(websocket.PingMessage, nil) != nil {
					return
				}
			}
		}
	}()
	for {
		if _, _, err = conn.ReadMessage(); err != nil {
			return
		}
	}
}
func (s *SocialHandler) Close() {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, clients := range s.clients {
		for client := range clients {
			client.conn.Close()
		}
	}
}
func (h *Hub) refreshNickname(user, name string) {
	h.mu.Lock()
	rooms := map[string]bool{}
	for room, clients := range h.rooms {
		for c := range clients {
			if c.userID == user {
				c.nameMu.Lock()
				c.nickname = name
				c.nameMu.Unlock()
				rooms[room] = true
			}
		}
	}
	h.mu.Unlock()
	for room := range rooms {
		h.broadcastPresence(room)
	}
}
func (c *Client) displayName() string { c.nameMu.RLock(); defer c.nameMu.RUnlock(); return c.nickname }
