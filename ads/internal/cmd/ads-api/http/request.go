package http

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

const (
	headerIdempotencyKey     = "Idempotency-Key"
	headerIdempotentReplayed = "Idempotent-Replayed"
	maxIdempotencyKeyLength  = 128
)

// parseIdempotencyKey returns "" (not idempotent) when absent; a key is 1 to 128 visible ASCII
// characters.
func parseIdempotencyKey(r *http.Request) (string, error) {
	key := strings.TrimSpace(r.Header.Get(headerIdempotencyKey))
	if key == "" {
		return "", nil
	}

	if len(key) > maxIdempotencyKeyLength || strings.ContainsFunc(key, isNotVisibleASCII) {
		return "", fmt.Errorf("header %s must be 1 to %d visible ASCII characters", headerIdempotencyKey, maxIdempotencyKeyLength)
	}

	return key, nil
}

func isNotVisibleASCII(c rune) bool { return c < '!' || c > '~' }

func parseAdID(r *http.Request) (domain.AdID, error) {
	raw := r.PathValue("adID")

	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("ad id %q must be an integer", raw)
	}

	return domain.AdID(id), nil
}

func parseOptionalInt(query url.Values, name string) (int64, error) {
	raw := query.Get(name)
	if raw == "" {
		return 0, nil
	}

	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("query parameter %s must be an integer, got %q", name, raw)
	}

	return value, nil
}

// readCacheControl lets a browser or CDN keep a read for a few seconds to absorb repeats; a
// deleted or new ad can take that long to disappear or appear.
const readCacheControl = "public, max-age=15"

// maxRequestBodyBytes is well above an import of 1000 ads; it stops unbounded bodies.
const maxRequestBodyBytes = 1 << 20 // 1 MiB

func decodeBody(rw http.ResponseWriter, r *http.Request, target any) error {
	r.Body = http.MaxBytesReader(rw, r.Body, maxRequestBodyBytes)

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("unable to decode request body: %w", err)
	}

	// Nothing may follow: a second value is almost always a client bug.
	var trailing json.RawMessage // accepts any JSON value, so the strictness above does not apply to it

	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			err = errors.New("the body must contain a single JSON object")
		}

		return fmt.Errorf("unable to decode request body: %w", err)
	}

	return nil
}
