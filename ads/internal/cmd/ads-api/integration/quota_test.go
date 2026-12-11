//go:build integration

package integration

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/usecase"
)

func newAdRequest(owner domain.UserID) usecase.CreateAdRequest {
	return usecase.CreateAdRequest{Title: "bike", PriceCents: 100, PhotoURL: "https://example.com/b.jpg", OwnerID: owner}
}

// publish creates `count` ads by hand and returns the results.
func publish(t *testing.T, create usecase.CreateAdFunc, owner domain.UserID, count int) []usecase.CreateAdResult {
	t.Helper()

	results := make([]usecase.CreateAdResult, 0, count)

	for range count {
		result, err := create(context.Background(), newAdRequest(owner))
		require.NoError(t, err)

		results = append(results, result)
	}

	return results
}

func TestTheSixthAdOfTheDayIsRefused(t *testing.T) {
	env := newEnvironment(t)
	create := usecase.NewCreateAdFunc(env.dao, knownUsers{}, domain.DefaultPublicationQuota)

	results := publish(t, create, env.owner, 5)

	for i, result := range results {
		assert.Equal(t, 4-i, result.Quota.Remaining, "the places left go down as ads are published")
	}

	_, err := create(context.Background(), newAdRequest(env.owner))

	var quotaErr *domain.QuotaExceededError
	require.ErrorAs(t, err, &quotaErr)
	assert.Zero(t, quotaErr.Status.Remaining)
	assert.Greater(t, quotaErr.Status.ResetsIn, 23*time.Hour+59*time.Minute, "the oldest ad has just been published: a place frees up in almost 24 hours")
	assert.LessOrEqual(t, quotaErr.Status.ResetsIn, 24*time.Hour)
	assert.Equal(t, 5, env.countAds(t, env.owner), "the refused ad was not stored")
}

func TestAConfiguredQuotaIsTheOneThatApplies(t *testing.T) {
	env := newEnvironment(t)
	small := domain.PublicationQuota{Limit: 2, Window: time.Hour}
	create := usecase.NewCreateAdFunc(env.dao, knownUsers{}, small)

	results := publish(t, create, env.owner, 2)
	assert.Equal(t, 0, results[1].Quota.Remaining, "two ads fill a quota of two")

	_, err := create(context.Background(), newAdRequest(env.owner))

	var quotaErr *domain.QuotaExceededError
	require.ErrorAs(t, err, &quotaErr)
	assert.Equal(t, 2, quotaErr.Status.Limit)
	assert.Equal(t, time.Hour, quotaErr.Status.Window)
	assert.LessOrEqual(t, quotaErr.Status.ResetsIn, time.Hour, "a place frees up within the window of this quota, not within a day")
	assert.Equal(t, 2, env.countAds(t, env.owner), "the third ad was not stored")
}

func TestSimultaneousPublicationsNeverExceedTheQuota(t *testing.T) {
	env := newEnvironment(t)
	create := usecase.NewCreateAdFunc(env.dao, knownUsers{}, domain.DefaultPublicationQuota)

	const attempts = 20

	var wg sync.WaitGroup

	errs := make([]error, attempts)

	for i := range attempts {
		wg.Add(1)

		go func() {
			defer wg.Done()

			_, errs[i] = create(context.Background(), newAdRequest(env.owner))
		}()
	}

	wg.Wait()

	created, refused := 0, 0

	for _, err := range errs {
		switch {
		case err == nil:
			created++
		case errors.Is(err, domain.ErrQuotaExceeded):
			refused++
		default:
			require.NoError(t, err, "the only acceptable failure is the quota")
		}
	}

	assert.Equal(t, 5, created, "twenty simultaneous requests, five places")
	assert.Equal(t, attempts-5, refused)
	assert.Equal(t, 5, env.countAds(t, env.owner), "and five ads in the database, not six")
}

func TestDeletingAnAdGivesItsPlaceBack(t *testing.T) {
	env := newEnvironment(t)
	ctx := context.Background()
	create := usecase.NewCreateAdFunc(env.dao, knownUsers{}, domain.DefaultPublicationQuota)

	results := publish(t, create, env.owner, 5)

	_, err := create(ctx, newAdRequest(env.owner))
	require.ErrorIs(t, err, domain.ErrQuotaExceeded)

	require.NoError(t, env.dao.DeleteAd(ctx, results[2].AdID))

	again, err := create(ctx, newAdRequest(env.owner))

	require.NoError(t, err, "a user who deletes a mistake can publish the right ad")
	assert.Zero(t, again.Quota.Remaining)
}

func TestTheWindowRolls(t *testing.T) {
	env := newEnvironment(t)
	ctx := context.Background()
	create := usecase.NewCreateAdFunc(env.dao, knownUsers{}, domain.DefaultPublicationQuota)

	results := publish(t, create, env.owner, 5)

	// Three of the five ads were published 25 hours ago, one two hours before the window ends for it.
	for _, result := range results[:3] {
		_, err := env.db.ExecContext(ctx, `UPDATE ads SET created_at = now() - interval '25 hours' WHERE id = $1`, int64(result.AdID))
		require.NoError(t, err)
	}

	_, err := env.db.ExecContext(ctx, `UPDATE ads SET created_at = now() - interval '22 hours' WHERE id = $1`, int64(results[3].AdID))
	require.NoError(t, err)

	got, err := create(ctx, newAdRequest(env.owner))

	require.NoError(t, err, "only two ads are left in the window, so there is room")
	assert.Equal(t, 2, got.Quota.Remaining, "three in the window now: the 22 hour old one, the recent one and this one")
	assert.InDelta(t, 2*time.Hour.Seconds(), got.Quota.ResetsIn.Seconds(), 60, "the next place frees up when the 22 hour old ad leaves the window")
}

func TestUsersDoNotShareAQuota(t *testing.T) {
	env := newEnvironment(t)
	create := usecase.NewCreateAdFunc(env.dao, knownUsers{}, domain.DefaultPublicationQuota)
	other := newOwnerID(t)

	t.Cleanup(func() { _, _ = env.db.Exec(`DELETE FROM ads WHERE user_id = $1::uuid`, string(other)) })

	publish(t, create, env.owner, 5)

	result, err := create(context.Background(), newAdRequest(other))

	require.NoError(t, err)
	assert.Equal(t, 4, result.Quota.Remaining)
}

func TestImportedAdsDoNotCountAndAreNotBlocked(t *testing.T) {
	env := newEnvironment(t)
	ctx := context.Background()
	create := usecase.NewCreateAdFunc(env.dao, knownUsers{}, domain.DefaultPublicationQuota)
	importAds := usecase.NewImportAdsFunc(env.dao, knownUsers{})

	_, err := importAds(ctx, usecase.ImportAdsRequest{OwnerID: env.owner, Ads: adsOf(20)})
	require.NoError(t, err)

	results := publish(t, create, env.owner, 5)
	assert.Zero(t, results[4].Quota.Remaining, "twenty imported ads did not use a single place")

	_, err = create(ctx, newAdRequest(env.owner))
	require.ErrorIs(t, err, domain.ErrQuotaExceeded)

	_, err = importAds(ctx, usecase.ImportAdsRequest{OwnerID: env.owner, Ads: adsOf(3)})
	require.NoError(t, err, "a user at the limit can still import: it is a separate process")
	assert.Equal(t, 28, env.countAds(t, env.owner))
}

// failingCreate wraps a DAO so that every transaction fails when it creates an ad, after the owner was locked and counted.
type failingCreate struct {
	adsdao.DAO
	failure error
}

func (d failingCreate) Begin(ctx context.Context) (adsdao.Tx, error) {
	tx, err := d.DAO.Begin(ctx)
	if err != nil {
		return nil, err
	}

	return failingCreateTx{Tx: tx, failure: d.failure}, nil
}

type failingCreateTx struct {
	adsdao.Tx
	failure error
}

func (tx failingCreateTx) CreateAd(context.Context, adsdao.CreateAdRequest) (domain.AdID, error) {
	return 0, tx.failure
}

func TestAFailedCreationCostsNoPlace(t *testing.T) {
	env := newEnvironment(t)
	ctx := context.Background()
	crash := errors.New("the connection broke while inserting")

	for range 8 {
		_, err := usecase.NewCreateAdFunc(failingCreate{DAO: env.dao, failure: crash}, knownUsers{}, domain.DefaultPublicationQuota)(ctx, newAdRequest(env.owner))
		require.ErrorIs(t, err, crash)
	}

	results := publish(t, usecase.NewCreateAdFunc(env.dao, knownUsers{}, domain.DefaultPublicationQuota), env.owner, 5)

	assert.Zero(t, results[4].Quota.Remaining, "eight failures, and all five places were still there")
}
