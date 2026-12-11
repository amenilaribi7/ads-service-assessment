package http

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/common/middleware"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/common/problem"
)

// writeBadRequest answers 400 for a request that could not even be understood (unreadable body, malformed parameter).
func writeBadRequest(rw http.ResponseWriter, code, detail string) {
	problem.Write(rw, http.StatusBadRequest, code, detail)
}

// writeBodyError answers a request whose body could not be read: 413 when it is too large, 400 for anything else.
func writeBodyError(rw http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		problem.Write(rw, http.StatusRequestEntityTooLarge, "payload_too_large",
			fmt.Sprintf("the request body must not exceed %d bytes", tooLarge.Limit))

		return
	}

	writeBadRequest(rw, "invalid_body", err.Error())
}

// writeError is the single place where errors coming from the use cases become HTTP responses. Expected failures get a precise status and message; anything else is logged with its full cause and answered with a generic 500, so internals never leak to the caller.
func writeError(rw http.ResponseWriter, r *http.Request, err error) {
	var (
		validationErr *domain.ValidationError
		quotaErr      *domain.QuotaExceededError
	)

	switch {
	case errors.As(err, &validationErr):
		writeValidationError(rw, validationErr)
	case errors.As(err, &quotaErr):
		writeQuotaExceeded(rw, quotaErr.Status)
	case errors.Is(err, domain.ErrForbidden):
		problem.Write(rw, http.StatusForbidden, "forbidden", "only the owner of an ad can do this")
	case errors.Is(err, adsdao.ErrNotFound):
		problem.Write(rw, http.StatusNotFound, "ad_not_found", "no ad matches the given id")
	case errors.Is(err, domain.ErrIdempotencyKeyReused):
		problem.Write(rw, http.StatusUnprocessableEntity, "idempotency_key_reused",
			"this Idempotency-Key was already used for a different request; use a new key for new ads")
	case errors.Is(err, domain.ErrUserNotFound):
		problem.Write(rw, http.StatusUnauthorized, "unknown_user", "the authenticated user does not exist")
	case errors.Is(err, domain.ErrUserServiceUnavailable):
		logFailure(r, slog.LevelWarn, err)
		problem.Write(rw, http.StatusServiceUnavailable, "users_service_unavailable",
			"the authenticated user could not be verified right now; retry shortly")
	default:
		logFailure(r, slog.LevelError, err)
		problem.Write(rw, http.StatusInternalServerError, "internal_error",
			"an unexpected error occurred; quote the request id when reporting it")
	}
}

func writeValidationError(rw http.ResponseWriter, validationErr *domain.ValidationError) {
	fields := make([]problem.Field, 0, len(validationErr.Fields))
	for _, f := range validationErr.Fields {
		fields = append(fields, problem.Field{Field: f.Field, Message: f.Message})
	}

	problem.Write(rw, http.StatusUnprocessableEntity, "invalid_input",
		"some fields are invalid", fields...)
}

// logFailure records the cause of a failure the caller is not told about.
func logFailure(r *http.Request, level slog.Level, err error) {
	slog.Log(r.Context(), level, "request failed",
		slog.String("request_id", middleware.ReadRequestID(r.Context())),
		slog.String("method", r.Method),
		slog.String("path", r.URL.Path),
		slog.Any("error", err),
	)
}
