package middleware

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/common/problem"
)

const maxRequestIDLength = 64

// RequestID gives every request an identifier: the one sent by the caller in X-Request-ID when it is well-formed, a random one otherwise. It is echoed in the response, stored in the request context and repeated in every log line and error body of the request.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(problem.HeaderRequestID)
		if !validRequestID(id) {
			id = newRequestID()
		}

		rw.Header().Set(problem.HeaderRequestID, id)
		next.ServeHTTP(rw, r.WithContext(context.WithValue(r.Context(), contextKeyRequestID, id)))
	})
}

// ReadRequestID returns the identifier set by RequestID, or an empty string.
func ReadRequestID(ctx context.Context) string {
	id, _ := ctx.Value(contextKeyRequestID).(string)

	return id
}

// AccessLog logs one line per request: method, route, status, size and duration. Server errors are logged at error level.
func AccessLog(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			start := time.Now()
			recorder := &statusRecorder{ResponseWriter: rw, status: http.StatusOK}

			next.ServeHTTP(recorder, r)

			level := slog.LevelInfo
			if recorder.status >= http.StatusInternalServerError {
				level = slog.LevelError
			}

			route := r.Pattern // set by the ServeMux, which mutates the request it dispatches
			if route == "" {
				route = "unmatched"
			}

			logger.LogAttrs(r.Context(), level, "request",
				slog.String("request_id", ReadRequestID(r.Context())),
				slog.String("method", r.Method),
				slog.String("route", route),
				slog.String("path", r.URL.Path),
				slog.Int("status", recorder.status),
				slog.Int64("bytes", recorder.bytes),
				slog.Float64("duration_ms", float64(time.Since(start).Microseconds())/1000),
			)
		})
	}
}

// Recover turns a panic in a handler into a logged error and a 500 response instead of a dropped connection.
func Recover(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			defer func() {
				recovered := recover()
				if recovered == nil {
					return
				}

				if err, ok := recovered.(error); ok && errors.Is(err, http.ErrAbortHandler) {
					panic(recovered) // the documented way for a handler to abort the response
				}

				logger.ErrorContext(r.Context(), "panic recovered",
					slog.String("request_id", ReadRequestID(r.Context())),
					slog.String("panic", fmt.Sprint(recovered)),
					slog.String("stack", string(debug.Stack())),
				)
				problem.Write(rw, http.StatusInternalServerError, "internal_error",
					"an unexpected error occurred; quote the request id when reporting it")
			}()

			next.ServeHTTP(rw, r)
		})
	}
}

// statusRecorder remembers the status code and the size of a response.
type statusRecorder struct {
	http.ResponseWriter
	status      int
	bytes       int64
	wroteHeader bool
}

func (s *statusRecorder) WriteHeader(status int) {
	if !s.wroteHeader {
		s.status = status
		s.wroteHeader = true
	}

	s.ResponseWriter.WriteHeader(status)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	s.wroteHeader = true

	n, err := s.ResponseWriter.Write(b)
	s.bytes += int64(n)

	return n, err
}

// Unwrap lets http.ResponseController reach the underlying writer (flush, deadlines).
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func validRequestID(id string) bool {
	if id == "" || len(id) > maxRequestIDLength {
		return false
	}

	for i := range len(id) {
		if !isRequestIDCharacter(id[i]) {
			return false
		}
	}

	return true
}

func isRequestIDCharacter(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	default:
		return c == '-' || c == '_' || c == '.'
	}
}

func newRequestID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "unknown"
	}

	return hex.EncodeToString(b[:])
}
