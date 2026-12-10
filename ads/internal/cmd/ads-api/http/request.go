package http

import (
	"encoding/json"
	"fmt"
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

// decodeBody reads the body of a request as one JSON object with no unknown field.
func decodeBody(_ http.ResponseWriter, r *http.Request, target any) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("unable to decode request body: %w", err)
	}

	return nil
}
