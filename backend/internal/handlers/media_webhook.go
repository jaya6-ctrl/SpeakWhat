package handlers

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	lkauth "github.com/livekit/protocol/auth"
	"github.com/livekit/protocol/webhook"
)

// MediaWebhook rechecks room policy for full media reconnects, including clients
// which reconnect with a previously refreshed LiveKit token. It is authenticated
// by LiveKit and only routed on the internal backend network.
func (h *Hub) MediaWebhook(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 256*1024)
	event, err := webhook.ReceiveWebhookEvent(c.Request, lkauth.NewSimpleKeyProvider(h.cfg.LiveKitAPIKey, h.cfg.LiveKitAPISecret))
	if err != nil {
		c.Status(http.StatusUnauthorized)
		return
	}
	if event.Event != "participant_joined" || event.Room == nil || event.Participant == nil {
		c.Status(http.StatusOK)
		return
	}
	h.moderationMu.Lock()
	defer h.moderationMu.Unlock()
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
	defer cancel()
	roomID, userID := event.Room.Name, event.Participant.Identity
	if h.db != nil {
		var active bool
		if h.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM rooms WHERE id::text=$1 AND status='active')`, roomID).Scan(&active) != nil {
			c.Status(503)
			return
		}
		if !active {
			if cleaner, ok := h.muter.(mediaRoomDeleter); ok {
				if cleaner.DeleteRoom(ctx, roomID) != nil {
					c.Status(503)
					return
				}
			}
			c.Status(200)
			return
		}
	}
	if err := h.loadModeration(ctx, roomID, userID); err != nil {
		c.Status(http.StatusServiceUnavailable)
		return
	}
	denied := !h.hasUser(roomID, userID) || h.isVoiceMuted(roomID, userID)
	if h.muter == nil {
		c.Status(http.StatusServiceUnavailable)
		return
	}
	if err := h.muter.MuteParticipantAudio(ctx, roomID, userID, denied); err != nil {
		c.Status(http.StatusServiceUnavailable)
		return
	}
	c.Status(http.StatusOK)
}
