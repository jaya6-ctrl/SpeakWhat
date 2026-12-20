package handlers

import (
	"crypto/sha256"
	"encoding/base64"
	"github.com/gin-gonic/gin"
	lkauth "github.com/livekit/protocol/auth"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMediaWebhookVerifiesSignatureAndReappliesRoomPolicy(t *testing.T) {
	h, _, _, m := moderationFixture()
	h.cfg.LiveKitAPIKey = "key"
	h.cfg.LiveKitAPISecret = "test-webhook-secret-for-local-testing"
	h.setVoiceMuted("room-a", "guest", true)
	body := `{"event":"participant_joined","room":{"name":"room-a"},"participant":{"identity":"guest"}}`
	checksum := sha256.Sum256([]byte(body))
	token, err := lkauth.NewAccessToken(h.cfg.LiveKitAPIKey, h.cfg.LiveKitAPISecret).SetSha256(base64.StdEncoding.EncodeToString(checksum[:])).ToJWT()
	if err != nil {
		t.Fatal(err)
	}
	call := func(payload, authorization string) int {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/internal/livekit/webhook", strings.NewReader(payload))
		c.Request.Header.Set("Authorization", authorization)
		h.MediaWebhook(c)
		c.Writer.WriteHeaderNow()
		return w.Code
	}
	if call(body, "") != 401 || len(m.calls) != 0 {
		t.Fatal("unsigned callback accepted")
	}
	if call(strings.Replace(body, "guest", "attacker", 1), token) != 401 {
		t.Fatal("tampered callback accepted")
	}
	if call(body, token) != 200 || len(m.calls) != 1 || !m.calls[0].muted {
		t.Fatal("reconnect escaped mute policy")
	}
	h.setVoiceMuted("room-a", "guest", false)
	if call(body, token) != 200 || m.calls[1].muted {
		t.Fatal("released participant still denied")
	}
}
