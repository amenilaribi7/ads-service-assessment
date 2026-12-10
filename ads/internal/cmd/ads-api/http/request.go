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

// parseIdempotencyKey reads the Idempotency-Key header. It returns an empty key when the header is absent, which means "not idempotent". A key is 1 to 128 visible ASCII characters, enough for a UUID, and short enough to be safe to store and log.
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

// parseOptionalInt reads an integer query parameter. It returns 0 when the parameter is absent.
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

// readCacheControl lets a browser or a CDN keep the answer to a read for a few seconds. Reads are by far the most frequent requests, and the same ad or the same first page is asked for again and again: the shortest cache absorbs the repeats without the service seeing them. The price is that a deleted or new ad can take up to this long to disappear or appear for a client behind such a cache.
const readCacheControl = "public, max-age=15"

// maxRequestBodyBytes bounds the body of a request. An import of 1000 ads is well below it; what it stops is a client streaming an unbounded body into the JSON decoder, which would be held in memory.
const maxRequestBodyBytes = 1 << 20 // 1 MiB

// decodeBody reads the body of a request as exactly one JSON object with no unknown field, and no more than maxRequestBodyBytes. A body that goes over the limit fails with an error that errors.As recognises as *http.MaxBytesError, which writeBodyError answers with 413.
func decodeBody(rw http.ResponseWriter, r *http.Request, target any) error {
	r.Body = http.MaxBytesReader(rw, r.Body, maxRequestBodyBytes)

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("unable to decode request body: %w", err)
	}

	// Nothing may follow the object: a second value is almost always a client bug, and accepting it would silently ignore half of what was sent.
	var trailing json.RawMessage // accepts any JSON value, so the strictness above does not apply to it

	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			err = errors.New("the body must contain a single JSON object")
		}

		return fmt.Errorf("unable to decode request body: %w", err)
	}

	return nil
}
