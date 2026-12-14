package http

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

var errInvalidCursor = errors.New("cursor is not valid: use the next_cursor of a previous response as it was given")

// cursorPayload is opaque to clients, so it can change.
type cursorPayload struct {
	CreatedAt time.Time `json:"created_at"`
	ID        int64     `json:"id"`
}

func encodeCursor(cursor domain.AdCursor) string {
	// Marshaling a time and an integer cannot fail.
	raw, _ := json.Marshal(cursorPayload{CreatedAt: cursor.CreatedAt, ID: int64(cursor.ID)})

	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeCursor(token string) (domain.AdCursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return domain.AdCursor{}, errInvalidCursor
	}

	var payload cursorPayload
	if err := json.Unmarshal(raw, &payload); err != nil || payload.ID <= 0 || payload.CreatedAt.IsZero() {
		return domain.AdCursor{}, errInvalidCursor
	}

	return domain.AdCursor{CreatedAt: payload.CreatedAt, ID: domain.AdID(payload.ID)}, nil
}
