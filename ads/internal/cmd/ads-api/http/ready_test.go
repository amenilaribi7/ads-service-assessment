package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHandlerReady(t *testing.T) {
	t.Run("is 200 when the service can take traffic", func(t *testing.T) {
		rec := httptest.NewRecorder()

		handlerReady(func(context.Context) error { return nil })(rec, httptest.NewRequest(http.MethodGet, "/ready", nil))

		assert.Equal(t, http.StatusOK, rec.Code)
	})

	t.Run("is 503, without the cause, when it cannot", func(t *testing.T) {
		rec := httptest.NewRecorder()

		handlerReady(func(context.Context) error { return errors.New("pq: password authentication failed for user ads") })(
			rec, httptest.NewRequest(http.MethodGet, "/ready", nil))

		assert.Equal(t, http.StatusServiceUnavailable, rec.Code)

		resp := rec.Result()
		defer resp.Body.Close()

		assert.Equal(t, "not_ready", readProblem(t, resp).Code)
		assert.NotContains(t, rec.Body.String(), "password", "the state of the database is not for the caller")
	})

	t.Run("gives the check a deadline, so a slow database cannot hang the probe", func(t *testing.T) {
		var deadline time.Time

		rec := httptest.NewRecorder()

		handlerReady(func(ctx context.Context) error {
			var hasDeadline bool

			deadline, hasDeadline = ctx.Deadline()
			require.True(t, hasDeadline)

			return nil
		})(rec, httptest.NewRequest(http.MethodGet, "/ready", nil))

		assert.WithinDuration(t, time.Now().Add(readinessTimeout), deadline, time.Second)
	})

	t.Run("is served by the router, apart from /health", func(t *testing.T) {
		ready := true
		router := NewRouter(Usecases{}, func(context.Context) error {
			if !ready {
				return errors.New("shutting down")
			}

			return nil
		}, discardLogger())

		get := func(path string) int {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))

			return rec.Code
		}

		assert.Equal(t, http.StatusOK, get("/ready"))
		assert.Equal(t, http.StatusOK, get("/health"))

		ready = false

		assert.Equal(t, http.StatusServiceUnavailable, get("/ready"), "not ready: out of rotation")
		assert.Equal(t, http.StatusOK, get("/health"), "but alive: no reason to restart it")
	})
}
