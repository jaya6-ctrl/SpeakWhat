package handlers

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
)

// Call under moderationMu so reconnects cannot overwrite a newer moderation action.
func (h *Hub) loadModeration(ctx context.Context, roomID, userID string) error {
	if h.db == nil {
		return nil
	}
	var textMuted, voiceMuted bool
	err := h.db.QueryRow(ctx, `SELECT text_muted, voice_muted FROM room_moderation WHERE room_id=$1 AND user_id=$2`, roomID, userID).Scan(&textMuted, &voiceMuted)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	h.setMuted(roomID, userID, textMuted)
	h.setVoiceMuted(roomID, userID, voiceMuted)
	return nil
}

func (h *Hub) storeModeration(ctx context.Context, roomID, userID string, voice, muted bool) error {
	if h.db != nil {
		query := `INSERT INTO room_moderation(room_id,user_id,text_muted) VALUES($1,$2,$3) ON CONFLICT(room_id,user_id) DO UPDATE SET text_muted=EXCLUDED.text_muted`
		if voice {
			query = `INSERT INTO room_moderation(room_id,user_id,voice_muted) VALUES($1,$2,$3) ON CONFLICT(room_id,user_id) DO UPDATE SET voice_muted=EXCLUDED.voice_muted`
		}
		if _, err := h.db.Exec(ctx, query, roomID, userID, muted); err != nil {
			return err
		}
	}
	if voice {
		h.setVoiceMuted(roomID, userID, muted)
	} else {
		h.setMuted(roomID, userID, muted)
	}
	return nil
}
