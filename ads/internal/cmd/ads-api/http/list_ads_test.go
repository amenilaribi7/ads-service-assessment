package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/usecase"
)

func newListAdsServer(fn usecase.ListAdsFunc) *httptest.Server {
	mux := http.NewServeMux()
	mux.Handle("GET /ads", handlerListAds(fn))

	return httptest.NewServer(mux)
}

// emptyPage is a ListAdsFunc answering with no ad.
func emptyPage(context.Context, usecase.ListAdsRequest) (usecase.AdsPage, error) {
	return usecase.AdsPage{}, nil
}

func TestHandlerListAds(t *testing.T) {
	createdAt := time.Date(2024, 3, 1, 12, 0, 0, 0, time.UTC)

	t.Run("returns 200 with the ads, each with its owner", func(t *testing.T) {
		page := usecase.AdsPage{Ads: []usecase.AdDetails{
			{Ad: domain.Ad{ID: 2, Title: "scooter", Price: 12000, PhotoURL: "https://example.com/scooter.jpg", UserID: "u2", CreatedAt: createdAt}, Nickname: "bob"},
			{Ad: domain.Ad{ID: 1, Title: "bike", Price: 5000, PhotoURL: "https://example.com/bike.jpg", UserID: "u1", CreatedAt: createdAt}},
		}}
		srv := newListAdsServer(func(context.Context, usecase.ListAdsRequest) (usecase.AdsPage, error) { return page, nil })
		defer srv.Close()

		resp, err := http.Get(srv.URL + "/ads")
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "application/json", resp.Header.Get("Content-Type"))

		var got listAdsResponse
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&got))
		require.Len(t, got.Ads, 2)
		assert.Equal(t, adResponse{ID: 2, Title: "scooter", PriceCents: 12000, PhotoURL: "https://example.com/scooter.jpg", UserID: "u2", Owner: ownerResponse{ID: "u2", Nickname: "bob"}, CreatedAt: createdAt}, got.Ads[0])
		assert.Equal(t, got.Ads[0].UserID, got.Ads[0].Owner.ID, "owner.id repeats user_id, which is deprecated but still returned")
		assert.Equal(t, int64(1), got.Ads[1].ID)
		assert.Equal(t, ownerResponse{ID: "u1"}, got.Ads[1].Owner, "an ad whose owner is unknown has the owner id and no nickname")
		assert.Empty(t, got.NextCursor, "the last page has no next cursor")
	})

	t.Run("an ad looks the same in the list and on its own endpoint", func(t *testing.T) {
		details := usecase.AdDetails{
			Ad:       domain.Ad{ID: 7, Title: "bike", Price: 5000, PhotoURL: "https://example.com/bike.jpg", UserID: "u1", CreatedAt: createdAt},
			Nickname: "alice",
		}

		inList := newListAdsResponse(usecase.AdsPage{Ads: []usecase.AdDetails{details}}).Ads[0]

		assert.Equal(t, newAdResponse(details), inList)
	})

	t.Run("returns the cursor of the next page", func(t *testing.T) {
		next := domain.AdCursor{CreatedAt: createdAt, ID: 41}
		srv := newListAdsServer(func(context.Context, usecase.ListAdsRequest) (usecase.AdsPage, error) {
			return usecase.AdsPage{Next: &next}, nil
		})
		defer srv.Close()

		resp, err := http.Get(srv.URL + "/ads")
		require.NoError(t, err)
		defer resp.Body.Close()

		var got listAdsResponse
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&got))
		require.NotEmpty(t, got.NextCursor)

		decoded, err := decodeCursor(got.NextCursor)
		require.NoError(t, err)
		assert.Equal(t, next, decoded)
	})

	t.Run("returns 200 with an empty ads array when no results", func(t *testing.T) {
		srv := newListAdsServer(emptyPage)
		defer srv.Close()

		resp, err := http.Get(srv.URL + "/ads")
		require.NoError(t, err)
		defer resp.Body.Close()

		var raw map[string]json.RawMessage
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&raw))
		assert.JSONEq(t, `[]`, string(raw["ads"]), "an empty array, never null")
		assert.NotContains(t, raw, "next_cursor")
	})

	t.Run("forwards the filters, the page size and the cursor to the usecase", func(t *testing.T) {
		after := domain.AdCursor{CreatedAt: createdAt, ID: 9}

		var received usecase.ListAdsRequest
		srv := newListAdsServer(func(_ context.Context, req usecase.ListAdsRequest) (usecase.AdsPage, error) {
			received = req

			return usecase.AdsPage{}, nil
		})
		defer srv.Close()

		resp, err := http.Get(srv.URL + "/ads?title=bike&user_id=00000000-0000-0000-0000-000000000003&min_price_cents=1000&max_price_cents=50000&limit=5&cursor=" + encodeCursor(after))
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "bike", received.Title)
		assert.Equal(t, domain.UserID("00000000-0000-0000-0000-000000000003"), received.OwnerID)
		assert.Equal(t, int64(1000), received.MinPriceCents)
		assert.Equal(t, int64(50000), received.MaxPriceCents)
		assert.Equal(t, 5, received.PageSize)
		require.NotNil(t, received.After)
		assert.Equal(t, after, *received.After)
	})

	t.Run("asks for the first page and the default size when none is given", func(t *testing.T) {
		var received usecase.ListAdsRequest
		srv := newListAdsServer(func(_ context.Context, req usecase.ListAdsRequest) (usecase.AdsPage, error) {
			received = req

			return usecase.AdsPage{}, nil
		})
		defer srv.Close()

		resp, err := http.Get(srv.URL + "/ads")
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Nil(t, received.After)
		assert.Zero(t, received.PageSize, "zero lets the use case apply its default")
	})

	badQueries := map[string]struct{ query, mentions string }{
		"min_price_cents is not a number": {"min_price_cents=not-a-number", "min_price_cents"},
		"max_price_cents is not a number": {"max_price_cents=abc", "max_price_cents"},
		"limit is not a number":           {"limit=many", "limit"},
		"limit is zero":                   {"limit=0", "limit"},
		"limit is negative":               {"limit=-5", "limit"},
		"limit is above the maximum":      {"limit=101", "limit"},
		"cursor is garbage":               {"cursor=not-a-cursor", "cursor"},
		"user_id is not a UUID":           {"user_id=user-1", "user_id"},
	}

	for name, tc := range badQueries {
		t.Run("returns 400 when "+name, func(t *testing.T) {
			srv := newListAdsServer(func(context.Context, usecase.ListAdsRequest) (usecase.AdsPage, error) {
				t.Fatal("usecase should not be called")

				return usecase.AdsPage{}, nil
			})
			defer srv.Close()

			resp, err := http.Get(srv.URL + "/ads?" + tc.query)
			require.NoError(t, err)
			defer resp.Body.Close()

			assert.Equal(t, http.StatusBadRequest, resp.StatusCode)

			body := readProblem(t, resp)
			assert.Equal(t, "invalid_query", body.Code)
			assert.Contains(t, body.Detail, tc.mentions)
		})
	}

	t.Run("accepts the largest page", func(t *testing.T) {
		srv := newListAdsServer(emptyPage)
		defer srv.Close()

		resp, err := http.Get(srv.URL + "/ads?limit=100")
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("returns 500 when the usecase errors", func(t *testing.T) {
		srv := newListAdsServer(func(context.Context, usecase.ListAdsRequest) (usecase.AdsPage, error) {
			return usecase.AdsPage{}, errors.New("db down")
		})
		defer srv.Close()

		resp, err := http.Get(srv.URL + "/ads")
		require.NoError(t, err)
		defer resp.Body.Close()

		assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
	})
}
