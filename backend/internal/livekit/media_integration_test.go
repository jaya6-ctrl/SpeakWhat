//go:build integration

package livekit

import (
	"context"
	"github.com/google/uuid"
	lkproto "github.com/livekit/protocol/livekit"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
	"os"
	"testing"
	"time"
)

func TestRealMediaMuteReleaseAndRoomIsolation(t *testing.T) {
	url := os.Getenv("TEST_LIVEKIT_URL")
	if url == "" {
		t.Skip("set TEST_LIVEKIT_URL for isolated media test")
	}
	key, secret := "devkey", "regression-secret-for-local-testing-only"
	service := NewRoomService(url, key, secret)
	roomA, roomB, user := uuid.NewString(), uuid.NewString(), uuid.NewString()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	connect := func(name string) *lksdk.Room {
		t.Helper()
		token, err := NewAccessToken(key, secret, name, user)
		if err != nil {
			t.Fatal(err)
		}
		room, err := lksdk.ConnectToRoomWithToken(url, token, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(room.Disconnect)
		return room
	}
	a := connect(roomA)
	b := connect(roomB)
	_ = b
	permission := func(name string, want bool, tracks int) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			info, err := service.client.GetParticipant(ctx, &lkproto.RoomParticipantIdentity{Room: name, Identity: user})
			if err == nil && info.Permission.CanPublish == want && len(info.Tracks) == tracks {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("room %s did not reach publish=%v tracks=%d", name, want, tracks)
	}
	permission(roomA, false, 0)
	for _, name := range []string{roomA, roomB} {
		if err := service.MuteParticipantAudio(ctx, name, user, false); err != nil {
			t.Fatal(err)
		}
		permission(name, true, 0)
	}
	publish := func() {
		t.Helper()
		track, err := lksdk.NewLocalSampleTrack(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = track.Close() })
		if _, err = a.LocalParticipant.PublishTrack(track, &lksdk.TrackPublicationOptions{Source: lkproto.TrackSource_MICROPHONE}); err != nil {
			t.Fatal(err)
		}
		go func() {
			ticker := time.NewTicker(20 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					_ = track.WriteSample(media.Sample{Data: []byte{0xf8, 0xff, 0xfe}, Duration: 20 * time.Millisecond}, nil)
				}
			}
		}()
	}
	publish()
	permission(roomA, true, 1)
	if err := service.MuteParticipantAudio(ctx, roomA, user, true); err != nil {
		t.Fatal(err)
	}
	permission(roomA, false, 0)
	permission(roomB, true, 0)
	if err := service.MuteParticipantAudio(ctx, roomA, user, false); err != nil {
		t.Fatal(err)
	}
	permission(roomA, true, 0) // releasing permission must not activate the old mic
	publish()
	permission(roomA, true, 1)
	t.Log("real LiveKit: publish -> revoke/unpublish -> release -> republish; same account in room B unaffected")
}
