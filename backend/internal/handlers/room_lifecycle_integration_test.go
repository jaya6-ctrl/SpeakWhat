//go:build integration

package handlers

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	lkauth "github.com/livekit/protocol/auth"
	"net/http/httptest"
	"os"
	"speakwhat/internal/auth"
	"speakwhat/internal/config"
	"speakwhat/internal/db"
	"strings"
	"testing"
)

type cleanupMuter struct {
	testMuter
	fail    bool
	deleted []string
}

func (m *cleanupMuter) DeleteRoom(_ context.Context, room string) error {
	m.deleted = append(m.deleted, room)
	if m.fail {
		return errors.New("media unavailable")
	}
	return nil
}

func TestDissolvedRoomCleanupAndStaleMedia(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if !strings.Contains(url, "speakwhat_regression") {
		t.Skip("requires isolated regression database")
	}
	ctx := context.Background()
	pool, err := db.NewPostgres(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err = db.RunMigrations(ctx, pool); err != nil {
		t.Fatal(err)
	}
	user, room := uuid.NewString(), uuid.NewString()
	if _, err = pool.Exec(ctx, `INSERT INTO users(id,username,password_hash,nickname) VALUES($1,$2,'unused','Owner')`, user, user); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO rooms(id,room_number,host_user_id) VALUES($1,$2,$3)`, room, room, user); err != nil {
		t.Fatal(err)
	}
	media := &cleanupMuter{fail: true}
	cfg := config.Config{LiveKitAPIKey: "devkey", LiveKitAPISecret: "regression-secret-for-local-testing-only"}
	hub := NewHub(pool, nil, cfg, media)
	h := NewRoomHandler(pool, cfg, hub)
	client := &Client{hub: hub, userID: user, roomID: room, send: make(chan []byte, 4), kickCh: make(chan string, 1)}
	hub.register(client)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("DELETE", "/rooms/"+room, nil)
	c.Params = gin.Params{{Key: "id", Value: room}}
	c.Set("claims", &auth.Claims{UserID: user})
	h.Dissolve(c)
	if w.Code != 200 {
		t.Fatalf("dissolve %d %s", w.Code, w.Body.String())
	}
	if !client.kicked.Load() || len(client.kickCh) != 1 || hub.onlineUsersCount(room) != 0 {
		t.Fatal("active client not removed")
	}
	var status string
	var pending bool
	if err = pool.QueryRow(ctx, `SELECT status,EXISTS(SELECT 1 FROM media_cleanup WHERE room_id=$1) FROM rooms WHERE id=$1`, room).Scan(&status, &pending); err != nil {
		t.Fatal(err)
	}
	if status != "closed" || !pending {
		t.Fatal("media outage reopened room or lost cleanup retry")
	}
	client.handleIncoming(wsIncoming{Type: "voice_ready"})
	if len(media.calls) != 0 {
		t.Fatal("closed participant regained publishing")
	}
	media.fail = false
	hub.cleanupMediaRoom(ctx, room)
	if err = pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM media_cleanup WHERE room_id=$1)`, room).Scan(&pending); err != nil || pending {
		t.Fatal("cleanup retry did not complete")
	}
	// A previously issued/refreshed media token can recreate an ephemeral SFU
	// room, but its signed join callback must delete it rather than grant voice.
	body := `{"event":"participant_joined","room":{"name":"` + room + `"},"participant":{"identity":"` + user + `"}}`
	checksum := sha256.Sum256([]byte(body))
	token, err := lkauth.NewAccessToken(cfg.LiveKitAPIKey, cfg.LiveKitAPISecret).SetSha256(base64.StdEncoding.EncodeToString(checksum[:])).ToJWT()
	if err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/internal/livekit/webhook", strings.NewReader(body))
	c.Request.Header.Set("Authorization", token)
	hub.MediaWebhook(c)
	c.Writer.WriteHeaderNow()
	if w.Code != 200 || len(media.deleted) != 3 || len(media.calls) != 0 {
		t.Fatalf("stale media accepted: code=%d deleted=%v", w.Code, media.deleted)
	}
}
