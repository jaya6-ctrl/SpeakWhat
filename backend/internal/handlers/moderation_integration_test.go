//go:build integration

package handlers

import (
	"context"
	"github.com/google/uuid"
	"os"
	"speakwhat/internal/config"
	"speakwhat/internal/db"
	"strings"
	"testing"
)

func TestModerationPersistsAcrossHubRestart(t *testing.T) {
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
	if err := db.RunMigrations(ctx, pool); err != nil {
		t.Fatal(err)
	}
	userID, roomA, roomB := uuid.NewString(), uuid.NewString(), uuid.NewString()
	_, err = pool.Exec(ctx, `INSERT INTO users(id,username,password_hash,nickname) VALUES($1,$2,'test-only','Regression')`, userID, userID)
	if err != nil {
		t.Fatal(err)
	}
	for _, room := range []string{roomA, roomB} {
		_, err = pool.Exec(ctx, `INSERT INTO rooms(id,room_number,host_user_id) VALUES($1,$2,$3)`, room, room, userID)
		if err != nil {
			t.Fatal(err)
		}
	}
	first := NewHub(pool, nil, config.Config{}, nil)
	for _, voice := range []bool{false, true} {
		if err := first.storeModeration(ctx, roomA, userID, voice, true); err != nil {
			t.Fatal(err)
		}
	}
	second := NewHub(pool, nil, config.Config{}, nil)
	for _, room := range []string{roomA, roomB} {
		if err := second.loadModeration(ctx, room, userID); err != nil {
			t.Fatal(err)
		}
	}
	if !second.isMuted(roomA, userID) || !second.isVoiceMuted(roomA, userID) {
		t.Fatal("restart lost room moderation")
	}
	if second.isMuted(roomB, userID) || second.isVoiceMuted(roomB, userID) {
		t.Fatal("account mute leaked to another room")
	}
	if err := second.storeModeration(ctx, roomA, userID, true, false); err != nil {
		t.Fatal(err)
	}
	third := NewHub(pool, nil, config.Config{}, nil)
	if err := third.loadModeration(ctx, roomA, userID); err != nil {
		t.Fatal(err)
	}
	if third.isVoiceMuted(roomA, userID) || !third.isMuted(roomA, userID) {
		t.Fatal("release persistence corrupted unrelated permission")
	}
}
