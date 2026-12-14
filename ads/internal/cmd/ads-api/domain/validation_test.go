package domain_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

func fieldsOf(t *testing.T, err error) map[string]string {
	t.Helper()

	var validationErr *domain.ValidationError
	require.True(t, errors.As(err, &validationErr), "want a *ValidationError, got %v", err)

	fields := make(map[string]string, len(validationErr.Fields))
	for _, f := range validationErr.Fields {
		fields[f.Field] = f.Message
	}

	return fields
}

func TestValidateNewAd(t *testing.T) {
	const validURL = "https://example.com/bike.jpg"

	t.Run("accepts a valid ad, including a free one and plain http", func(t *testing.T) {
		assert.NoError(t, domain.ValidateNewAd(15000, validURL))
		assert.NoError(t, domain.ValidateNewAd(0, validURL))
		assert.NoError(t, domain.ValidateNewAd(1, "http://example.com/a.png"))
	})

	t.Run("matches ErrInvalidInput", func(t *testing.T) {
		assert.ErrorIs(t, domain.ValidateNewAd(-1, validURL), domain.ErrInvalidInput)
	})

	t.Run("rejects a negative price", func(t *testing.T) {
		assert.Contains(t, fieldsOf(t, domain.ValidateNewAd(-1, validURL)), "price_cents")
	})

	t.Run("rejects a photo url that is not an absolute http(s) URL", func(t *testing.T) {
		for _, raw := range []string{"", "  ", "not a url", "ftp://example.com/a.jpg", "https://", "/relative/path.jpg", "javascript:alert(1)", "data:text/html,x"} {
			assert.Contains(t, fieldsOf(t, domain.ValidateNewAd(1, raw)), "photo_url", raw)
		}
	})

	t.Run("reports every invalid field at once", func(t *testing.T) {
		assert.Len(t, fieldsOf(t, domain.ValidateNewAd(-5, "")), 2)
	})

	t.Run("error message names the fields", func(t *testing.T) {
		err := domain.ValidateNewAd(-1, "x")

		assert.EqualError(t, err, "invalid input: price_cents: must not be negative; photo_url: must be an absolute http or https URL")
	})
}
