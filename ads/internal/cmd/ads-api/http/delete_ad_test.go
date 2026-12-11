package http

import (
	"context"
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
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/common/middleware"
)

func newDeleteAdServer(fn usecase.DeleteAdFunc) *httptest.Server {
	mux := http.NewServeMux()
	mux.Handle("DELETE /ads/{adID}", middleware.RequireAuth(handlerDeleteAd(fn)))

	return httptest.NewServer(mux)
}

func deleteAd(t *testing.T, url, authHeader string) *http.Response {
	t.Helper()

	req, err := http.NewRequest(http.MethodDelete, url, nil)
	require.NoError(t, err)

	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)

	return resp
}

func TestHandlerDeleteAd(t *testing.T) {
	const caller = "00000000-0000-0000-0000-000000000001"

	t.Run("returns 204 and passes the id and the authenticated user", func(t *testing.T) {
		var received usecase.DeleteAdRequest
		srv := newDeleteAdServer(func(_ context.Context, req usecase.DeleteAdRequest) error {
			received = req

			return nil
		})
		defer srv.Close()

		resp := deleteAd(t, srv.URL+"/ads/42", caller)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusNoContent, resp.StatusCode)
		assert.Equal(t, usecase.DeleteAdRequest{ID: 42, CallerID: caller}, received)
	})

	t.Run("returns 401 without credentials", func(t *testing.T) {
		srv := newDeleteAdServer(func(context.Context, usecase.DeleteAdRequest) error {
			t.Fatal("usecase should not be called")

			return nil
		})
		defer srv.Close()

		resp := deleteAd(t, srv.URL+"/ads/42", "")
		defer resp.Body.Close()

		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	})

	t.Run("returns 400 when the id is not a number", func(t *testing.T) {
		srv := newDeleteAdServer(func(context.Context, usecase.DeleteAdRequest) error {
			t.Fatal("usecase should not be called")

			return nil
		})
		defer srv.Close()

		resp := deleteAd(t, srv.URL+"/ads/abc", caller)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
		assert.Equal(t, "invalid_ad_id", readProblem(t, resp).Code)
	})

	cases := map[string]struct {
		err        error
		wantStatus int
		wantCode   string
	}{
		"returns 404 for an unknown ad":                   {fmt.Errorf("wrapped: %w", adsdao.ErrNotFound), http.StatusNotFound, "ad_not_found"},
		"returns 403 when the ad belongs to someone else": {fmt.Errorf("wrapped: %w", domain.ErrForbidden), http.StatusForbidden, "forbidden"},
		"returns 500 on an unexpected error":              {errors.New("db down"), http.StatusInternalServerError, "internal_error"},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			srv := newDeleteAdServer(func(context.Context, usecase.DeleteAdRequest) error { return tc.err })
			defer srv.Close()

			resp := deleteAd(t, srv.URL+"/ads/42", caller)
			defer resp.Body.Close()

			assert.Equal(t, tc.wantStatus, resp.StatusCode)
			assert.Equal(t, tc.wantCode, readProblem(t, resp).Code)
		})
	}
}
