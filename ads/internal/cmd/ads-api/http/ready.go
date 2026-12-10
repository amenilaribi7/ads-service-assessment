package http

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/common/middleware"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/common/problem"
)

const readinessTimeout = time.Second

type ReadinessCheck func(ctx context.Context) error

// handlerReady serves GET /ready. Unlike /health (alive: restart if not), it says whether to
// route traffic here: restarting an instance because its database is down would make it worse.
func handlerReady(check ReadinessCheck) http.HandlerFunc {
	return func(rw http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), readinessTimeout)
		defer cancel()

		if err := check(ctx); err != nil {
			slog.WarnContext(r.Context(), "not ready",
				slog.String("request_id", middleware.ReadRequestID(r.Context())),
				slog.Any("error", err),
			)
			problem.Write(rw, http.StatusServiceUnavailable, "not_ready", "the service cannot take traffic right now")

			return
		}

		rw.WriteHeader(http.StatusOK)
	}
}
