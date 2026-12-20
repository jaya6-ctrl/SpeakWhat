package handlers

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"speakwhat/internal/auth"
	"speakwhat/internal/config"
	"speakwhat/internal/livekit"
	"speakwhat/internal/models"
)

type RoomHandler struct {
	db  *pgxpool.Pool
	cfg config.Config
	hub *Hub
}

func NewRoomHandler(db *pgxpool.Pool, cfg config.Config, hubs ...*Hub) *RoomHandler {
	h := &RoomHandler{db: db, cfg: cfg}
	if len(hubs) > 0 {
		h.hub = hubs[0]
	}
	return h
}

func randomRoomNumber() (string, error) {
	max := big.NewInt(900000)
	n, err := rand.Int(rand.Reader, max)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()+100000), nil
}

func (h *RoomHandler) Create(c *gin.Context) {
	claims := c.MustGet("claims").(*auth.Claims)

	var req struct {
		Name        string `json:"name"`
		Password    string `json:"password"`
		Description string `json:"description"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if req.Name == "" {
		req.Name = fmt.Sprintf("%s 的房间", claims.Nickname)
	}
	if len([]rune(req.Name)) > 60 || len([]rune(req.Description)) > 240 {
		c.JSON(400, gin.H{"error": "房间名最多 60 字，简介最多 240 字"})
		return
	}

	var passwordHash *string
	if req.Password != "" {
		if len(req.Password) < 4 || len(req.Password) > 72 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "room password must be 4-72 characters"})
			return
		}
		hash, err := auth.HashPassword(req.Password)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "hash room password"})
			return
		}
		passwordHash = &hash
	}

	roomID := uuid.NewString()
	ctx := c.Request.Context()
	tx, err := h.db.Begin(ctx)
	if err != nil {
		c.JSON(500, gin.H{"error": "创建房间失败"})
		return
	}
	defer tx.Rollback(ctx)
	var userID string
	if err = tx.QueryRow(ctx, `SELECT id FROM users WHERE id=$1 FOR UPDATE`, claims.UserID).Scan(&userID); err != nil {
		c.JSON(401, gin.H{"error": "账号不存在"})
		return
	}
	var count int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM rooms WHERE created_by_user_id=$1 AND status='active'`, userID).Scan(&count); err != nil {
		c.JSON(500, gin.H{"error": "无法读取房间名额"})
		return
	}
	if count >= 3 {
		c.JSON(409, gin.H{"error": "最多保留 3 个自建房间，请先解散不再使用的房间"})
		return
	}

	var roomNumber string
	created := false
	for attempt := 0; attempt < 5; attempt++ {
		roomNumber, err = randomRoomNumber()
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "generate room number"})
			return
		}
		result, insertErr := tx.Exec(ctx,
			`INSERT INTO rooms(id, room_number, name, password_hash, host_user_id, max_participants,created_by_user_id,description)
			 VALUES($1, $2, $3, $4, $5, $6,$5,$7) ON CONFLICT(room_number) DO NOTHING`,
			roomID, roomNumber, req.Name, passwordHash, claims.UserID, h.cfg.RoomMaxParticipants, req.Description,
		)
		if insertErr != nil {
			c.JSON(500, gin.H{"error": "创建房间失败"})
			return
		}
		if result.RowsAffected() > 0 {
			created = true
			break
		}
	}
	if !created {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not allocate room number"})
		return
	}
	if err = tx.Commit(ctx); err != nil {
		c.JSON(500, gin.H{"error": "保存房间失败"})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"room_number": roomNumber,
		"room": gin.H{
			"id":               roomID,
			"room_number":      roomNumber,
			"name":             req.Name,
			"host_user_id":     claims.UserID,
			"max_participants": h.cfg.RoomMaxParticipants,
			"status":           "active",
		},
	})
}

func (h *RoomHandler) Join(c *gin.Context) {
	claims := c.MustGet("claims").(*auth.Claims)

	var req struct {
		RoomNumber string `json:"room_number" binding:"required"`
		Password   string `json:"password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	ctx := c.Request.Context()
	var room models.Room
	err := h.db.QueryRow(ctx,
		`SELECT id, room_number, name, password_hash, host_user_id, max_participants, status, created_at
		 FROM rooms WHERE room_number = $1 AND status = 'active'`,
		req.RoomNumber,
	).Scan(&room.ID, &room.RoomNumber, &room.Name, &room.PasswordHash, &room.HostUserID, &room.MaxParticipants, &room.Status, &room.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "房间不存在"})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "query room"})
		}
		return
	}

	if room.PasswordHash != nil && room.HostUserID != claims.UserID {
		ok, err := auth.VerifyPassword(req.Password, *room.PasswordHash)
		if err != nil || !ok {
			c.JSON(http.StatusForbidden, gin.H{"error": "房间密码不正确"})
			return
		}
	}

	role := "participant"
	if room.HostUserID == claims.UserID {
		role = "host"
	}

	roomToken, err := auth.GenerateRoomToken(h.cfg.JWTSecret, claims.UserID, claims.Username, claims.Nickname, room.ID, role, h.cfg.RoomTokenTTL)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "generate room token"})
		return
	}

	livekitToken, err := livekit.NewAccessToken(h.cfg.LiveKitAPIKey, h.cfg.LiveKitAPISecret, room.ID, claims.UserID)
	if err != nil {
		// LiveKit 未配置时允许继续文字聊天，语音由前端降级处理。
		livekitToken = ""
	}

	c.JSON(http.StatusOK, gin.H{
		"room":          room,
		"role":          role,
		"room_token":    roomToken,
		"livekit_token": livekitToken,
	})
}
