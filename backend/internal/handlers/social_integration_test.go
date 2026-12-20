//go:build integration

package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"net/http/httptest"
	"speakwhat/internal/auth"
	"speakwhat/internal/config"
	"speakwhat/internal/db"
	"speakwhat/internal/handlers"
	"speakwhat/internal/middleware"
	"strings"
	"sync"
	"testing"
	"time"
)

// Real PostgreSQL transactions and Redis rate limits; isolated regression DB only.
func TestSocialRooms(t *testing.T) {
	cfg := config.Load()
	if !strings.Contains(cfg.DatabaseURL, "speakwhat_regression") {
		t.Skip("requires isolated speakwhat_regression database")
	}
	ctx := context.Background()
	pool, err := db.NewPostgres(ctx, cfg.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err = db.RunMigrations(ctx, pool); err != nil {
		t.Fatal(err)
	}
	rdb, err := db.NewRedis(ctx, cfg.RedisAddr, cfg.RedisPassword)
	if err != nil {
		t.Fatal(err)
	}
	defer rdb.Close()
	hub := handlers.NewHub(pool, rdb, cfg, &fakeMuter{})
	defer hub.Close()
	social := handlers.NewSocialHandler(pool, rdb, cfg, hub)
	defer social.Close()
	rooms := handlers.NewRoomHandler(pool, cfg, hub)
	router := gin.New()
	g := router.Group("/api", middleware.Auth(cfg.JWTSecret))
	g.GET("/rooms", rooms.List)
	g.POST("/rooms", rooms.Create)
	g.POST("/rooms/join", rooms.Join)
	g.PATCH("/rooms/:id", rooms.Edit)
	g.DELETE("/rooms/:id", rooms.Dissolve)
	g.PUT("/rooms/:id/favorite", rooms.Favorite)
	g.DELETE("/rooms/:id/favorite", rooms.Favorite)
	g.GET("/me", social.Me)
	g.PATCH("/me", social.UpdateMe)
	g.GET("/users", social.SearchUsers)
	g.GET("/users/:id", social.Profile)
	g.GET("/friends", social.Contacts)
	g.POST("/friends/:id/:action", social.FriendAction)
	g.GET("/messages/:id", social.Messages)
	g.POST("/messages/:id", social.SendMessage)
	g.POST("/messages/:id/read", social.ReadMessages)
	router.GET("/ws", hub.ServeWS)
	router.GET("/ws/account", social.ServeAccountWS)
	ts := httptest.NewServer(router)
	defer ts.Close()
	ids, tokens := []string{}, []string{}
	for _, name := range []string{"Alice", "Bob", "Carol"} {
		id := uuid.NewString()
		if _, err = pool.Exec(ctx, `INSERT INTO users(id,username,password_hash,nickname) VALUES($1,$2,'unused',$3)`, id, "social_"+id, name); err != nil {
			t.Fatal(err)
		}
		token, _ := auth.GenerateAccessToken(cfg.JWTSecret, id, "social_"+id, name, time.Hour)
		ids = append(ids, id)
		tokens = append(tokens, token)
	}
	request := func(method, path, token string, payload any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest(method, "/api"+path, bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	call := func(method, path string, user, status int, payload any) any {
		t.Helper()
		res := request(method, path, tokens[user], payload)
		if res.Code != status {
			t.Fatalf("%s %s: %d %s", method, path, res.Code, res.Body.String())
		}
		var data any
		if err := json.Unmarshal(res.Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		return data
	}
	a, b, c := ids[0], ids[1], ids[2]
	// Public fields do not leak visibility, credentials or invite codes.
	nickname := "新名字" + a[:8]
	profile := map[string]any{"nickname": nickname, "bio": "一起聊聊", "avatar": "", "visibility": "invisible"}
	call("PATCH", "/me", 0, 200, profile)
	pub := call("GET", "/users/"+a, 1, 200, nil).(map[string]any)
	if pub["nickname"] != nickname || pub["visibility"] != nil || pub["password_hash"] != nil || pub["invite_code"] != nil {
		t.Fatalf("public profile: %v", pub)
	}
	profile["avatar"] = "data:image/svg+xml;base64,PHN2Zy8+"
	call("PATCH", "/me", 0, 400, profile)
	profile["avatar"] = ""
	result := call("GET", "/users?q="+nickname, 1, 200, nil).([]any)
	if len(result) != 1 {
		t.Fatalf("search %v", result)
	}
	// Requester cannot accept their own request; strangers cannot send/read others' messages.
	payload := map[string]any{"content": "离线消息", "client_id": uuid.NewString()}
	call("POST", "/messages/"+b, 0, 403, payload)
	call("POST", "/friends/"+b+"/request", 0, 200, nil)
	call("POST", "/friends/"+b+"/accept", 0, 409, nil)
	call("POST", "/friends/"+a+"/accept", 1, 200, nil)
	msg := call("POST", "/messages/"+b, 0, 200, payload).(map[string]any)
	again := call("POST", "/messages/"+b, 0, 200, payload).(map[string]any)
	if msg["id"] != again["id"] {
		t.Fatal("retry duplicated message")
	}
	payload["content"] = "changed"
	call("POST", "/messages/"+b, 0, 409, payload)
	friends := call("GET", "/friends", 1, 200, nil).([]any)
	if len(friends) != 1 || friends[0].(map[string]any)["unread"] != float64(1) {
		t.Fatalf("unread %v", friends)
	}
	history := call("GET", "/messages/"+a, 1, 200, nil).(map[string]any)
	if len(history["messages"].([]any)) != 1 {
		t.Fatal("offline history missing")
	}
	other := call("GET", "/messages/"+a, 2, 200, nil).(map[string]any)
	if len(other["messages"].([]any)) != 0 {
		t.Fatal("third party read messages")
	}
	call("POST", "/messages/"+a+"/read", 1, 200, map[string]any{"last_read_id": msg["id"]})
	friends = call("GET", "/friends", 1, 200, nil).([]any)
	if friends[0].(map[string]any)["unread"] != float64(0) {
		t.Fatal("unread did not clear")
	}
	// Account presence: invisible still appears offline; public DTO never exposes preference.
	ws, _, err := websocket.DefaultDialer.Dial(strings.Replace(ts.URL, "http", "ws", 1)+"/ws/account?token="+tokens[0], nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	go func() {
		for {
			if _, _, err := ws.ReadMessage(); err != nil {
				return
			}
		}
	}()
	friends = call("GET", "/friends", 1, 200, nil).([]any)
	if friends[0].(map[string]any)["online"] != false {
		t.Fatal("invisible leaked online")
	}
	profile["visibility"] = "online"
	call("PATCH", "/me", 0, 200, profile)
	friends = call("GET", "/friends", 1, 200, nil).([]any)
	if friends[0].(map[string]any)["online"] != true {
		t.Fatal("online session missing")
	}
	call("POST", "/friends/"+a+"/block", 1, 200, nil)
	payload["client_id"] = uuid.NewString()
	call("POST", "/messages/"+b, 0, 403, payload)
	call("POST", "/friends/"+b+"/request", 0, 403, nil)
	call("GET", "/messages/"+a, 1, 200, nil)
	call("POST", "/friends/"+a+"/unblock", 1, 200, nil)
	call("POST", "/friends/"+b+"/request", 0, 200, nil)
	call("POST", "/friends/"+a+"/accept", 1, 200, nil)
	// Concurrent creates cannot cross the account quota.
	var wg sync.WaitGroup
	codes := make(chan int, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes <- request("POST", "/rooms", tokens[0], map[string]any{"name": "配额测试"}).Code
		}()
	}
	wg.Wait()
	close(codes)
	made := 0
	for status := range codes {
		if status == 201 {
			made++
		} else if status != 409 {
			t.Fatalf("create got %d", status)
		}
	}
	if made != 3 {
		t.Fatalf("created %d instead of 3", made)
	}
	directory := call("GET", "/rooms?scope=mine", 0, 200, nil).(map[string]any)
	cards := directory["rooms"].([]any)
	if len(cards) != 3 || directory["created_count"] != float64(3) {
		t.Fatal("quota list mismatch")
	}
	room := cards[0].(map[string]any)
	id, number := room["id"].(string), room["room_number"].(string)
	call("PATCH", "/rooms/"+id, 1, 403, map[string]any{"name": "越权"})
	call("PATCH", "/rooms/"+id, 0, 200, map[string]any{"name": "密码房测试", "description": "保留空房", "password": "test-pass"})
	call("PUT", "/rooms/"+id+"/favorite", 1, 200, nil)
	call("PUT", "/rooms/"+id+"/favorite", 1, 200, nil)
	call("POST", "/rooms/join", 1, 403, map[string]any{"room_number": number})
	joined := call("POST", "/rooms/join", 1, 200, map[string]any{"room_number": number, "password": "test-pass"}).(map[string]any)
	roomToken := joined["room_token"].(string)
	socket := dialWS(t, ts.URL, roomToken)
	if !waitPresence(t, socket, 1) {
		t.Fatal("room member not visible")
	}
	socket.Close()
	// No socket remains: business room and number must survive.
	call("POST", "/rooms/join", 0, 200, map[string]any{"room_number": number})
	call("DELETE", "/rooms/"+id, 1, 403, nil)
	call("DELETE", "/rooms/"+id, 0, 200, nil)
	call("POST", "/rooms/join", 0, 404, map[string]any{"room_number": number})
	stale := dialWS(t, ts.URL, roomToken)
	if !waitClose(t, stale, websocket.ClosePolicyViolation) {
		t.Fatal("old token joined dissolved room")
	}
	stale.Close()
	favorites := call("GET", "/rooms?scope=favorites", 1, 200, nil).(map[string]any)["rooms"].([]any)
	if len(favorites) != 1 || favorites[0].(map[string]any)["status"] != "closed" {
		t.Fatalf("closed favorite %v", favorites)
	}
	call("DELETE", "/rooms/"+id+"/favorite", 1, 200, nil)
	call("POST", "/rooms", 0, 201, map[string]any{"name": "释放后的名额"})
	// A transferred room still occupies its creator's quota.
	second := cards[1].(map[string]any)["id"].(string)
	if _, err = pool.Exec(ctx, `UPDATE rooms SET host_user_id=$1 WHERE id=$2`, c, second); err != nil {
		t.Fatal(err)
	}
	call("POST", "/rooms", 0, 409, map[string]any{"name": "不能绕过限额"})
	call("DELETE", "/rooms/"+second, 0, 403, nil)
	call("DELETE", "/rooms/"+second, 2, 200, nil)
	call("POST", "/rooms", 0, 201, map[string]any{"name": "再次释放"})
}
