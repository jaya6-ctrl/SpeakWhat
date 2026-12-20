package handlers

import (
	"bytes"
	"context"
	"encoding/base64"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"image"
	_ "image/jpeg"
	"image/png"
	"net/http"
	"sort"
	"speakwhat/internal/config"
	"strconv"
	"strings"
	"sync"
	"time"
)

type SocialHandler struct {
	db      *pgxpool.Pool
	rdb     *redis.Client
	cfg     config.Config
	hub     *Hub
	mu      sync.RWMutex
	clients map[string]map[*accountClient]bool
}

func NewSocialHandler(db *pgxpool.Pool, rdb *redis.Client, cfg config.Config, hub *Hub) *SocialHandler {
	return &SocialHandler{db: db, rdb: rdb, cfg: cfg, hub: hub, clients: map[string]map[*accountClient]bool{}}
}

type Profile struct {
	ID         string `json:"id"`
	Username   string `json:"username"`
	Nickname   string `json:"nickname"`
	Bio        string `json:"bio"`
	Avatar     string `json:"avatar"`
	Visibility string `json:"visibility,omitempty"`
}

func (s *SocialHandler) Me(c *gin.Context) {
	var p Profile
	err := s.db.QueryRow(c.Request.Context(), `SELECT id,username,nickname,bio,avatar,visibility FROM users WHERE id=$1`, currentUser(c)).Scan(&p.ID, &p.Username, &p.Nickname, &p.Bio, &p.Avatar, &p.Visibility)
	if err != nil {
		c.JSON(404, gin.H{"error": "账号不存在"})
		return
	}
	c.JSON(200, p)
}
func (s *SocialHandler) Profile(c *gin.Context) {
	id := c.Param("id")
	if !validID(c, id) {
		return
	}
	var p Profile
	err := s.db.QueryRow(c.Request.Context(), `SELECT id,username,nickname,bio,avatar FROM users WHERE id=$1`, id).Scan(&p.ID, &p.Username, &p.Nickname, &p.Bio, &p.Avatar)
	if err != nil {
		c.JSON(404, gin.H{"error": "用户不存在"})
		return
	}
	c.JSON(200, p)
}
func sanitizeAvatar(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if len(raw) > 90000 {
		return "", http.ErrContentLength
	}
	parts := strings.SplitN(raw, ",", 2)
	if len(parts) != 2 || (parts[0] != "data:image/png;base64" && parts[0] != "data:image/jpeg;base64") {
		return "", http.ErrNotSupported
	}
	b, err := base64.StdEncoding.DecodeString(parts[1])
	if err != nil {
		return "", err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width > 512 || cfg.Height > 512 || cfg.Width < 1 || cfg.Height < 1 {
		return "", http.ErrContentLength
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err = png.Encode(&buf, img); err != nil {
		return "", err
	}
	if buf.Len() > 65536 {
		return "", http.ErrContentLength
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}
func (s *SocialHandler) UpdateMe(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 100000)
	var p struct {
		Nickname   *string `json:"nickname"`
		Bio        *string `json:"bio"`
		Avatar     *string `json:"avatar"`
		Visibility *string `json:"visibility"`
	}
	if c.ShouldBindJSON(&p) != nil || (p.Nickname != nil && (len([]rune(strings.TrimSpace(*p.Nickname))) < 1 || len([]rune(*p.Nickname)) > 32)) || (p.Bio != nil && len([]rune(*p.Bio)) > 160) || (p.Visibility != nil && *p.Visibility != "online" && *p.Visibility != "invisible") {
		c.JSON(400, gin.H{"error": "昵称需 1–32 字，简介最多 160 字，请选择有效在线状态"})
		return
	}
	if p.Avatar != nil {
		avatar, err := sanitizeAvatar(*p.Avatar)
		if err != nil {
			c.JSON(400, gin.H{"error": "头像需为不超过 512 像素的小型 PNG/JPEG 图片"})
			return
		}
		p.Avatar = &avatar
	}
	if p.Nickname != nil {
		*p.Nickname = strings.TrimSpace(*p.Nickname)
	}
	_, err := s.db.Exec(c.Request.Context(), `UPDATE users SET nickname=COALESCE($1,nickname),bio=COALESCE($2,bio),avatar=COALESCE($3,avatar),visibility=COALESCE($4,visibility) WHERE id=$5`, p.Nickname, p.Bio, p.Avatar, p.Visibility, currentUser(c))
	if err != nil {
		c.JSON(500, gin.H{"error": "保存资料失败"})
		return
	}
	if s.hub != nil && p.Nickname != nil {
		s.hub.refreshNickname(currentUser(c), *p.Nickname)
	}
	s.push(currentUser(c), gin.H{"type": "profile_changed"})
	s.notifyFriends(currentUser(c), true)
	s.Me(c)
}
func (s *SocialHandler) SearchUsers(c *gin.Context) {
	q := strings.TrimSpace(c.Query("q"))
	if len([]rune(q)) < 2 || len(q) > 80 {
		c.JSON(200, []Profile{})
		return
	}
	if !s.allow(c, "search", 30) {
		return
	}
	rows, err := s.db.Query(c.Request.Context(), `SELECT id,username,nickname,bio,avatar FROM users WHERE id<>$1 AND (username=$2 OR id::text=$2 OR strpos(lower(nickname),lower($2))>0) ORDER BY (username=$2) DESC,id LIMIT 20`, currentUser(c), q)
	if err != nil {
		c.JSON(500, gin.H{"error": "搜索失败"})
		return
	}
	defer rows.Close()
	out := []Profile{}
	for rows.Next() {
		var p Profile
		if rows.Scan(&p.ID, &p.Username, &p.Nickname, &p.Bio, &p.Avatar) != nil {
			c.JSON(500, gin.H{"error": "搜索失败"})
			return
		}
		out = append(out, p)
	}
	if rows.Err() != nil {
		c.JSON(500, gin.H{"error": "加载失败，请重试"})
		return
	}
	c.JSON(200, out)
}
func (s *SocialHandler) allow(c *gin.Context, kind string, limit int64) bool {
	if s.rdb == nil {
		return true
	}
	key := "social-rate:" + kind + ":" + currentUser(c)
	n, err := s.rdb.Incr(c.Request.Context(), key).Result()
	if err != nil {
		c.JSON(503, gin.H{"error": "服务暂不可用，请稍后重试"})
		return false
	}
	if n == 1 {
		s.rdb.Expire(c.Request.Context(), key, time.Minute)
	}
	if n > limit {
		c.JSON(429, gin.H{"error": "操作过于频繁，请稍后重试"})
		return false
	}
	return true
}

type Contact struct {
	Profile
	Status      string `json:"status"`
	RequestedBy string `json:"requested_by"`
	Online      bool   `json:"online"`
	Unread      int    `json:"unread"`
	Blocked     bool   `json:"blocked"`
	LastMessage string `json:"last_message"`
}

func (s *SocialHandler) Contacts(c *gin.Context) {
	user := currentUser(c)
	rows, err := s.db.Query(c.Request.Context(), `WITH peers AS (
 SELECT CASE WHEN user_a=$1 THEN user_b ELSE user_a END AS id FROM friendships WHERE user_a=$1 OR user_b=$1
 UNION SELECT blocked_id FROM user_blocks WHERE user_id=$1
 UNION SELECT receiver_id FROM direct_messages WHERE sender_id=$1
 UNION SELECT sender_id FROM direct_messages WHERE receiver_id=$1)
 SELECT u.id,u.username,u.nickname,u.bio,u.avatar,COALESCE(f.status,''),COALESCE(f.requested_by::text,''),u.visibility,
 EXISTS(SELECT 1 FROM user_blocks b WHERE b.user_id=$1 AND b.blocked_id=u.id),
 (SELECT count(*) FROM direct_messages m WHERE m.sender_id=u.id AND m.receiver_id=$1 AND m.id>COALESCE((SELECT last_read_id FROM dm_reads WHERE user_id=$1 AND peer_id=u.id),0)),
 COALESCE((SELECT content FROM direct_messages m WHERE (m.sender_id=$1 AND m.receiver_id=u.id) OR (m.sender_id=u.id AND m.receiver_id=$1) ORDER BY id DESC LIMIT 1),'')
 FROM peers JOIN users u ON u.id=peers.id LEFT JOIN friendships f ON f.user_a=LEAST($1::uuid,u.id) AND f.user_b=GREATEST($1::uuid,u.id) ORDER BY u.nickname,u.id`, user)
	if err != nil {
		c.JSON(500, gin.H{"error": "好友列表加载失败"})
		return
	}
	defer rows.Close()
	out := []Contact{}
	for rows.Next() {
		var p Contact
		var visibility string
		if err = rows.Scan(&p.ID, &p.Username, &p.Nickname, &p.Bio, &p.Avatar, &p.Status, &p.RequestedBy, &visibility, &p.Blocked, &p.Unread, &p.LastMessage); err != nil {
			c.JSON(500, gin.H{"error": "好友列表加载失败"})
			return
		}
		p.Online = p.Status == "accepted" && !p.Blocked && visibility == "online" && s.isOnline(p.ID)
		out = append(out, p)
	}
	if rows.Err() != nil {
		c.JSON(500, gin.H{"error": "加载失败，请重试"})
		return
	}
	c.JSON(200, out)
}
func pair(a, b string) (string, string) {
	ids := []string{a, b}
	sort.Strings(ids)
	return ids[0], ids[1]
}
func pairLock(ctx context.Context, tx pgx.Tx, a, b string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, a+":"+b)
	return err
}
func (s *SocialHandler) FriendAction(c *gin.Context) {
	user, target := currentUser(c), c.Param("id")
	if !validID(c, target) {
		return
	}
	target = uuid.MustParse(target).String()
	if user == target {
		c.JSON(400, gin.H{"error": "不能对自己执行此操作"})
		return
	}
	if !s.allow(c, "friend", 30) {
		return
	}
	a, b := pair(user, target)
	ctx := c.Request.Context()
	tx, err := s.db.Begin(ctx)
	if err != nil {
		c.JSON(500, gin.H{"error": "操作失败"})
		return
	}
	defer tx.Rollback(ctx)
	if pairLock(ctx, tx, a, b) != nil {
		c.JSON(500, gin.H{"error": "操作失败"})
		return
	}
	var exists bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id=$1)`, target).Scan(&exists)
	if err != nil || !exists {
		c.JSON(404, gin.H{"error": "用户不存在"})
		return
	}
	action := c.Param("action")
	var blocked bool
	if action == "request" || action == "accept" {
		if tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM user_blocks WHERE (user_id=$1 AND blocked_id=$2) OR (user_id=$2 AND blocked_id=$1))`, a, b).Scan(&blocked) != nil {
			c.JSON(500, gin.H{"error": "操作失败"})
			return
		}
		if blocked {
			c.JSON(403, gin.H{"error": "暂时无法建立好友关系"})
			return
		}
	}
	switch action {
	case "request":
		_, err = tx.Exec(ctx, `INSERT INTO friendships(user_a,user_b,requested_by,status) VALUES($1,$2,$3,'pending') ON CONFLICT DO NOTHING`, a, b, user)
	case "accept":
		result, e := tx.Exec(ctx, `UPDATE friendships SET status='accepted' WHERE user_a=$1 AND user_b=$2 AND status='pending' AND requested_by=$3`, a, b, target)
		err = e
		if err == nil && result.RowsAffected() == 0 {
			c.JSON(409, gin.H{"error": "好友申请已处理或不存在"})
			return
		}
	case "reject", "remove":
		_, err = tx.Exec(ctx, `DELETE FROM friendships WHERE user_a=$1 AND user_b=$2`, a, b)
	case "block":
		_, err = tx.Exec(ctx, `INSERT INTO user_blocks(user_id,blocked_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, user, target)
		if err == nil {
			_, err = tx.Exec(ctx, `DELETE FROM friendships WHERE user_a=$1 AND user_b=$2`, a, b)
		}
	case "unblock":
		_, err = tx.Exec(ctx, `DELETE FROM user_blocks WHERE user_id=$1 AND blocked_id=$2`, user, target)
	default:
		c.JSON(400, gin.H{"error": "未知操作"})
		return
	}
	if err != nil || tx.Commit(ctx) != nil {
		c.JSON(500, gin.H{"error": "操作失败"})
		return
	}
	s.push(user, gin.H{"type": "contacts_changed"})
	s.push(target, gin.H{"type": "contacts_changed"})
	c.JSON(200, gin.H{"ok": true})
}

type DirectMessage struct {
	ID       int64     `json:"id,string"`
	Sender   string    `json:"sender_id"`
	Receiver string    `json:"receiver_id"`
	ClientID string    `json:"client_id"`
	Content  string    `json:"content"`
	Created  time.Time `json:"created_at"`
}

func (s *SocialHandler) Messages(c *gin.Context) {
	peer := c.Param("id")
	if !validID(c, peer) {
		return
	}
	before, _ := strconv.ParseInt(c.Query("before"), 10, 64)
	rows, err := s.db.Query(c.Request.Context(), `SELECT id,sender_id,receiver_id,client_id,content,created_at FROM direct_messages WHERE ((sender_id=$1 AND receiver_id=$2) OR(sender_id=$2 AND receiver_id=$1)) AND ($3::bigint=0 OR id<$3) ORDER BY id DESC LIMIT 51`, currentUser(c), peer, before)
	if err != nil {
		c.JSON(500, gin.H{"error": "消息加载失败"})
		return
	}
	defer rows.Close()
	out := []DirectMessage{}
	for rows.Next() {
		var m DirectMessage
		if rows.Scan(&m.ID, &m.Sender, &m.Receiver, &m.ClientID, &m.Content, &m.Created) != nil {
			c.JSON(500, gin.H{"error": "消息加载失败"})
			return
		}
		out = append(out, m)
	}
	if rows.Err() != nil {
		c.JSON(500, gin.H{"error": "消息加载失败"})
		return
	}
	more := len(out) > 50
	if more {
		out = out[:50]
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	c.JSON(200, gin.H{"messages": out, "has_more": more})
}
func (s *SocialHandler) SendMessage(c *gin.Context) {
	peer, user := c.Param("id"), currentUser(c)
	if !validID(c, peer) {
		return
	}
	peer = uuid.MustParse(peer).String()
	var p struct {
		Content  string `json:"content"`
		ClientID string `json:"client_id"`
	}
	if c.ShouldBindJSON(&p) != nil || len([]rune(strings.TrimSpace(p.Content))) < 1 || len([]rune(p.Content)) > 2000 {
		c.JSON(400, gin.H{"error": "消息需为 1–2000 字"})
		return
	}
	if !validID(c, p.ClientID) {
		return
	}
	if !s.allow(c, "message", 60) {
		return
	}
	ctx := c.Request.Context()
	a, b := pair(user, peer)
	tx, err := s.db.Begin(ctx)
	if err != nil {
		c.JSON(500, gin.H{"error": "发送失败"})
		return
	}
	defer tx.Rollback(ctx)
	if pairLock(ctx, tx, a, b) != nil {
		c.JSON(500, gin.H{"error": "发送失败"})
		return
	}
	var allowed bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM friendships WHERE user_a=$1 AND user_b=$2 AND status='accepted') AND NOT EXISTS(SELECT 1 FROM user_blocks WHERE(user_id=$1 AND blocked_id=$2) OR(user_id=$2 AND blocked_id=$1))`, a, b).Scan(&allowed)
	if err != nil || !allowed {
		c.JSON(403, gin.H{"error": "仅好友可以互发消息，请先建立好友关系"})
		return
	}
	var m DirectMessage
	err = tx.QueryRow(ctx, `INSERT INTO direct_messages(sender_id,receiver_id,client_id,content) VALUES($1,$2,$3,$4) ON CONFLICT(sender_id,client_id) DO UPDATE SET client_id=EXCLUDED.client_id RETURNING id,sender_id,receiver_id,client_id,content,created_at`, user, peer, p.ClientID, strings.TrimSpace(p.Content)).Scan(&m.ID, &m.Sender, &m.Receiver, &m.ClientID, &m.Content, &m.Created)
	if err != nil {
		c.JSON(500, gin.H{"error": "发送失败，请重试"})
		return
	}
	if m.Receiver != peer || m.Content != strings.TrimSpace(p.Content) {
		c.JSON(409, gin.H{"error": "重复消息编号与原消息不一致"})
		return
	}
	if tx.Commit(ctx) != nil {
		c.JSON(500, gin.H{"error": "发送失败，请重试"})
		return
	}
	s.push(user, gin.H{"type": "message", "peer_id": peer})
	s.push(peer, gin.H{"type": "message", "peer_id": user})
	c.JSON(200, m)
}
func (s *SocialHandler) ReadMessages(c *gin.Context) {
	peer := c.Param("id")
	if !validID(c, peer) {
		return
	}
	var p struct {
		ID string `json:"last_read_id"`
	}
	if c.ShouldBindJSON(&p) != nil {
		c.JSON(400, gin.H{"error": "无效消息编号"})
		return
	}
	id, err := strconv.ParseInt(p.ID, 10, 64)
	if err != nil || id < 0 {
		c.JSON(400, gin.H{"error": "无效消息编号"})
		return
	}
	_, err = s.db.Exec(c.Request.Context(), `INSERT INTO dm_reads(user_id,peer_id,last_read_id) VALUES($1,$2,COALESCE((SELECT max(id) FROM direct_messages WHERE sender_id=$2 AND receiver_id=$1 AND id<=$3),0)) ON CONFLICT(user_id,peer_id) DO UPDATE SET last_read_id=GREATEST(dm_reads.last_read_id,EXCLUDED.last_read_id)`, currentUser(c), peer, id)
	if err != nil {
		c.JSON(500, gin.H{"error": "更新未读状态失败"})
		return
	}
	s.push(currentUser(c), gin.H{"type": "read_changed"})
	c.JSON(200, gin.H{"ok": true})
}
