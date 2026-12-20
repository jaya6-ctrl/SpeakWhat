package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"speakwhat/internal/config"
	"testing"
)

type recordedMute struct {
	room, user string
	muted      bool
}
type testMuter struct {
	calls []recordedMute
	err   error
}

func (m *testMuter) MuteParticipantAudio(_ context.Context, room, user string, muted bool) error {
	m.calls = append(m.calls, recordedMute{room, user, muted})
	return m.err
}
func sendAction(c *Client, kind, target string, muted bool) {
	payload, _ := json.Marshal(map[string]any{"user_id": target, "muted": muted})
	c.handleIncoming(wsIncoming{Type: kind, Payload: payload})
}
func moderationFixture() (*Hub, *Client, *Client, *testMuter) {
	m := &testMuter{}
	h := NewHub(nil, nil, config.Config{}, m)
	host := &Client{hub: h, userID: "host", roomID: "room-a", send: make(chan []byte, 32)}
	guest := &Client{hub: h, userID: "guest", roomID: "room-a", send: make(chan []byte, 32)}
	h.hosts["room-a"] = "host"
	h.register(host)
	h.register(guest)
	return h, host, guest, m
}
func TestModerationRoomIsolationAndRelease(t *testing.T) {
	h, host, guest, m := moderationFixture()
	sendAction(host, "mute", guest.userID, true)
	sendAction(host, "voice_mute", guest.userID, true)
	if !h.isMuted("room-a", "guest") || !h.isVoiceMuted("room-a", "guest") {
		t.Fatal("room A should be muted")
	}
	if h.isMuted("room-b", "guest") || h.isVoiceMuted("room-b", "guest") {
		t.Fatal("mute leaked into room B")
	}
	sendAction(guest, "voice_ready", "", false)
	if !m.calls[len(m.calls)-1].muted {
		t.Fatal("reconnect bypassed room mute")
	}
	sendAction(host, "voice_mute", "guest", false)
	if h.isVoiceMuted("room-a", "guest") {
		t.Fatal("release did not clear voice mute")
	}
	if !h.isMuted("room-a", "guest") {
		t.Fatal("voice release cleared unrelated text mute")
	}
	if m.calls[len(m.calls)-1].muted {
		t.Fatal("release did not restore publish permission")
	}
	sendAction(host, "mute", "guest", false)
	if h.isMuted("room-a", "guest") {
		t.Fatal("text release failed")
	}
	guest.roomID = "room-b"
	sendAction(guest, "voice_ready", "", false)
	last := m.calls[len(m.calls)-1]
	if last.room != "room-b" || last.muted {
		t.Fatal("new room should permit voice")
	}
}
func TestModerationRejectsNonHostSelfAndAbsentTarget(t *testing.T) {
	h, host, guest, m := moderationFixture()
	sendAction(guest, "voice_mute", "host", true)
	sendAction(host, "voice_mute", "host", true)
	sendAction(host, "voice_mute", "absent", true)
	sendAction(guest, "mute", "host", true)
	if len(m.calls) != 0 || h.isMuted("room-a", "host") {
		t.Fatal("unauthorized moderation accepted")
	}
	guest.kicked.Store(true)
	sendAction(guest, "voice_ready", "", false)
	if len(m.calls) != 0 {
		t.Fatal("kicked socket granted publish permission")
	}
}
func TestFailedVoiceReleasePreservesState(t *testing.T) {
	h, host, _, m := moderationFixture()
	h.setVoiceMuted("room-a", "guest", true)
	m.err = errors.New("media server unavailable")
	sendAction(host, "voice_mute", "guest", false)
	if !h.isVoiceMuted("room-a", "guest") {
		t.Fatal("failed operation incorrectly cleared room state")
	}
	m.err = nil
	sendAction(host, "voice_mute", "guest", false)
	if h.isVoiceMuted("room-a", "guest") {
		t.Fatal("retry failed to release mute")
	}
}
