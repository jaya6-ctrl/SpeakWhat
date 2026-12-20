package livekit

import (
	"time"

	"github.com/livekit/protocol/auth"
)

// NewAccessToken 为指定房间和用户签发 LiveKit 媒体令牌。
func NewAccessToken(apiKey, apiSecret, room, identity string) (string, error) {
	at := auth.NewAccessToken(apiKey, apiSecret)
	at.SetIdentity(identity)
	at.SetName(identity)
	at.SetValidFor(24 * time.Hour)
	// Join as a listener. The authenticated room socket grants permission only
	// after checking this room's moderation state (including on reconnect).
	canPublish := false
	canPublishData := false
	canSubscribe := true
	at.AddGrant(&auth.VideoGrant{
		RoomJoin:       true,
		Room:           room,
		CanPublish:     &canPublish,
		CanSubscribe:   &canSubscribe,
		CanPublishData: &canPublishData,
	})
	return at.ToJWT()
}
