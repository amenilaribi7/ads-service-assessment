package http

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/common/middleware"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/common/problem"
)

// readinessTimeout bounds a readiness check. A probe that has to wait for a slow database is a probe that tells nothing in time.
const readinessTimeout = time.Second

// ReadinessCheck reports whether the service can take traffic right now: nil when it can, an error saying why when it cannot.
type ReadinessCheck func(ctx context.Context) error

// handlerReady serves GET /ready, which a load balancer or an orchestrator polls to decide whether to send requests to this instance. It differs from /health on purpose: /health says the process is alive, and restarting it is the cure when it is not; /ready says the process can serve, and being taken out of rotation is the cure when it cannot, for instance while the database is unreachable or during a shutdown. Restarting an instance because its database is down would only make things worse.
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
