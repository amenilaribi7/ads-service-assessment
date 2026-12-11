package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/usecase"
)

type problemResponse struct {
	Title  string `json:"title"`
	Status int    `json:"status"`
	Code   string `json:"code"`
	Detail string `json:"detail"`
	Errors []struct {
		Field   string `json:"field"`
		Message string `json:"message"`
	} `json:"errors"`
}

func readProblem(t *testing.T, resp *http.Response) problemResponse {
	t.Helper()

	assert.Equal(t, "application/problem+json", resp.Header.Get("Content-Type"))

	var body problemResponse
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	assert.Equal(t, resp.StatusCode, body.Status)

	return body
}

func TestWriteError(t *testing.T) {
	cases := map[string]struct {
		err        error
		wantStatus int
		wantCode   string
	}{
		"not found":          {fmt.Errorf("unable to get ad: %w", adsdao.ErrNotFound), http.StatusNotFound, "ad_not_found"},
		"forbidden":          {fmt.Errorf("wrapped: %w", domain.ErrForbidden), http.StatusForbidden, "forbidden"},
		"unknown user":       {fmt.Errorf("wrapped: %w", domain.ErrUserNotFound), http.StatusUnauthorized, "unknown_user"},
		"users service down": {fmt.Errorf("wrapped: %w", domain.ErrUserServiceUnavailable), http.StatusServiceUnavailable, "users_service_unavailable"},
		"validation": {
			&domain.ValidationError{Fields: []domain.FieldError{{Field: "title", Message: "must not be blank"}}},
			http.StatusUnprocessableEntity, "invalid_input",
		},
		"unexpected": {errors.New("pq: connection refused at 10.0.0.3"), http.StatusInternalServerError, "internal_error"},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()

			writeError(rec, httptest.NewRequest(http.MethodGet, "/", nil), tc.err)

			resp := rec.Result()
			defer resp.Body.Close()

			assert.Equal(t, tc.wantStatus, resp.StatusCode)
			assert.Equal(t, tc.wantCode, readProblem(t, resp).Code)
		})
	}

	t.Run("does not leak the cause of an unexpected error", func(t *testing.T) {
		rec := httptest.NewRecorder()

		writeError(rec, httptest.NewRequest(http.MethodGet, "/", nil), errors.New("pq: password authentication failed"))

		assert.NotContains(t, rec.Body.String(), "password")
		assert.NotContains(t, rec.Body.String(), "pq:")
	})

	t.Run("lists every invalid field", func(t *testing.T) {
		rec := httptest.NewRecorder()
		err := &domain.ValidationError{Fields: []domain.FieldError{
			{Field: "title", Message: "must not be blank"},
			{Field: "price_cents", Message: "must not be negative"},
		}}

		writeError(rec, httptest.NewRequest(http.MethodPost, "/", nil), err)

		resp := rec.Result()
		defer resp.Body.Close()

		body := readProblem(t, resp)
		require.Len(t, body.Errors, 2)
		assert.Equal(t, "title", body.Errors[0].Field)
		assert.Equal(t, "must not be blank", body.Errors[0].Message)
		assert.Equal(t, "price_cents", body.Errors[1].Field)
	})
}

func TestHandlersReturnReadableProblems(t *testing.T) {
	t.Run("get ad: not found explains itself", func(t *testing.T) {
		srv := newGetAdServer(func(context.Context, domain.AdID) (usecase.AdDetails, error) {
			return usecase.AdDetails{}, fmt.Errorf("unable to get ad 9: %w", adsdao.ErrNotFound)
		})
		defer srv.Close()

		resp, err := http.Get(srv.URL + "/ads/9")
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusNotFound, resp.StatusCode)
		assert.Equal(t, "ad_not_found", readProblem(t, resp).Code)
	})

	t.Run("get ad: rejects a non numeric id", func(t *testing.T) {
		srv := newGetAdServer(func(context.Context, domain.AdID) (usecase.AdDetails, error) {
			t.Fatal("usecase should not be called")

			return usecase.AdDetails{}, nil
		})
		defer srv.Close()

		for _, id := range []string{"abc", "1.5"} {
			resp, err := http.Get(srv.URL + "/ads/" + id)
			require.NoError(t, err)

			assert.Equal(t, http.StatusBadRequest, resp.StatusCode, id)
			body := readProblem(t, resp)
			assert.Equal(t, "invalid_ad_id", body.Code, id)
			assert.Contains(t, body.Detail, id)
			resp.Body.Close()
		}
	})

	t.Run("list: names the bad query parameter", func(t *testing.T) {
		srv := newListAdsServer(func(context.Context, usecase.ListAdsRequest) (usecase.AdsPage, error) {
			t.Fatal("usecase should not be called")

			return usecase.AdsPage{}, nil
		})
		defer srv.Close()

		for param, want := range map[string]string{
			"min_price_cents=abc": "min_price_cents",
			"max_price_cents=1.5": "max_price_cents",
		} {
			resp, err := http.Get(srv.URL + "/ads?" + param)
			require.NoError(t, err)

			assert.Equal(t, http.StatusBadRequest, resp.StatusCode, param)
			body := readProblem(t, resp)
			assert.Equal(t, "invalid_query", body.Code, param)
			assert.Contains(t, body.Detail, want)
			resp.Body.Close()
		}
	})

	t.Run("create: invalid values answer 422 with the fields", func(t *testing.T) {
		srv := newCreateAdServer(func(context.Context, usecase.CreateAdRequest) (usecase.CreateAdResult, error) {
			return usecase.CreateAdResult{}, domain.ValidateNewAd(-1, "x")
		})
		defer srv.Close()

		resp := postJSON(t, srv.URL+"/ads", createAdBody{Title: "bike", PriceCents: -1, PhotoURL: "x"},
			"00000000-0000-0000-0000-000000000001")
		defer resp.Body.Close()

		assert.Equal(t, http.StatusUnprocessableEntity, resp.StatusCode)
		body := readProblem(t, resp)
		assert.Equal(t, "invalid_input", body.Code)
		assert.Len(t, body.Errors, 2)
	})

	t.Run("create: unreadable body answers 400 with the reason", func(t *testing.T) {
		srv := newCreateAdServer(func(context.Context, usecase.CreateAdRequest) (usecase.CreateAdResult, error) {
			t.Fatal("usecase should not be called")

			return usecase.CreateAdResult{}, nil
		})
		defer srv.Close()

		resp := postJSON(t, srv.URL+"/ads", map[string]any{"title": "bike", "colour": "red"},
			"00000000-0000-0000-0000-000000000001")
		defer resp.Body.Close()

		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
		body := readProblem(t, resp)
		assert.Equal(t, "invalid_body", body.Code)
		assert.Contains(t, body.Detail, "colour")
	})
}

func TestNewRouterAddsRequestIDAndKeepsRoutes(t *testing.T) {
	router := NewRouter(Usecases{
		GetAd: func(context.Context, domain.AdID) (usecase.AdDetails, error) {
			return usecase.AdDetails{}, adsdao.ErrNotFound
		},
	}, func(context.Context) error { return nil }, discardLogger())

	req := httptest.NewRequest(http.MethodGet, "/ads/5", nil)
	req.Header.Set("X-Request-ID", "trace-123")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.Equal(t, "trace-123", rec.Header().Get("X-Request-ID"))

	var body struct {
		RequestID string `json:"request_id"`
	}
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&body))
	assert.Equal(t, "trace-123", body.RequestID, "the error body quotes the request id")

	health := httptest.NewRecorder()
	router.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "/health", nil))
	assert.Equal(t, http.StatusOK, health.Code)
}
