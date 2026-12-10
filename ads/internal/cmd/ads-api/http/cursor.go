package http

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

var errInvalidCursor = errors.New("cursor is not valid: use the next_cursor of a previous response as it was given")

// cursorPayload is what a cursor contains. Callers must treat the cursor as an opaque token, which leaves the freedom to change this later without breaking them.
type cursorPayload struct {
	CreatedAt time.Time `json:"created_at"`
	ID        int64     `json:"id"`
}

// encodeCursor turns a position in the list of ads into the opaque token given to clients as next_cursor.
func encodeCursor(cursor domain.AdCursor) string {
	// Marshaling a time and an integer cannot fail.
	raw, _ := json.Marshal(cursorPayload{CreatedAt: cursor.CreatedAt, ID: int64(cursor.ID)})

	return base64.RawURLEncoding.EncodeToString(raw)
}

// decodeCursor turns a token given by a client back into a position in the list of ads.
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
