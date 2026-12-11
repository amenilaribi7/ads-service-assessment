package usecase_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao/mock"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/usecase"
)

const owner = domain.UserID("user-1")

var (
	request = usecase.CreateAdRequest{
		Title:      "mountain bike",
		PriceCents: 15000,
		PhotoURL:   "https://example.com/bike.jpg",
		OwnerID:    owner,
	}
	// manualAd is what is stored: an ad published by hand, so one that counts against the quota.
	manualAd = adsdao.CreateAdRequest{
		Title:      "mountain bike",
		PriceCents: 15000,
		PhotoURL:   "https://example.com/bike.jpg",
		OwnerID:    owner,
		Source:     domain.SourceManual,
	}
)

// expectQuotaCheck expects the owner to be locked and counted inside a transaction that is always ended.
func expectQuotaCheck(ctx context.Context, ads *mock.Mock, usage adsdao.ManualAdsUsage) {
	ads.On("Begin", ctx).Return(nil)
	ads.On("Rollback").Return(nil)
	ads.On("LockPublications", ctx, owner).Return(nil)
	ads.On("CountManualAds", ctx, owner, domain.DefaultPublicationQuota.Window).Return(usage, nil)
}

func TestCreateAd(t *testing.T) {
	ctx := context.Background()

	t.Run("creates the ad of an existing owner and says how many places are left", func(t *testing.T) {
		ads := mock.New(t)
		expectQuotaCheck(ctx, ads, adsdao.ManualAdsUsage{})
		ads.On("CreateAd", ctx, manualAd).Return(domain.AdID(7), nil)
		ads.On("Commit").Return(nil)
		users := &fakeDirectory{nickname: "alice"}

		got, err := usecase.NewCreateAdFunc(ads, users, domain.DefaultPublicationQuota)(ctx, request)

		require.NoError(t, err)
		assert.Equal(t, domain.AdID(7), got.AdID)
		assert.Equal(t, domain.QuotaStatus{Limit: 5, Remaining: 4, Window: 24 * time.Hour, ResetsIn: 24 * time.Hour}, got.Quota, "the first ad of the window leaves it in 24 hours")
		assert.Equal(t, []domain.UserID{owner}, users.asked, "the owner is verified")
	})

	t.Run("the places left decrease and the reset time is the one of the oldest ad", func(t *testing.T) {
		ads := mock.New(t)
		expectQuotaCheck(ctx, ads, adsdao.ManualAdsUsage{Count: 2, OldestLeavesWindowIn: 3*time.Hour + 12*time.Minute})
		ads.On("CreateAd", ctx, manualAd).Return(domain.AdID(8), nil)
		ads.On("Commit").Return(nil)

		got, err := usecase.NewCreateAdFunc(ads, &fakeDirectory{nickname: "alice"}, domain.DefaultPublicationQuota)(ctx, request)

		require.NoError(t, err)
		assert.Equal(t, domain.QuotaStatus{Limit: 5, Remaining: 2, Window: 24 * time.Hour, ResetsIn: 3*time.Hour + 12*time.Minute}, got.Quota)
	})

	t.Run("the fifth ad is the last one allowed", func(t *testing.T) {
		ads := mock.New(t)
		expectQuotaCheck(ctx, ads, adsdao.ManualAdsUsage{Count: 4, OldestLeavesWindowIn: time.Hour})
		ads.On("CreateAd", ctx, manualAd).Return(domain.AdID(9), nil)
		ads.On("Commit").Return(nil)

		got, err := usecase.NewCreateAdFunc(ads, &fakeDirectory{nickname: "alice"}, domain.DefaultPublicationQuota)(ctx, request)

		require.NoError(t, err)
		assert.Zero(t, got.Quota.Remaining)
	})

	t.Run("the sixth ad is refused, with when a place frees up, and nothing is stored", func(t *testing.T) {
		ads := mock.New(t) // no CreateAd and no Commit expectation: storing or committing would fail the test
		expectQuotaCheck(ctx, ads, adsdao.ManualAdsUsage{Count: 5, OldestLeavesWindowIn: 3*time.Hour + 12*time.Minute})

		_, err := usecase.NewCreateAdFunc(ads, &fakeDirectory{nickname: "alice"}, domain.DefaultPublicationQuota)(ctx, request)

		require.ErrorIs(t, err, domain.ErrQuotaExceeded)

		var quotaErr *domain.QuotaExceededError
		require.ErrorAs(t, err, &quotaErr)
		assert.Equal(t, domain.QuotaStatus{Limit: 5, Remaining: 0, Window: 24 * time.Hour, ResetsIn: 3*time.Hour + 12*time.Minute}, quotaErr.Status)
	})

	t.Run("an owner above the limit stays refused", func(t *testing.T) {
		ads := mock.New(t)
		expectQuotaCheck(ctx, ads, adsdao.ManualAdsUsage{Count: 9, OldestLeavesWindowIn: time.Minute})

		_, err := usecase.NewCreateAdFunc(ads, &fakeDirectory{nickname: "alice"}, domain.DefaultPublicationQuota)(ctx, request)

		assert.ErrorIs(t, err, domain.ErrQuotaExceeded)
	})

	t.Run("follows the configured quota: its window is counted and its limit is the one that refuses", func(t *testing.T) {
		quota := domain.PublicationQuota{Limit: 2, Window: time.Hour}
		ads := mock.New(t)
		ads.On("Begin", ctx).Return(nil)
		ads.On("Rollback").Return(nil)
		ads.On("LockPublications", ctx, owner).Return(nil)
		ads.On("CountManualAds", ctx, owner, time.Hour).Return(adsdao.ManualAdsUsage{Count: 1, OldestLeavesWindowIn: 20 * time.Minute}, nil).Once()
		ads.On("CountManualAds", ctx, owner, time.Hour).Return(adsdao.ManualAdsUsage{Count: 2, OldestLeavesWindowIn: 20 * time.Minute}, nil).Once()
		ads.On("CreateAd", ctx, manualAd).Return(domain.AdID(7), nil).Once()
		ads.On("Commit").Return(nil)
		create := usecase.NewCreateAdFunc(ads, &fakeDirectory{nickname: "alice"}, quota)

		got, err := create(ctx, request)
		require.NoError(t, err)
		assert.Equal(t, domain.QuotaStatus{Limit: 2, Remaining: 0, Window: time.Hour, ResetsIn: 20 * time.Minute}, got.Quota, "the second ad of two is the last")

		_, err = create(ctx, request)
		var quotaErr *domain.QuotaExceededError
		require.ErrorAs(t, err, &quotaErr)
		assert.Equal(t, domain.QuotaStatus{Limit: 2, Remaining: 0, Window: time.Hour, ResetsIn: 20 * time.Minute}, quotaErr.Status)
	})

	t.Run("a failed insert commits nothing, so it never costs a place", func(t *testing.T) {
		ads := mock.New(t) // no Commit expectation
		expectQuotaCheck(ctx, ads, adsdao.ManualAdsUsage{})
		dbErr := errors.New("connection reset")
		ads.On("CreateAd", ctx, manualAd).Return(domain.AdID(0), dbErr)

		_, err := usecase.NewCreateAdFunc(ads, &fakeDirectory{nickname: "alice"}, domain.DefaultPublicationQuota)(ctx, request)

		require.Error(t, err)
		assert.ErrorIs(t, err, dbErr)
		assert.NotErrorIs(t, err, domain.ErrQuotaExceeded)
	})

	t.Run("a lock that cannot be taken stops the creation", func(t *testing.T) {
		ads := mock.New(t)
		dbErr := errors.New("connection reset")
		ads.On("Begin", ctx).Return(nil)
		ads.On("Rollback").Return(nil)
		ads.On("LockPublications", ctx, owner).Return(dbErr)

		_, err := usecase.NewCreateAdFunc(ads, &fakeDirectory{nickname: "alice"}, domain.DefaultPublicationQuota)(ctx, request)

		assert.ErrorIs(t, err, dbErr)
	})

	t.Run("a count that fails stops the creation", func(t *testing.T) {
		ads := mock.New(t)
		dbErr := errors.New("connection reset")
		ads.On("Begin", ctx).Return(nil)
		ads.On("Rollback").Return(nil)
		ads.On("LockPublications", ctx, owner).Return(nil)
		ads.On("CountManualAds", ctx, owner, domain.DefaultPublicationQuota.Window).Return(adsdao.ManualAdsUsage{}, dbErr)

		_, err := usecase.NewCreateAdFunc(ads, &fakeDirectory{nickname: "alice"}, domain.DefaultPublicationQuota)(ctx, request)

		assert.ErrorIs(t, err, dbErr)
	})

	t.Run("a failed commit is an error", func(t *testing.T) {
		ads := mock.New(t)
		expectQuotaCheck(ctx, ads, adsdao.ManualAdsUsage{})
		dbErr := errors.New("connection reset")
		ads.On("CreateAd", ctx, manualAd).Return(domain.AdID(7), nil)
		ads.On("Commit").Return(dbErr)

		_, err := usecase.NewCreateAdFunc(ads, &fakeDirectory{nickname: "alice"}, domain.DefaultPublicationQuota)(ctx, request)

		assert.ErrorIs(t, err, dbErr)
	})

	t.Run("rejects an unknown owner before opening a transaction", func(t *testing.T) {
		ads := mock.New(t) // no Begin expectation
		users := &fakeDirectory{err: domain.ErrUserNotFound}

		_, err := usecase.NewCreateAdFunc(ads, users, domain.DefaultPublicationQuota)(ctx, request)

		assert.ErrorIs(t, err, domain.ErrUserNotFound)
	})

	t.Run("fails closed, before any transaction, when the users service cannot answer", func(t *testing.T) {
		ads := mock.New(t)
		outage := errors.New("identity service answered 503")
		users := &fakeDirectory{err: outage}

		_, err := usecase.NewCreateAdFunc(ads, users, domain.DefaultPublicationQuota)(ctx, request)

		assert.ErrorIs(t, err, domain.ErrUserServiceUnavailable)
		assert.ErrorIs(t, err, outage, "the cause stays available for the logs")
		assert.NotErrorIs(t, err, domain.ErrUserNotFound)
	})

	t.Run("validates the ad before calling the users service or the database", func(t *testing.T) {
		ads := mock.New(t) // no Begin expectation
		users := &fakeDirectory{nickname: "alice"}
		invalid := request
		invalid.PriceCents = -1
		invalid.PhotoURL = "javascript:alert(1)"

		_, err := usecase.NewCreateAdFunc(ads, users, domain.DefaultPublicationQuota)(ctx, invalid)

		require.Error(t, err)
		assert.ErrorIs(t, err, domain.ErrInvalidInput)
		assert.Empty(t, users.asked, "a locally detectable mistake costs no remote call")
	})

	t.Run("a refused ad costs no place: validation comes before the quota", func(t *testing.T) {
		ads := mock.New(t) // the quota is never even looked at
		invalid := request
		invalid.PriceCents = -1

		_, err := usecase.NewCreateAdFunc(ads, &fakeDirectory{nickname: "alice"}, domain.DefaultPublicationQuota)(ctx, invalid)

		assert.NotErrorIs(t, err, domain.ErrQuotaExceeded)
	})
}
