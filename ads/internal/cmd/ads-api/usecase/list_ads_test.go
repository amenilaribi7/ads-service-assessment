package usecase_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao/mock"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/usecase"
)

// nicknameBook is a usecase.UserDirectory answering from a map and counting the questions per user. It is safe for the concurrent lookups of a page.
type nicknameBook struct {
	mu        sync.Mutex
	nicknames map[domain.UserID]string
	failure   error
	asked     map[domain.UserID]int
}

func (b *nicknameBook) FindNickname(_ context.Context, id domain.UserID) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.asked == nil {
		b.asked = map[domain.UserID]int{}
	}

	b.asked[id]++

	if b.failure != nil {
		return "", b.failure
	}

	nickname, known := b.nicknames[id]
	if !known {
		return "", domain.ErrUserNotFound
	}

	return nickname, nil
}

func TestListAds(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	// adsAt returns n ads, the newest first, owned in turn by the given users.
	adsAt := func(n int, owners ...domain.UserID) []domain.Ad {
		ads := make([]domain.Ad, 0, n)
		for i := range n {
			ads = append(ads, domain.Ad{
				ID:        domain.AdID(100 - i),
				Title:     "ad",
				UserID:    owners[i%len(owners)],
				CreatedAt: now.Add(-time.Duration(i) * time.Hour),
			})
		}

		return ads
	}

	t.Run("returns the ads with the nickname of their owner", func(t *testing.T) {
		ads := mock.New(t)
		found := adsAt(2, "u1", "u2")
		ads.On("SearchAds", ctx, adsdao.SearchAdsRequest{Limit: usecase.DefaultPageSize + 1}).Return(found, nil)
		users := &nicknameBook{nicknames: map[domain.UserID]string{"u1": "alice", "u2": "bob"}}

		page, err := usecase.NewListAdsFunc(ads, users)(ctx, usecase.ListAdsRequest{})

		require.NoError(t, err)
		assert.Equal(t, []usecase.AdDetails{
			{Ad: found[0], Nickname: "alice"},
			{Ad: found[1], Nickname: "bob"},
		}, page.Ads)
		assert.Nil(t, page.Next)
	})

	t.Run("looks each owner up once however many ads they own", func(t *testing.T) {
		ads := mock.New(t)
		ads.On("SearchAds", ctx, adsdao.SearchAdsRequest{Limit: usecase.DefaultPageSize + 1}).Return(adsAt(12, "u1", "u2", "u3"), nil)
		users := &nicknameBook{nicknames: map[domain.UserID]string{"u1": "alice", "u2": "bob", "u3": "carol"}}

		page, err := usecase.NewListAdsFunc(ads, users)(ctx, usecase.ListAdsRequest{})

		require.NoError(t, err)
		assert.Len(t, page.Ads, 12)
		assert.Equal(t, map[domain.UserID]int{"u1": 1, "u2": 1, "u3": 1}, users.asked)
	})

	t.Run("shows an ad without nickname when its owner is unknown", func(t *testing.T) {
		ads := mock.New(t)
		ads.On("SearchAds", ctx, adsdao.SearchAdsRequest{Limit: usecase.DefaultPageSize + 1}).Return(adsAt(2, "u1", "ghost"), nil)
		users := &nicknameBook{nicknames: map[domain.UserID]string{"u1": "alice"}}

		page, err := usecase.NewListAdsFunc(ads, users)(ctx, usecase.ListAdsRequest{})

		require.NoError(t, err)
		assert.Equal(t, "alice", page.Ads[0].Nickname)
		assert.Empty(t, page.Ads[1].Nickname)
	})

	t.Run("still lists the ads when the users service fails", func(t *testing.T) {
		ads := mock.New(t)
		ads.On("SearchAds", ctx, adsdao.SearchAdsRequest{Limit: usecase.DefaultPageSize + 1}).Return(adsAt(3, "u1"), nil)
		users := &nicknameBook{failure: errors.New("identity service answered 503")}

		page, err := usecase.NewListAdsFunc(ads, users)(ctx, usecase.ListAdsRequest{})

		require.NoError(t, err, "a failing users service must not fail the list")
		require.Len(t, page.Ads, 3)
		assert.Empty(t, page.Ads[0].Nickname)
	})

	t.Run("gives a next position when there are more ads than the page holds", func(t *testing.T) {
		ads := mock.New(t)
		found := adsAt(4, "u1") // one more than the page size of 3
		ads.On("SearchAds", ctx, adsdao.SearchAdsRequest{Limit: 4}).Return(found, nil)

		page, err := usecase.NewListAdsFunc(ads, &nicknameBook{})(ctx, usecase.ListAdsRequest{PageSize: 3})

		require.NoError(t, err)
		require.Len(t, page.Ads, 3, "the extra ad only served to detect the next page")
		require.NotNil(t, page.Next)
		assert.Equal(t, domain.AdCursor{CreatedAt: found[2].CreatedAt, ID: found[2].ID}, *page.Next, "the next page starts after the last ad shown")
	})

	t.Run("has no next position on the last page", func(t *testing.T) {
		ads := mock.New(t)
		ads.On("SearchAds", ctx, adsdao.SearchAdsRequest{Limit: 4}).Return(adsAt(3, "u1"), nil) // exactly a full page, nothing after

		page, err := usecase.NewListAdsFunc(ads, &nicknameBook{})(ctx, usecase.ListAdsRequest{PageSize: 3})

		require.NoError(t, err)
		assert.Len(t, page.Ads, 3)
		assert.Nil(t, page.Next)
	})

	t.Run("returns an empty page, not a missing one, when nothing matches", func(t *testing.T) {
		ads := mock.New(t)
		ads.On("SearchAds", ctx, adsdao.SearchAdsRequest{Title: "ufo", Limit: usecase.DefaultPageSize + 1}).Return(nil, nil)

		page, err := usecase.NewListAdsFunc(ads, &nicknameBook{})(ctx, usecase.ListAdsRequest{Title: "ufo"})

		require.NoError(t, err)
		assert.NotNil(t, page.Ads)
		assert.Empty(t, page.Ads)
		assert.Nil(t, page.Next)
	})

	t.Run("passes the filters and the cursor to the search", func(t *testing.T) {
		ads := mock.New(t)
		cursor := domain.AdCursor{CreatedAt: now, ID: 50}
		ads.On("SearchAds", ctx, adsdao.SearchAdsRequest{
			OwnerID: "u1", MinPriceCents: 100, MaxPriceCents: 900, Title: "bike", After: &cursor, Limit: 11,
		}).Return(nil, nil)

		_, err := usecase.NewListAdsFunc(ads, &nicknameBook{})(ctx, usecase.ListAdsRequest{
			OwnerID: "u1", MinPriceCents: 100, MaxPriceCents: 900, Title: "bike", After: &cursor, PageSize: 10,
		})

		require.NoError(t, err)
	})

	t.Run("lowers an oversized page to the maximum", func(t *testing.T) {
		ads := mock.New(t)
		ads.On("SearchAds", ctx, adsdao.SearchAdsRequest{Limit: usecase.MaxPageSize + 1}).Return(nil, nil)

		_, err := usecase.NewListAdsFunc(ads, &nicknameBook{})(ctx, usecase.ListAdsRequest{PageSize: 100000})

		require.NoError(t, err)
	})

	t.Run("wraps DAO errors", func(t *testing.T) {
		ads := mock.New(t)
		dbErr := errors.New("connection reset")
		ads.On("SearchAds", ctx, adsdao.SearchAdsRequest{Limit: usecase.DefaultPageSize + 1}).Return(nil, dbErr)

		_, err := usecase.NewListAdsFunc(ads, &nicknameBook{})(ctx, usecase.ListAdsRequest{})

		require.Error(t, err)
		assert.ErrorIs(t, err, dbErr)
	})
}
