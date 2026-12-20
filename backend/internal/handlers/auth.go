package handlers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"speakwhat/internal/auth"
	"speakwhat/internal/config"
)

type AuthHandler struct {
	db  *pgxpool.Pool
	rdb *redis.Client
	cfg config.Config
}

func newRefreshTokenPair() (raw, hash string, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	raw = base64.RawURLEncoding.EncodeToString(b)
	sum := sha256.Sum256([]byte(raw))
	return raw, hex.EncodeToString(sum[:]), nil
}

func hashRefreshToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func (h *AuthHandler) issueRefreshToken(ctx context.Context, userID string) (string, error) {
	raw, hash, err := newRefreshTokenPair()
	if err != nil {
		return "", err
	}
	_, err = h.db.Exec(ctx,
		`INSERT INTO refresh_tokens(id, user_id, token_hash, expires_at) VALUES($1, $2, $3, $4)`,
		uuid.NewString(), userID, hash, time.Now().Add(h.cfg.RefreshTokenTTL),
	)
	if err != nil {
		return "", err
	}
	return raw, nil
}

func NewAuthHandler(db *pgxpool.Pool, rdb *redis.Client, cfg config.Config) *AuthHandler {
	return &AuthHandler{db: db, rdb: rdb, cfg: cfg}
}

// rateLimit 使用 Redis 做简单固定窗口限流。Redis 不可用时放行，避免整体故障。
func (h *AuthHandler) rateLimit(c *gin.Context, key string, limit int, window time.Duration) bool {
	ctx := c.Request.Context()
	count, err := h.rdb.Incr(ctx, key).Result()
	if err != nil {
		return true
	}
	if count == 1 {
		_ = h.rdb.Expire(ctx, key, window).Err()
	}
	return count <= int64(limit)
}

func (h *AuthHandler) Register(c *gin.Context) {
	var req struct {
		InviteCode string `json:"invite_code" binding:"required"`
		Username   string `json:"username" binding:"required,min=3,max=32"`
		Password   string `json:"password" binding:"required,min=8,max=72"`
		Nickname   string `json:"nickname" binding:"required,min=1,max=32"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	req.Nickname = strings.TrimSpace(req.Nickname)

	if !h.rateLimit(c, "rate:register:"+c.ClientIP(), 5, time.Minute) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "too many attempts, try later"})
		return
	}

	passwordHash, err := auth.HashPassword(req.Password)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "hash password"})
		return
	}

	userID := uuid.NewString()
	ctx := c.Request.Context()

	tx, err := h.db.Begin(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "begin transaction"})
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var inviteID string
	err = tx.QueryRow(ctx,
		`UPDATE invite_codes SET status = 'used', used_at = now()
		 WHERE code = $1 AND status = 'unused'
		 RETURNING id`, req.InviteCode,
	).Scan(&inviteID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid or used invite code"})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "claim invite code"})
		}
		return
	}

	var usernameTaken bool
	if err := tx.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM users WHERE username = $1)`, req.Username,
	).Scan(&usernameTaken); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "check username"})
		return
	}
	if usernameTaken {
		c.JSON(http.StatusConflict, gin.H{"error": "username already taken"})
		return
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO users(id, username, password_hash, nickname) VALUES($1, $2, $3, $4)`,
		userID, req.Username, passwordHash, req.Nickname,
	); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			c.JSON(http.StatusConflict, gin.H{"error": "username already taken"})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "create user"})
		}
		return
	}

	if _, err := tx.Exec(ctx,
		`UPDATE invite_codes SET used_by_user_id = $1 WHERE id = $2`, userID, inviteID,
	); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "bind invite code"})
		return
	}

	if err := tx.Commit(ctx); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "commit registration"})
		return
	}

	token, err := auth.GenerateAccessToken(h.cfg.JWTSecret, userID, req.Username, req.Nickname, h.cfg.AccessTokenTTL)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "generate token"})
		return
	}
	refreshToken, err := h.issueRefreshToken(ctx, userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "issue refresh token"})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"token":         token,
		"refresh_token": refreshToken,
		"user":          gin.H{"id": userID, "username": req.Username, "nickname": req.Nickname},
	})
}

func (h *AuthHandler) Login(c *gin.Context) {
	var req struct {
		Username string `json:"username" binding:"required"`
		Password string `json:"password" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	req.Username = strings.TrimSpace(req.Username)

	if !h.rateLimit(c, "rate:login:"+c.ClientIP(), 10, time.Minute) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "too many attempts, try later"})
		return
	}

	var userID, passwordHash, nickname string
	err := h.db.QueryRow(c.Request.Context(),
		`SELECT id, password_hash, nickname FROM users WHERE username = $1`, req.Username,
	).Scan(&userID, &passwordHash, &nickname)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "query user"})
		}
		return
	}

	ok, err := auth.VerifyPassword(req.Password, passwordHash)
	if err != nil || !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
		return
	}

	token, err := auth.GenerateAccessToken(h.cfg.JWTSecret, userID, req.Username, nickname, h.cfg.AccessTokenTTL)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "generate token"})
		return
	}
	refreshToken, err := h.issueRefreshToken(c.Request.Context(), userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "issue refresh token"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"token":         token,
		"refresh_token": refreshToken,
		"user":          gin.H{"id": userID, "username": req.Username, "nickname": nickname},
	})
}

func (h *AuthHandler) Refresh(c *gin.Context) {
	var req struct {
		RefreshToken string `json:"refresh_token" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if !h.rateLimit(c, "rate:refresh:"+c.ClientIP(), 20, time.Minute) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "too many attempts, try later"})
		return
	}

	ctx := c.Request.Context()
	tokenHash := hashRefreshToken(req.RefreshToken)

	var id, userID string
	var expiresAt time.Time
	var revokedAt *time.Time
	err := h.db.QueryRow(ctx,
		`SELECT id, user_id, expires_at, revoked_at FROM refresh_tokens WHERE token_hash = $1`,
		tokenHash,
	).Scan(&id, &userID, &expiresAt, &revokedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid refresh token"})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "query refresh token"})
		}
		return
	}
	if revokedAt != nil || time.Now().After(expiresAt) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid refresh token"})
		return
	}

	// 轮换：吊销旧 token，签发新 token。
	newID := uuid.NewString()
	raw, newHash, err := newRefreshTokenPair()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "generate refresh token"})
		return
	}

	tx, err := h.db.Begin(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "begin transaction"})
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx,
		`UPDATE refresh_tokens SET revoked_at = now(), replaced_by = $1 WHERE id = $2 AND revoked_at IS NULL`,
		newID, id,
	); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "revoke refresh token"})
		return
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO refresh_tokens(id, user_id, token_hash, expires_at) VALUES($1, $2, $3, $4)`,
		newID, userID, newHash, time.Now().Add(h.cfg.RefreshTokenTTL),
	); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "issue refresh token"})
		return
	}
	if err := tx.Commit(ctx); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "commit refresh"})
		return
	}

	var username, nickname string
	if err := h.db.QueryRow(ctx,
		`SELECT username, nickname FROM users WHERE id = $1`, userID,
	).Scan(&username, &nickname); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "query user"})
		return
	}

	access, err := auth.GenerateAccessToken(h.cfg.JWTSecret, userID, username, nickname, h.cfg.AccessTokenTTL)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "generate token"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"token":         access,
		"refresh_token": raw,
		"user":          gin.H{"id": userID, "username": username, "nickname": nickname},
	})
}

func (h *AuthHandler) Logout(c *gin.Context) {
	var req struct {
		RefreshToken string `json:"refresh_token" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	_, err := h.db.Exec(c.Request.Context(),
		`UPDATE refresh_tokens SET revoked_at = now() WHERE token_hash = $1 AND revoked_at IS NULL`,
		hashRefreshToken(req.RefreshToken),
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "revoke refresh token"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}
