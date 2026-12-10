package http

import (
	"encoding/base64"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

func TestCursor(t *testing.T) {
	t.Run("a decoded cursor is the encoded position, to the microsecond", func(t *testing.T) {
		// PostgreSQL keeps microseconds: losing them would make a page skip or repeat ads.
		position := domain.AdCursor{CreatedAt: time.Date(2026, 3, 4, 5, 6, 7, 123456000, time.UTC), ID: 987654321}

		got, err := decodeCursor(encodeCursor(position))

		require.NoError(t, err)
		assert.True(t, position.CreatedAt.Equal(got.CreatedAt))
		assert.Equal(t, position.ID, got.ID)
	})

	t.Run("a cursor is safe to put in a URL without escaping", func(t *testing.T) {
		token := encodeCursor(domain.AdCursor{CreatedAt: time.Now(), ID: 1})

		assert.Regexp(t, `^[A-Za-z0-9_-]+$`, token)
	})

	invalid := map[string]string{
		"not base64":         "***not base64***",
		"not json":           base64.RawURLEncoding.EncodeToString([]byte("hello")),
		"missing id":         base64.RawURLEncoding.EncodeToString([]byte(`{"created_at":"2026-01-01T00:00:00Z"}`)),
		"negative id":        base64.RawURLEncoding.EncodeToString([]byte(`{"created_at":"2026-01-01T00:00:00Z","id":-4}`)),
		"missing created_at": base64.RawURLEncoding.EncodeToString([]byte(`{"id":4}`)),
		"empty":              "",
	}

	for name, token := range invalid {
		t.Run("rejects a cursor that is "+name, func(t *testing.T) {
			_, err := decodeCursor(token)

			assert.ErrorIs(t, err, errInvalidCursor)
		})
	}
}
