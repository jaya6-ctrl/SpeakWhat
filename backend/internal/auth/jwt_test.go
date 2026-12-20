package auth

import (
	"testing"
	"time"
)

func TestAccessTokenRoundTrip(t *testing.T) {
	token, err := GenerateAccessToken("secret", "user-1", "alice", "Alice", time.Hour)
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}

	claims, err := ParseToken("secret", token)
	if err != nil {
		t.Fatalf("parse token: %v", err)
	}
	if claims.UserID != "user-1" || claims.Username != "alice" || claims.Nickname != "Alice" {
		t.Fatalf("unexpected claims: %+v", claims)
	}
}

func TestRoomTokenRoundTrip(t *testing.T) {
	token, err := GenerateRoomToken("secret", "user-1", "alice", "Alice", "room-1", "host", time.Hour)
	if err != nil {
		t.Fatalf("generate room token: %v", err)
	}

	claims, err := ParseToken("secret", token)
	if err != nil {
		t.Fatalf("parse room token: %v", err)
	}
	if claims.RoomID != "room-1" || claims.Role != "host" {
		t.Fatalf("unexpected claims: %+v", claims)
	}
}

func TestParseTokenRejectsWrongSecret(t *testing.T) {
	token, err := GenerateAccessToken("secret", "u", "n", "N", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseToken("other-secret", token); err == nil {
		t.Fatal("expected error for wrong secret")
	}
}

func TestParseTokenRejectsExpired(t *testing.T) {
	token, err := GenerateAccessToken("secret", "u", "n", "N", -time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseToken("secret", token); err == nil {
		t.Fatal("expected error for expired token")
	}
}
