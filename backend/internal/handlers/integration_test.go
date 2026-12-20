//go:build integration

package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"

	"speakwhat/internal/auth"
	"speakwhat/internal/config"
	"speakwhat/internal/db"
	"speakwhat/internal/handlers"
	"speakwhat/internal/middleware"
)

func TestIntegrationFlow(t *testing.T) {
	cfg := config.Load()
	ctx := context.Background()

	pool, err := db.NewPostgres(ctx, cfg.DatabaseURL)
	if err != nil {
		t.Skipf("postgres unavailable: %v", err)
	}
	defer pool.Close()
	if err := db.RunMigrations(ctx, pool); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	rdb, err := db.NewRedis(ctx, cfg.RedisAddr, cfg.RedisPassword)
	if err != nil {
		t.Skipf("redis unavailable: %v", err)
	}
	defer func() { _ = rdb.Close() }()
	if err := rdb.FlushDB(ctx).Err(); err != nil {
		t.Fatalf("flush redis: %v", err)
	}

	codeA := "TEST-" + uuid.NewString()
	codeB := "TEST-" + uuid.NewString()
	for _, code := range []string{codeA, codeB} {
		if _, err := pool.Exec(ctx,
			`INSERT INTO invite_codes(id, code) VALUES($1, $2)`, uuid.NewString(), code,
		); err != nil {
			t.Fatalf("insert invite code: %v", err)
		}
	}

	muter := &fakeMuter{}
	hub := handlers.NewHub(pool, rdb, cfg, muter)
	authHandler := handlers.NewAuthHandler(pool, rdb, cfg)
	roomHandler := handlers.NewRoomHandler(pool, cfg)

	router := gin.New()
	api := router.Group("/api")
	{
		api.POST("/auth/register", authHandler.Register)
		api.POST("/auth/login", authHandler.Login)
		api.POST("/auth/refresh", authHandler.Refresh)
		api.POST("/auth/logout", authHandler.Logout)
		authed := api.Group("", middleware.Auth(cfg.JWTSecret))
		authed.POST("/rooms", roomHandler.Create)
		authed.POST("/rooms/join", roomHandler.Join)
	}
	router.GET("/ws", hub.ServeWS)

	ts := httptest.NewServer(router)
	defer ts.Close()

	post := func(path, token string, payload any) (int, map[string]any) {
		t.Helper()
		raw, _ := json.Marshal(payload)
		req, err := http.NewRequest(http.MethodPost, ts.URL+path, bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("build request: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("request %s: %v", path, err)
		}
		defer resp.Body.Close()

		var body map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&body)
		return resp.StatusCode, body
	}

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	aliceName := "alice_" + suffix
	bobName := "bob_" + suffix

	// 1. 邀请码注册与防复用
	status, body := post("/api/auth/register", "", map[string]any{
		"invite_code": codeA,
		"username":    aliceName,
		"password":    "password123",
		"nickname":    "Alice",
	})
	if status != http.StatusCreated {
		t.Fatalf("register alice: status=%d body=%v", status, body)
	}
	aliceToken, _ := body["token"].(string)
	aliceID := body["user"].(map[string]any)["id"].(string)
	aliceRefresh, _ := body["refresh_token"].(string)
	if aliceToken == "" || aliceRefresh == "" {
		t.Fatalf("alice tokens missing: %v", body)
	}

	// refresh token 轮换与吊销
	status, body = post("/api/auth/refresh", "", map[string]any{"refresh_token": aliceRefresh})
	if status != http.StatusOK {
		t.Fatalf("refresh: expected 200, got %d body=%v", status, body)
	}
	newRefresh, _ := body["refresh_token"].(string)
	if newRefresh == "" || newRefresh == aliceRefresh {
		t.Fatal("refresh token should rotate to a new value")
	}

	status, body = post("/api/auth/refresh", "", map[string]any{"refresh_token": aliceRefresh})
	if status != http.StatusUnauthorized {
		t.Fatalf("old refresh reuse: expected 401, got %d body=%v", status, body)
	}

	status, body = post("/api/auth/logout", "", map[string]any{"refresh_token": newRefresh})
	if status != http.StatusOK {
		t.Fatalf("logout: expected 200, got %d body=%v", status, body)
	}

	status, body = post("/api/auth/refresh", "", map[string]any{"refresh_token": newRefresh})
	if status != http.StatusUnauthorized {
		t.Fatalf("refresh after logout: expected 401, got %d body=%v", status, body)
	}

	status, body = post("/api/auth/register", "", map[string]any{
		"invite_code": codeA,
		"username":    bobName,
		"password":    "password123",
		"nickname":    "Bob",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("reuse invite code: expected 400, got %d body=%v", status, body)
	}

	status, body = post("/api/auth/register", "", map[string]any{
		"invite_code": codeB,
		"username":    bobName,
		"password":    "password123",
		"nickname":    "Bob",
	})
	if status != http.StatusCreated {
		t.Fatalf("register bob: status=%d body=%v", status, body)
	}
	bobToken, _ := body["token"].(string)
	bobID := body["user"].(map[string]any)["id"].(string)

	// 2. 创建带密码房间
	status, body = post("/api/rooms", aliceToken, map[string]any{
		"name":     "测试房间",
		"password": "secret1",
	})
	if status != http.StatusCreated {
		t.Fatalf("create room: status=%d body=%v", status, body)
	}
	roomNumber, _ := body["room_number"].(string)
	roomID := body["room"].(map[string]any)["id"].(string)
	if roomNumber == "" || roomID == "" {
		t.Fatalf("room number/id missing: %v", body)
	}

	// 3. 密码校验
	status, body = post("/api/rooms/join", bobToken, map[string]any{
		"room_number": roomNumber,
		"password":    "wrong",
	})
	if status != http.StatusForbidden {
		t.Fatalf("wrong password: expected 403, got %d body=%v", status, body)
	}

	status, body = post("/api/rooms/join", aliceToken, map[string]any{
		"room_number": roomNumber,
		"password":    "secret1",
	})
	if status != http.StatusOK {
		t.Fatalf("alice join: status=%d body=%v", status, body)
	}
	if body["role"] != "host" {
		t.Fatalf("expected host role, got %v", body["role"])
	}
	aliceRoomToken, _ := body["room_token"].(string)

	status, body = post("/api/rooms/join", bobToken, map[string]any{
		"room_number": roomNumber,
		"password":    "secret1",
	})
	if status != http.StatusOK {
		t.Fatalf("bob join: status=%d body=%v", status, body)
	}
	bobRoomToken, _ := body["room_token"].(string)

	// 4. WebSocket 连接与文字聊天
	aliceWS := dialWS(t, ts.URL, aliceRoomToken)
	defer aliceWS.Close()
	bobWS := dialWS(t, ts.URL, bobRoomToken)
	defer bobWS.Close()

	if !waitPresence(t, bobWS, 2) {
		t.Fatal("expected online count 2")
	}

	if err := aliceWS.WriteJSON(map[string]any{
		"type": "chat", "payload": map[string]any{"content": "hello from alice"},
	}); err != nil {
		t.Fatalf("alice send: %v", err)
	}
	if !waitChat(t, bobWS, "hello from alice") {
		t.Fatal("bob did not receive alice chat")
	}

	if err := bobWS.WriteJSON(map[string]any{
		"type": "chat", "payload": map[string]any{"content": "hello from bob"},
	}); err != nil {
		t.Fatalf("bob send: %v", err)
	}
	if !waitChat(t, aliceWS, "hello from bob") {
		t.Fatal("alice did not receive bob chat")
	}

	// 5. 房主禁言 bob
	if err := aliceWS.WriteJSON(map[string]any{
		"type": "mute", "payload": map[string]any{"user_id": bobID, "muted": true},
	}); err != nil {
		t.Fatalf("alice mute bob: %v", err)
	}
	if !waitSystem(t, bobWS, "Bob 已被禁言") {
		t.Fatal("bob did not receive mute system message")
	}

	if err := bobWS.WriteJSON(map[string]any{
		"type": "chat", "payload": map[string]any{"content": "blocked message"},
	}); err != nil {
		t.Fatalf("bob send while muted: %v", err)
	}
	if !waitSystem(t, bobWS, "你已被禁言") {
		t.Fatal("bob did not receive private mute notice")
	}
	var blockedStored bool
	if err := pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM messages WHERE room_id = $1 AND content = 'blocked message')`,
		roomID,
	).Scan(&blockedStored); err != nil {
		t.Fatalf("query blocked message: %v", err)
	}
	if blockedStored {
		t.Fatal("muted bob's message should not be stored")
	}

	// 解除禁言后恢复
	if err := aliceWS.WriteJSON(map[string]any{
		"type": "mute", "payload": map[string]any{"user_id": bobID, "muted": false},
	}); err != nil {
		t.Fatalf("alice unmute bob: %v", err)
	}
	if !waitSystem(t, bobWS, "Bob 已被解除禁言") {
		t.Fatal("bob did not receive unmute system message")
	}
	if err := bobWS.WriteJSON(map[string]any{
		"type": "chat", "payload": map[string]any{"content": "hello after unmute"},
	}); err != nil {
		t.Fatalf("bob send after unmute: %v", err)
	}
	if !waitChat(t, aliceWS, "hello after unmute") {
		t.Fatal("alice did not receive bob chat after unmute")
	}

	// 6. 房主语音禁麦 bob
	if err := aliceWS.WriteJSON(map[string]any{
		"type": "voice_mute", "payload": map[string]any{"user_id": bobID, "muted": true},
	}); err != nil {
		t.Fatalf("alice voice mute bob: %v", err)
	}
	if !waitSystem(t, bobWS, "Bob 已被禁麦") {
		t.Fatal("bob did not receive voice mute system message")
	}
	if !waitVoiceMuted(t, aliceWS, bobID, true) {
		t.Fatal("presence did not reflect bob voice_muted=true")
	}

	if err := aliceWS.WriteJSON(map[string]any{
		"type": "voice_mute", "payload": map[string]any{"user_id": bobID, "muted": false},
	}); err != nil {
		t.Fatalf("alice voice unmute bob: %v", err)
	}
	if !waitSystem(t, bobWS, "Bob 已被解除禁麦") {
		t.Fatal("bob did not receive voice unmute system message")
	}
	if !waitVoiceMuted(t, aliceWS, bobID, false) {
		t.Fatal("presence did not reflect bob voice_muted=false")
	}

	calls := muter.snapshot()
	if len(calls) != 2 {
		t.Fatalf("expected 2 voice mute calls, got %d", len(calls))
	}
	if calls[0].identity != bobID || !calls[0].muted {
		t.Fatalf("unexpected first mute call: %+v", calls[0])
	}
	if calls[1].identity != bobID || calls[1].muted {
		t.Fatalf("unexpected second mute call: %+v", calls[1])
	}

	// 7. 转移房主给 bob
	if err := aliceWS.WriteJSON(map[string]any{
		"type": "transfer_host", "payload": map[string]any{"user_id": bobID},
	}); err != nil {
		t.Fatalf("alice transfer host: %v", err)
	}
	if !waitHostChanged(t, aliceWS, bobID) {
		t.Fatal("alice did not receive host_changed")
	}
	var dbHost string
	if err := pool.QueryRow(ctx,
		`SELECT host_user_id FROM rooms WHERE id = $1`, roomID,
	).Scan(&dbHost); err != nil {
		t.Fatalf("query host: %v", err)
	}
	if dbHost != bobID {
		t.Fatalf("expected db host %s, got %s", bobID, dbHost)
	}

	// 8. 新房主 bob 踢出 alice
	if err := bobWS.WriteJSON(map[string]any{
		"type": "kick", "payload": map[string]any{"user_id": aliceID},
	}); err != nil {
		t.Fatalf("bob kick alice: %v", err)
	}
	if !waitSystem(t, bobWS, "Alice 被移出房间") {
		t.Fatal("bob did not receive kick system message")
	}
	if !waitClose(t, aliceWS, websocket.ClosePolicyViolation) {
		t.Fatal("alice should be closed with policy violation after kick")
	}

	// 9. 单房 10 人上限：当前 bob 1 人，再连 9 个达到 10，第 11 个应被拒绝
	var extras []*websocket.Conn
	for i := 0; i < 9; i++ {
		id := uuid.NewString()
		if _, err := pool.Exec(ctx, `INSERT INTO users(id,username,password_hash,nickname) VALUES($1,$2,'unused','Extra')`, id, "extra_"+id); err != nil {
			t.Fatal(err)
		}
		token, _ := auth.GenerateRoomToken(cfg.JWTSecret, id, "extra", "Extra", roomID, "participant", time.Hour)
		extras = append(extras, dialWS(t, ts.URL, token))
	}
	defer func() {
		for _, c := range extras {
			_ = c.Close()
		}
	}()

	if !waitPresence(t, bobWS, 10) {
		t.Fatal("expected online count 10 after extra connections")
	}

	// A second tab for Bob does not consume another place.
	duplicate := dialWS(t, ts.URL, bobRoomToken)
	defer duplicate.Close()
	if !waitPresence(t, duplicate, 10) {
		t.Fatal("duplicate tab changed account count")
	}
	overflowID := uuid.NewString()
	if _, err := pool.Exec(ctx, `INSERT INTO users(id,username,password_hash,nickname) VALUES($1,$2,'unused','Overflow')`, overflowID, "extra_"+overflowID); err != nil {
		t.Fatal(err)
	}
	overflowToken, _ := auth.GenerateRoomToken(cfg.JWTSecret, overflowID, "overflow", "Overflow", roomID, "participant", time.Hour)
	overflow := dialWS(t, ts.URL, overflowToken)
	defer overflow.Close()
	_, _, err = overflow.ReadMessage()
	var closeErr *websocket.CloseError
	if !errors.As(err, &closeErr) || closeErr.Code != websocket.ClosePolicyViolation {
		t.Fatalf("expected room-full close 1008, got err=%v", err)
	}

	// 优雅停机：关闭所有连接并等待清理完成，应无阻塞、无清理竞态。
	hub.Close()
}

func wsURL(base, token string) string {
	u, _ := url.Parse(base)
	if u.Scheme == "https" {
		u.Scheme = "wss"
	} else {
		u.Scheme = "ws"
	}
	u.Path = "/ws"
	q := u.Query()
	q.Set("token", token)
	u.RawQuery = q.Encode()
	return u.String()
}

func dialWS(t *testing.T, base, token string) *websocket.Conn {
	t.Helper()
	conn, _, err := websocket.DefaultDialer.Dial(wsURL(base, token), nil)
	if err != nil {
		t.Fatalf("dial ws: %v", err)
	}
	return conn
}

func waitPresence(t *testing.T, conn *websocket.Conn, want int) bool {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	for {
		var msg struct {
			Type    string          `json:"type"`
			Payload json.RawMessage `json:"payload"`
		}
		_, data, err := conn.ReadMessage()
		if err != nil {
			return false
		}
		if err := json.Unmarshal(data, &msg); err != nil || msg.Type != "presence" {
			continue
		}
		var p struct {
			OnlineCount int `json:"online_count"`
		}
		if err := json.Unmarshal(msg.Payload, &p); err == nil && p.OnlineCount == want {
			return true
		}
	}
}

func waitChat(t *testing.T, conn *websocket.Conn, want string) bool {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	for {
		var msg struct {
			Type    string          `json:"type"`
			Payload json.RawMessage `json:"payload"`
		}
		_, data, err := conn.ReadMessage()
		if err != nil {
			return false
		}
		if err := json.Unmarshal(data, &msg); err != nil || msg.Type != "chat" {
			continue
		}
		var p struct {
			Content string `json:"content"`
		}
		if err := json.Unmarshal(msg.Payload, &p); err == nil && p.Content == want {
			return true
		}
	}
}

func waitSystem(t *testing.T, conn *websocket.Conn, content string) bool {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	for {
		var msg struct {
			Type    string          `json:"type"`
			Payload json.RawMessage `json:"payload"`
		}
		_, data, err := conn.ReadMessage()
		if err != nil {
			return false
		}
		if err := json.Unmarshal(data, &msg); err != nil || msg.Type != "system" {
			continue
		}
		var p struct {
			Content string `json:"content"`
		}
		if err := json.Unmarshal(msg.Payload, &p); err == nil && p.Content == content {
			return true
		}
	}
}

func waitHostChanged(t *testing.T, conn *websocket.Conn, wantHost string) bool {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	for {
		var msg struct {
			Type    string          `json:"type"`
			Payload json.RawMessage `json:"payload"`
		}
		_, data, err := conn.ReadMessage()
		if err != nil {
			return false
		}
		if err := json.Unmarshal(data, &msg); err != nil || msg.Type != "host_changed" {
			continue
		}
		var p struct {
			HostUserID string `json:"host_user_id"`
		}
		if err := json.Unmarshal(msg.Payload, &p); err == nil && p.HostUserID == wantHost {
			return true
		}
	}
}

func waitClose(t *testing.T, conn *websocket.Conn, wantCode int) bool {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	for {
		_, _, err := conn.ReadMessage()
		if err == nil {
			continue
		}
		var closeErr *websocket.CloseError
		if errors.As(err, &closeErr) {
			return closeErr.Code == wantCode
		}
		return false
	}
}

type muteCall struct {
	room     string
	identity string
	muted    bool
}

type fakeMuter struct {
	mu    sync.Mutex
	calls []muteCall
}

func (f *fakeMuter) MuteParticipantAudio(_ context.Context, room, identity string, muted bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, muteCall{room: room, identity: identity, muted: muted})
	return nil
}

func (f *fakeMuter) snapshot() []muteCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]muteCall, len(f.calls))
	copy(out, f.calls)
	return out
}

func waitVoiceMuted(t *testing.T, conn *websocket.Conn, userID string, want bool) bool {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	for {
		var msg struct {
			Type    string          `json:"type"`
			Payload json.RawMessage `json:"payload"`
		}
		_, data, err := conn.ReadMessage()
		if err != nil {
			return false
		}
		if err := json.Unmarshal(data, &msg); err != nil || msg.Type != "presence" {
			continue
		}
		var p struct {
			Users []struct {
				UserID     string `json:"user_id"`
				VoiceMuted bool   `json:"voice_muted"`
			} `json:"users"`
		}
		if err := json.Unmarshal(msg.Payload, &p); err != nil {
			continue
		}
		for _, u := range p.Users {
			if u.UserID == userID && u.VoiceMuted == want {
				return true
			}
		}
	}
}
