package middleware_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/common/middleware"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/common/model"
)

type problemBody struct {
	Code   string `json:"code"`
	Status int    `json:"status"`
}

func TestRequireAuth(t *testing.T) {
	var gotUser model.UserID

	handler := middleware.RequireAuth(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		gotUser = middleware.ReadUserID(r)
		rw.WriteHeader(http.StatusNoContent)
	}))

	call := func(authorization string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		if authorization != "" {
			req.Header.Set("Authorization", authorization)
		}

		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		return rec
	}

	t.Run("passes the parsed user to the handler", func(t *testing.T) {
		rec := call("00000000-0000-0000-0000-00000000000A")

		assert.Equal(t, http.StatusNoContent, rec.Code)
		assert.Equal(t, model.UserID("00000000-0000-0000-0000-00000000000a"), gotUser)
	})

	t.Run("rejects a missing header with a readable problem", func(t *testing.T) {
		rec := call("")

		assert.Equal(t, http.StatusUnauthorized, rec.Code)
		assert.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"))

		var body problemBody
		require.NoError(t, json.NewDecoder(rec.Body).Decode(&body))
		assert.Equal(t, "missing_credentials", body.Code)
		assert.Equal(t, http.StatusUnauthorized, body.Status)
	})

	t.Run("rejects a header that is not a UUID", func(t *testing.T) {
		rec := call("user-1")

		assert.Equal(t, http.StatusUnauthorized, rec.Code)

		var body problemBody
		require.NoError(t, json.NewDecoder(rec.Body).Decode(&body))
		assert.Equal(t, "invalid_credentials", body.Code)
	})
}
