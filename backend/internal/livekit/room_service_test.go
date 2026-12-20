package livekit

import (
	"context"
	lkproto "github.com/livekit/protocol/livekit"
	"google.golang.org/protobuf/proto"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMuteUsesRoomPermissionNotRemoteUnmute(t *testing.T) {
	var requests []*lkproto.UpdateParticipantRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/twirp/livekit.RoomService/UpdateParticipant" {
			t.Errorf("unexpected media API: %s", r.URL.Path)
		}
		body := &lkproto.UpdateParticipantRequest{}
		raw, _ := io.ReadAll(r.Body)
		if err := proto.Unmarshal(raw, body); err != nil {
			t.Error(err)
		}
		requests = append(requests, body)
		w.Header().Set("Content-Type", "application/protobuf")
		response, _ := proto.Marshal(&lkproto.ParticipantInfo{Identity: "guest"})
		_, _ = w.Write(response)
	}))
	defer server.Close()
	service := NewRoomService(server.URL, "testkey", "test-secret-long-enough-for-local-only")
	for _, muted := range []bool{true, false} {
		if err := service.MuteParticipantAudio(context.Background(), "room-a", "guest", muted); err != nil {
			t.Fatal(err)
		}
	}
	if len(requests) != 2 {
		t.Fatalf("calls=%d", len(requests))
	}
	for i, body := range requests {
		if body.Room != "room-a" || body.Identity != "guest" {
			t.Fatal("room or identity not scoped")
		}
		permission := body.Permission
		publish := permission.CanPublish
		if publish != (i == 1) {
			t.Fatalf("unexpected permission: %v", permission)
		}
		if !permission.CanSubscribe {
			t.Fatal("mute must preserve listening")
		}
	}
}
