package handlers

import (
	"context"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"net/http"
	"speakwhat/internal/auth"
	"strconv"
	"strings"
	"time"
)

func currentUser(c *gin.Context) string { return c.MustGet("claims").(*auth.Claims).UserID }
func pageOffset(c *gin.Context) int {
	n, _ := strconv.Atoi(c.Query("offset"))
	if n < 0 {
		return 0
	}
	if n > 100000 {
		return 100000
	}
	return n
}
func validID(c *gin.Context, id string) bool {
	if _, err := uuid.Parse(id); err != nil {
		c.JSON(400, gin.H{"error": "无效的编号"})
		return false
	}
	return true
}

type RoomCard struct {
	ID          string `json:"id"`
	Number      string `json:"room_number"`
	Name        string `json:"name"`
	Description string `json:"description"`
	HostID      string `json:"host_user_id"`
	HostName    string `json:"host_name"`
	CreatorID   string `json:"created_by_user_id"`
	Max         int    `json:"max_participants"`
	Status      string `json:"status"`
	HasPassword bool   `json:"has_password"`
	Favorite    bool   `json:"favorite"`
	Online      int    `json:"online"`
}

func (h *RoomHandler) List(c *gin.Context) {
	user := currentUser(c)
	q := strings.TrimSpace(c.Query("q"))
	if len([]rune(q)) > 80 {
		c.JSON(400, gin.H{"error": "搜索内容过长"})
		return
	}
	rows, err := h.db.Query(c.Request.Context(), `SELECT r.id,r.room_number,r.name,r.description,r.host_user_id,u.nickname,r.created_by_user_id,r.max_participants,r.status,r.password_hash IS NOT NULL,f.user_id IS NOT NULL
 FROM rooms r JOIN users u ON u.id=r.host_user_id LEFT JOIN room_favorites f ON f.room_id=r.id AND f.user_id=$1
 WHERE (r.status='active' OR ($3='favorites' AND f.user_id IS NOT NULL))
 AND ($3<>'favorites' OR f.user_id IS NOT NULL) AND ($3<>'mine' OR r.host_user_id=$1 OR r.created_by_user_id=$1)
 AND ($2='' OR r.room_number=$2 OR strpos(lower(r.name),lower($2))>0)
 ORDER BY r.created_at DESC,r.id LIMIT 25 OFFSET $4`, user, q, c.Query("scope"), pageOffset(c))
	if err != nil {
		c.JSON(500, gin.H{"error": "加载房间失败"})
		return
	}
	defer rows.Close()
	cards := []RoomCard{}
	for rows.Next() {
		var r RoomCard
		if err := rows.Scan(&r.ID, &r.Number, &r.Name, &r.Description, &r.HostID, &r.HostName, &r.CreatorID, &r.Max, &r.Status, &r.HasPassword, &r.Favorite); err != nil {
			c.JSON(500, gin.H{"error": "加载房间失败"})
			return
		}
		if h.hub != nil {
			r.Online = h.hub.onlineUsersCount(r.ID)
		}
		cards = append(cards, r)
	}
	if rows.Err() != nil {
		c.JSON(500, gin.H{"error": "加载房间失败"})
		return
	}
	more := len(cards) > 24
	if more {
		cards = cards[:24]
	}
	var count int
	if err := h.db.QueryRow(c.Request.Context(), `SELECT count(*) FROM rooms WHERE created_by_user_id=$1 AND status='active'`, user).Scan(&count); err != nil {
		c.JSON(500, gin.H{"error": "加载房间名额失败"})
		return
	}
	c.JSON(200, gin.H{"rooms": cards, "has_more": more, "created_count": count})
}
func (h *RoomHandler) Favorite(c *gin.Context) {
	id := c.Param("id")
	if !validID(c, id) {
		return
	}
	var err error
	if c.Request.Method == http.MethodDelete {
		_, err = h.db.Exec(c.Request.Context(), `DELETE FROM room_favorites WHERE user_id=$1 AND room_id=$2`, currentUser(c), id)
	} else {
		result, e := h.db.Exec(c.Request.Context(), `INSERT INTO room_favorites(user_id,room_id) SELECT $1,id FROM rooms WHERE id=$2 AND status='active' ON CONFLICT DO NOTHING`, currentUser(c), id)
		err = e
		if err == nil && result.RowsAffected() == 0 {
			var exists bool
			err = h.db.QueryRow(c.Request.Context(), `SELECT EXISTS(SELECT 1 FROM rooms WHERE id=$1 AND status='active')`, id).Scan(&exists)
			if !exists {
				c.JSON(404, gin.H{"error": "房间不存在"})
				return
			}
		}
	}
	if err != nil {
		c.JSON(500, gin.H{"error": "收藏操作失败"})
		return
	}
	c.JSON(200, gin.H{"ok": true})
}
func (h *RoomHandler) Edit(c *gin.Context) {
	id := c.Param("id")
	if !validID(c, id) {
		return
	}
	var p struct {
		Name        string  `json:"name"`
		Description string  `json:"description"`
		Password    *string `json:"password"`
	}
	if c.ShouldBindJSON(&p) != nil || len([]rune(strings.TrimSpace(p.Name))) < 1 || len([]rune(p.Name)) > 60 || len([]rune(p.Description)) > 240 {
		c.JSON(400, gin.H{"error": "填写房间名（1–60 字）和简介（最多 240 字）"})
		return
	}
	var hash *string
	if p.Password != nil && *p.Password != "" {
		if len(*p.Password) < 4 || len(*p.Password) > 72 {
			c.JSON(400, gin.H{"error": "房间密码应为 4–72 位"})
			return
		}
		v, err := auth.HashPassword(*p.Password)
		if err != nil {
			c.JSON(500, gin.H{"error": "更新密码失败"})
			return
		}
		hash = &v
	}
	result, err := h.db.Exec(c.Request.Context(), `UPDATE rooms SET name=$1,description=$2,password_hash=CASE WHEN $3 THEN $4 ELSE password_hash END WHERE id=$5 AND host_user_id=$6 AND status='active'`, strings.TrimSpace(p.Name), p.Description, p.Password != nil, hash, id, currentUser(c))
	if err != nil {
		c.JSON(500, gin.H{"error": "更新房间失败"})
		return
	}
	if result.RowsAffected() == 0 {
		c.JSON(403, gin.H{"error": "仅房主可编辑未解散的房间"})
		return
	}
	if h.hub != nil {
		h.hub.broadcast(id, wsOutgoing{Type: "room_updated", Payload: gin.H{"name": strings.TrimSpace(p.Name)}})
	}
	c.JSON(200, gin.H{"ok": true})
}

type mediaRoomDeleter interface {
	DeleteRoom(context.Context, string) error
}

func (h *RoomHandler) Dissolve(c *gin.Context) {
	id := c.Param("id")
	if !validID(c, id) {
		return
	}
	if h.hub != nil {
		h.hub.moderationMu.Lock()
		defer h.hub.moderationMu.Unlock()
	}
	tx, err := h.db.Begin(c.Request.Context())
	if err != nil {
		c.JSON(500, gin.H{"error": "解散失败"})
		return
	}
	defer tx.Rollback(c.Request.Context())
	result, err := tx.Exec(c.Request.Context(), `UPDATE rooms SET status='closed',closed_at=now() WHERE id=$1 AND host_user_id=$2 AND status='active'`, id, currentUser(c))
	if err != nil {
		c.JSON(500, gin.H{"error": "解散失败"})
		return
	}
	if result.RowsAffected() == 0 {
		c.JSON(403, gin.H{"error": "仅房主可解散有效房间"})
		return
	}
	if _, err = tx.Exec(c.Request.Context(), `INSERT INTO media_cleanup(room_id) VALUES($1) ON CONFLICT DO NOTHING`, id); err != nil {
		c.JSON(500, gin.H{"error": "解散失败"})
		return
	}
	if err = tx.Commit(c.Request.Context()); err != nil {
		c.JSON(500, gin.H{"error": "解散失败"})
		return
	}
	if h.hub != nil {
		h.hub.closeBusinessRoom(id)
		ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
		h.hub.cleanupMediaRoom(ctx, id)
		cancel()
	}
	c.JSON(200, gin.H{"ok": true})
}
func (h *Hub) onlineUsersCount(room string) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	ids := map[string]bool{}
	for c := range h.rooms[room] {
		if !c.kicked.Load() {
			ids[c.userID] = true
		}
	}
	return len(ids)
}
func (h *Hub) closeBusinessRoom(room string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.rooms[room] {
		c.kicked.Store(true)
		select {
		case c.kickCh <- "房间不存在（房主已解散）":
		default:
		}
	}
	delete(h.hosts, room)
	delete(h.muted, room)
	delete(h.voiceMuted, room)
}
func (h *Hub) cleanupMediaRoom(ctx context.Context, room string) {
	if cleaner, ok := h.muter.(mediaRoomDeleter); ok {
		if cleaner.DeleteRoom(ctx, room) == nil {
			_, _ = h.db.Exec(ctx, `DELETE FROM media_cleanup WHERE room_id=$1`, room)
		}
	}
}
func (h *Hub) RunMediaCleanup(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			work, cancel := context.WithTimeout(ctx, 10*time.Second)
			rows, err := h.db.Query(work, `SELECT room_id FROM media_cleanup ORDER BY created_at LIMIT 20`)
			if err == nil {
				ids := []string{}
				for rows.Next() {
					var id string
					if rows.Scan(&id) == nil {
						ids = append(ids, id)
					}
				}
				rows.Close()
				for _, id := range ids {
					h.cleanupMediaRoom(work, id)
				}
			}
			cancel()
		}
	}
}
