package http

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/usecase"
)

// postRaw sends the exact bytes it is given as the body of an authenticated POST.
func postRaw(t *testing.T, url, body string) *http.Response {
	t.Helper()

	req, err := http.NewRequest(http.MethodPost, url, bytes.NewBufferString(body))
	require.NoError(t, err)
	req.Header.Set("Authorization", "00000000-0000-0000-0000-000000000001")

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)

	return resp
}

func TestBodyIsBoundedAndSingle(t *testing.T) {
	never := func(context.Context, usecase.CreateAdRequest) (usecase.CreateAdResult, error) {
		t.Fatal("usecase should not be called")

		return usecase.CreateAdResult{}, nil
	}
	validAd := `{"title":"bike","price_cents":100,"photo_url":"https://example.com/b.jpg"}`

	t.Run("a body over the limit is refused with 413 and the limit is named", func(t *testing.T) {
		srv := newCreateAdServer(never)
		defer srv.Close()

		resp := postRaw(t, srv.URL+"/ads", `{"title":"`+strings.Repeat("a", maxRequestBodyBytes)+`","price_cents":1,"photo_url":"https://e.com/a"}`)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusRequestEntityTooLarge, resp.StatusCode)

		body := readProblem(t, resp)
		assert.Equal(t, "payload_too_large", body.Code)
		assert.Contains(t, body.Detail, "1048576")
	})

	t.Run("a body just under the limit is accepted", func(t *testing.T) {
		var received usecase.CreateAdRequest
		srv := newCreateAdServer(func(_ context.Context, req usecase.CreateAdRequest) (usecase.CreateAdResult, error) {
			received = req

			return usecase.CreateAdResult{AdID: 1}, nil
		})
		defer srv.Close()

		title := strings.Repeat("a", maxRequestBodyBytes-200)
		resp := postRaw(t, srv.URL+"/ads", `{"title":"`+title+`","price_cents":1,"photo_url":"https://e.com/a"}`)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		assert.Len(t, received.Title, maxRequestBodyBytes-200)
	})

	t.Run("a second JSON value after the object is refused, not silently ignored", func(t *testing.T) {
		srv := newCreateAdServer(never)
		defer srv.Close()

		resp := postRaw(t, srv.URL+"/ads", validAd+validAd)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)

		body := readProblem(t, resp)
		assert.Equal(t, "invalid_body", body.Code)
		assert.Contains(t, body.Detail, "single JSON object")
	})

	t.Run("garbage after the object is refused", func(t *testing.T) {
		srv := newCreateAdServer(never)
		defer srv.Close()

		resp := postRaw(t, srv.URL+"/ads", validAd+" trailing")
		defer resp.Body.Close()

		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	})

	t.Run("whitespace after the object is fine", func(t *testing.T) {
		srv := newCreateAdServer(func(context.Context, usecase.CreateAdRequest) (usecase.CreateAdResult, error) {
			return usecase.CreateAdResult{AdID: 1}, nil
		})
		defer srv.Close()

		resp := postRaw(t, srv.URL+"/ads", validAd+"\n\n  ")
		defer resp.Body.Close()

		assert.Equal(t, http.StatusCreated, resp.StatusCode)
	})

	t.Run("the import is bounded too", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			handlerImportAds(func(context.Context, usecase.ImportAdsRequest) (usecase.ImportAdsResult, error) {
				t.Fatal("usecase should not be called")

				return usecase.ImportAdsResult{}, nil
			})(rw, r)
		}))
		defer srv.Close()

		resp := postRaw(t, srv.URL, `{"ads":[{"title":"`+strings.Repeat("a", maxRequestBodyBytes)+`"}]}`)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusRequestEntityTooLarge, resp.StatusCode)
	})
}
