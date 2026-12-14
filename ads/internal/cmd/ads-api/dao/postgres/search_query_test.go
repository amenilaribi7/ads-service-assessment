package postgres

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

func TestBuildSearchQuery(t *testing.T) {
	const selectAds = "SELECT " + adColumns + " FROM ads"

	createdAt := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	cursor := domain.AdCursor{CreatedAt: createdAt, ID: 42}

	cases := map[string]struct {
		request   adsdao.SearchAdsRequest
		wantQuery string
		wantArgs  []any
	}{
		"no filter: only the order and the limit": {
			request:   adsdao.SearchAdsRequest{Limit: 21},
			wantQuery: selectAds + " ORDER BY created_at DESC, id DESC LIMIT $1",
			wantArgs:  []any{21},
		},
		"owner": {
			request:   adsdao.SearchAdsRequest{OwnerID: "00000000-0000-0000-0000-000000000001", Limit: 5},
			wantQuery: selectAds + " WHERE user_id = $1::uuid ORDER BY created_at DESC, id DESC LIMIT $2",
			wantArgs:  []any{"00000000-0000-0000-0000-000000000001", 5},
		},
		"price range": {
			request:   adsdao.SearchAdsRequest{MinPriceCents: 100, MaxPriceCents: 900, Limit: 5},
			wantQuery: selectAds + " WHERE price_cents >= $1 AND price_cents <= $2 ORDER BY created_at DESC, id DESC LIMIT $3",
			wantArgs:  []any{int64(100), int64(900), 5},
		},
		"title": {
			request:   adsdao.SearchAdsRequest{Title: "bike", Limit: 5},
			wantQuery: selectAds + ` WHERE title ILIKE '%' || $1 || '%' ESCAPE '\' ORDER BY created_at DESC, id DESC LIMIT $2`,
			wantArgs:  []any{"bike", 5},
		},
		"cursor": {
			request:   adsdao.SearchAdsRequest{After: &cursor, Limit: 5},
			wantQuery: selectAds + " WHERE (created_at, id) < ($1, $2) ORDER BY created_at DESC, id DESC LIMIT $3",
			wantArgs:  []any{createdAt, int64(42), 5},
		},
		"every filter, with placeholders numbered in order": {
			request: adsdao.SearchAdsRequest{
				OwnerID: "00000000-0000-0000-0000-000000000001", MinPriceCents: 100, MaxPriceCents: 900, Title: "bike", After: &cursor, Limit: 21,
			},
			wantQuery: selectAds + ` WHERE user_id = $1::uuid AND price_cents >= $2 AND price_cents <= $3` +
				` AND title ILIKE '%' || $4 || '%' ESCAPE '\' AND (created_at, id) < ($5, $6)` +
				` ORDER BY created_at DESC, id DESC LIMIT $7`,
			wantArgs: []any{"00000000-0000-0000-0000-000000000001", int64(100), int64(900), "bike", createdAt, int64(42), 21},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			query, args := buildSearchQuery(tc.request)

			assert.Equal(t, tc.wantQuery, query)
			assert.Equal(t, tc.wantArgs, args)
		})
	}

	t.Run("a search term cannot act as a pattern or inject SQL", func(t *testing.T) {
		query, args := buildSearchQuery(adsdao.SearchAdsRequest{Title: `100%_off\'; DROP TABLE ads; --`, Limit: 1})

		assert.NotContains(t, query, "DROP", "values travel as arguments, never inside the SQL text")
		assert.Equal(t, []any{`100\%\_off\\'; DROP TABLE ads; --`, 1}, args, "wildcards and the escape character are neutralised")
	})
}
