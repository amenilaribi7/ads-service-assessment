package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/usecase"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/common/middleware"
)

const importCaller = "00000000-0000-0000-0000-000000000001"

func newImportAdsServer(fn usecase.ImportAdsFunc) *httptest.Server {
	mux := http.NewServeMux()
	mux.Handle("POST /ads/import", middleware.RequireAuth(handlerImportAds(fn)))

	return httptest.NewServer(mux)
}

// importing answers with the given result.
func importing(result usecase.ImportAdsResult) usecase.ImportAdsFunc {
	return func(context.Context, usecase.ImportAdsRequest) (usecase.ImportAdsResult, error) {
		return result, nil
	}
}

// postImport sends an import with the given Idempotency-Key header (none when empty).
func postImport(t *testing.T, srv *httptest.Server, body any, idempotencyKey string) *http.Response {
	t.Helper()

	encoded, err := json.Marshal(body)
	require.NoError(t, err)

	req, err := http.NewRequest(http.MethodPost, srv.URL+"/ads/import", bytes.NewReader(encoded))
	require.NoError(t, err)
	req.Header.Set("Authorization", importCaller)

	if idempotencyKey != "" {
		req.Header.Set(headerIdempotencyKey, idempotencyKey)
	}

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)

	return resp
}

func TestHandlerImportAds(t *testing.T) {
	body := importAdsBody{Ads: []createAdBody{
		{Title: "bike", PriceCents: 5000, PhotoURL: "https://example.com/bike.jpg"},
		{Title: "scooter", PriceCents: 8000, PhotoURL: "https://example.com/scooter.jpg"},
	}}

	t.Run("returns 201 with all generated IDs on success", func(t *testing.T) {
		srv := newImportAdsServer(importing(usecase.ImportAdsResult{AdIDs: []domain.AdID{10, 11}}))
		defer srv.Close()

		resp := postJSON(t, srv.URL+"/ads/import", body, importCaller)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		assert.Empty(t, resp.Header.Get(headerIdempotentReplayed), "a first import is not a replay")

		var got importAdsResponse
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&got))
		assert.Equal(t, []int64{10, 11}, got.IDs)
	})

	t.Run("passes the authenticated user, every ad and the idempotency key to the usecase", func(t *testing.T) {
		var received usecase.ImportAdsRequest
		srv := newImportAdsServer(func(_ context.Context, req usecase.ImportAdsRequest) (usecase.ImportAdsResult, error) {
			received = req

			return usecase.ImportAdsResult{AdIDs: []domain.AdID{1, 2}}, nil
		})
		defer srv.Close()

		resp := postImport(t, srv, body, "retry-me-1")
		defer resp.Body.Close()

		assert.Equal(t, domain.UserID(importCaller), received.OwnerID)
		assert.Equal(t, "retry-me-1", received.IdempotencyKey)
		assert.Equal(t, []usecase.ImportedAd{
			{Title: "bike", PriceCents: 5000, PhotoURL: "https://example.com/bike.jpg"},
			{Title: "scooter", PriceCents: 8000, PhotoURL: "https://example.com/scooter.jpg"},
		}, received.Ads)
	})

	t.Run("without the header the import is not idempotent but still works", func(t *testing.T) {
		var received usecase.ImportAdsRequest
		srv := newImportAdsServer(func(_ context.Context, req usecase.ImportAdsRequest) (usecase.ImportAdsResult, error) {
			received = req

			return usecase.ImportAdsResult{}, nil
		})
		defer srv.Close()

		resp := postImport(t, srv, body, "")
		defer resp.Body.Close()

		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		assert.Empty(t, received.IdempotencyKey)
	})

	t.Run("a replay answers like the first import and says so", func(t *testing.T) {
		srv := newImportAdsServer(importing(usecase.ImportAdsResult{AdIDs: []domain.AdID{10, 11}, Replayed: true}))
		defer srv.Close()

		resp := postImport(t, srv, body, "retry-me-1")
		defer resp.Body.Close()

		assert.Equal(t, http.StatusCreated, resp.StatusCode, "same status as the original answer")
		assert.Equal(t, "true", resp.Header.Get(headerIdempotentReplayed))

		var got importAdsResponse
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&got))
		assert.Equal(t, []int64{10, 11}, got.IDs)
	})

	t.Run("returns 201 with an empty IDs array when the body has no ads", func(t *testing.T) {
		srv := newImportAdsServer(importing(usecase.ImportAdsResult{}))
		defer srv.Close()

		resp := postJSON(t, srv.URL+"/ads/import", importAdsBody{Ads: []createAdBody{}}, importCaller)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusCreated, resp.StatusCode)

		var raw map[string]json.RawMessage
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&raw))
		assert.JSONEq(t, `[]`, string(raw["ids"]), "an empty array, never null")
	})

	t.Run("returns 401 when Authorization header is missing", func(t *testing.T) {
		srv := newImportAdsServer(func(context.Context, usecase.ImportAdsRequest) (usecase.ImportAdsResult, error) {
			t.Fatal("usecase should not be called")

			return usecase.ImportAdsResult{}, nil
		})
		defer srv.Close()

		resp := postJSON(t, srv.URL+"/ads/import", body, "")
		defer resp.Body.Close()

		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	})

	t.Run("returns 400 on invalid body", func(t *testing.T) {
		srv := newImportAdsServer(func(context.Context, usecase.ImportAdsRequest) (usecase.ImportAdsResult, error) {
			t.Fatal("usecase should not be called")

			return usecase.ImportAdsResult{}, nil
		})
		defer srv.Close()

		resp := postJSON(t, srv.URL+"/ads/import", map[string]any{"unknown": true}, importCaller)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
		assert.Equal(t, "invalid_body", readProblem(t, resp).Code)
	})

	t.Run("returns 400 for an invalid idempotency key, without calling the usecase", func(t *testing.T) {
		srv := newImportAdsServer(func(context.Context, usecase.ImportAdsRequest) (usecase.ImportAdsResult, error) {
			t.Fatal("usecase should not be called")

			return usecase.ImportAdsResult{}, nil
		})
		defer srv.Close()

		resp := postImport(t, srv, body, strings.Repeat("k", maxIdempotencyKeyLength+1))
		defer resp.Body.Close()

		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
		assert.Equal(t, "invalid_idempotency_key", readProblem(t, resp).Code)
	})

	failures := map[string]struct {
		err        error
		wantStatus int
		wantCode   string
	}{
		"returns 422 with the invalid fields": {
			&domain.ValidationError{Fields: []domain.FieldError{{Field: "ads[1].price_cents", Message: "must not be negative"}}},
			http.StatusUnprocessableEntity, "invalid_input",
		},
		"returns 422 when the key was used for different ads": {fmt.Errorf("wrapped: %w", domain.ErrIdempotencyKeyReused), http.StatusUnprocessableEntity, "idempotency_key_reused"},
		"returns 401 when the owner does not exist":           {fmt.Errorf("wrapped: %w", domain.ErrUserNotFound), http.StatusUnauthorized, "unknown_user"},
		"returns 503 when the owner cannot be verified":       {fmt.Errorf("wrapped: %w", domain.ErrUserServiceUnavailable), http.StatusServiceUnavailable, "users_service_unavailable"},
		"returns 500 and hides the cause of an unknown error": {errors.New("db down"), http.StatusInternalServerError, "internal_error"},
	}

	for name, tc := range failures {
		t.Run(name, func(t *testing.T) {
			srv := newImportAdsServer(func(context.Context, usecase.ImportAdsRequest) (usecase.ImportAdsResult, error) {
				return usecase.ImportAdsResult{}, tc.err
			})
			defer srv.Close()

			resp := postJSON(t, srv.URL+"/ads/import", body, importCaller)
			defer resp.Body.Close()

			assert.Equal(t, tc.wantStatus, resp.StatusCode)
			assert.Equal(t, tc.wantCode, readProblem(t, resp).Code)
		})
	}
}

func TestParseIdempotencyKey(t *testing.T) {
	parse := func(header string, present bool) (string, error) {
		req := httptest.NewRequest(http.MethodPost, "/ads/import", nil)
		if present {
			req.Header.Set(headerIdempotencyKey, header)
		}

		return parseIdempotencyKey(req)
	}

	t.Run("an absent or blank header means no key", func(t *testing.T) {
		for _, header := range []string{"", "   "} {
			key, err := parse(header, true)

			require.NoError(t, err)
			assert.Empty(t, key)
		}

		key, err := parse("", false)
		require.NoError(t, err)
		assert.Empty(t, key)
	})

	t.Run("accepts a UUID, and the longest allowed key", func(t *testing.T) {
		for _, valid := range []string{"6f1c1d9a-52de-4c9e-9a64-3c2f0b1d7a11", strings.Repeat("k", maxIdempotencyKeyLength), "a", "~!@#"} {
			key, err := parse(valid, true)

			require.NoError(t, err, valid)
			assert.Equal(t, valid, key)
		}
	})

	t.Run("trims the spaces around the key", func(t *testing.T) {
		key, err := parse("  abc  ", true)

		require.NoError(t, err)
		assert.Equal(t, "abc", key)
	})

	t.Run("rejects a key that is too long or has spaces or non ASCII characters inside", func(t *testing.T) {
		for _, invalid := range []string{strings.Repeat("k", maxIdempotencyKeyLength+1), "two words", "clé"} {
			_, err := parse(invalid, true)

			assert.Error(t, err, invalid)
		}
	})
}
