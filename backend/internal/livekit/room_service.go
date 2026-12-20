package livekit

import (
	"context"

	livekitproto "github.com/livekit/protocol/livekit"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/twitchtv/twirp"
)

// ParticipantMuter 抽象“强制关闭/恢复参与者麦克风”的能力，便于测试替换。
type ParticipantMuter interface {
	MuteParticipantAudio(ctx context.Context, room, identity string, muted bool) error
}

// RoomService 封装 LiveKit RoomService 管理接口。
type RoomService struct {
	client *lksdk.RoomServiceClient
}

func NewRoomService(url, apiKey, apiSecret string) *RoomService {
	return &RoomService{
		client: lksdk.NewRoomServiceClient(url, apiKey, apiSecret),
	}
}

func (s *RoomService) DeleteRoom(ctx context.Context, room string) error {
	_, err := s.client.DeleteRoom(ctx, &livekitproto.DeleteRoomRequest{Room: room})
	if e, ok := err.(twirp.Error); ok && e.Code() == twirp.NotFound {
		return nil
	}
	return err
}

// MuteParticipantAudio changes room-scoped publish permission. Revoking it
// unpublishes existing tracks and prevents new publications. Granting it never
// remotely activates a microphone: the participant must choose to speak.
func (s *RoomService) MuteParticipantAudio(ctx context.Context, room, identity string, muted bool) error {
	if s == nil || s.client == nil {
		return nil
	}

	_, err := s.client.UpdateParticipant(ctx, &livekitproto.UpdateParticipantRequest{
		Room: room, Identity: identity,
		Permission: &livekitproto.ParticipantPermission{
			CanSubscribe: true, CanPublish: !muted,
			CanPublishSources: []livekitproto.TrackSource{livekitproto.TrackSource_MICROPHONE},
		},
	})
	// A chat-only or temporarily disconnected user has no media participant.
	// The room policy is still stored and reapplied when their voice reconnects.
	if twerr, ok := err.(twirp.Error); ok && twerr.Code() == twirp.NotFound {
		return nil
	}
	return err
}
