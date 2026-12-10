//go:build integration

// Package integration tests the bulk import against a real PostgreSQL. What it proves, atomicity and idempotency under concurrency, depends on how the database behaves, so a mock cannot stand in for it.
//
// Run it against a database that has the migrations applied (the docker compose one does):
//
//	TEST_DATABASE_URL='postgres://ads:ads@localhost:5432/ads?sslmode=disable' go test -tags integration ./ads/internal/cmd/ads-api/integration/
package integration

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao/postgres"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/usecase"
)

// environment gives a test a DAO, a direct connection to count what was really stored, and a brand new owner. Everything the owner created is deleted when the test ends, so tests never see each other's data.
type environment struct {
	dao   *postgres.DAO
	db    *sql.DB
	owner domain.UserID
}

func newEnvironment(t *testing.T) environment {
	t.Helper()

	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set: skipping the tests that need a real PostgreSQL")
	}

	ctx := context.Background()

	dao, err := postgres.New(ctx, postgres.DefaultConfig(dsn))
	require.NoError(t, err)

	db, err := sql.Open("pgx", dsn)
	require.NoError(t, err)

	owner := newOwnerID(t)

	t.Cleanup(func() {
		_, _ = db.ExecContext(ctx, `DELETE FROM ads WHERE user_id = $1::uuid`, string(owner))
		_, _ = db.ExecContext(ctx, `DELETE FROM deleted_ads WHERE user_id = $1::uuid`, string(owner))
		_, _ = db.ExecContext(ctx, `DELETE FROM ad_imports WHERE user_id = $1::uuid`, string(owner))
		_ = db.Close()
		_ = dao.Close()
	})

	return environment{dao: dao, db: db, owner: owner}
}

func newOwnerID(t *testing.T) domain.UserID {
	t.Helper()

	var b [16]byte

	_, err := rand.Read(b[:])
	require.NoError(t, err)

	return domain.UserID(fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]))
}

func (e environment) countAds(t *testing.T, owner domain.UserID) int {
	t.Helper()

	var count int
	require.NoError(t, e.db.QueryRow(`SELECT count(*) FROM ads WHERE user_id = $1::uuid`, string(owner)).Scan(&count))

	return count
}

func (e environment) countRecordedImports(t *testing.T, owner domain.UserID) int {
	t.Helper()

	var count int
	require.NoError(t, e.db.QueryRow(`SELECT count(*) FROM ad_imports WHERE user_id = $1::uuid`, string(owner)).Scan(&count))

	return count
}

// knownUsers is a users service that knows everybody.
type knownUsers struct{}

func (knownUsers) FindNickname(context.Context, domain.UserID) (string, error) { return "alice", nil }

// failingAfterInsert wraps a DAO so that every transaction fails right after the ads were inserted: exactly the moment where the old import left a half done result behind.
type failingAfterInsert struct {
	adsdao.DAO
	failure error
}

func (d failingAfterInsert) Begin(ctx context.Context) (adsdao.Tx, error) {
	tx, err := d.DAO.Begin(ctx)
	if err != nil {
		return nil, err
	}

	return failingTx{Tx: tx, failure: d.failure}, nil
}

type failingTx struct {
	adsdao.Tx
	failure error
}

func (tx failingTx) CreateAds(ctx context.Context, reqs []adsdao.CreateAdRequest) ([]domain.AdID, error) {
	if _, err := tx.Tx.CreateAds(ctx, reqs); err != nil {
		return nil, err
	}

	return nil, tx.failure
}

func adsOf(count int) []usecase.ImportedAd {
	ads := make([]usecase.ImportedAd, 0, count)
	for i := range count {
		ads = append(ads, usecase.ImportedAd{
			Title:      fmt.Sprintf("ad-%03d", i),
			PriceCents: int64(100 + i),
			PhotoURL:   fmt.Sprintf("https://example.com/%03d.jpg", i),
		})
	}

	return ads
}

func TestBulkInsertKeepsTheOrderOfTheRequests(t *testing.T) {
	env := newEnvironment(t)
	ctx := context.Background()

	requests := make([]adsdao.CreateAdRequest, 0, 50)
	for _, ad := range adsOf(50) {
		requests = append(requests, adsdao.CreateAdRequest{Title: ad.Title, PriceCents: ad.PriceCents, PhotoURL: ad.PhotoURL, OwnerID: env.owner, Source: domain.SourceImport})
	}

	adIDs, err := env.dao.CreateAds(ctx, requests)

	require.NoError(t, err)
	require.Len(t, adIDs, 50)

	for i, adID := range adIDs {
		ad, err := env.dao.GetAdByID(ctx, adID)
		require.NoError(t, err)
		assert.Equal(t, requests[i].Title, ad.Title, "the identifier at position %d belongs to the ad at position %d of the request", i, i)
	}
}

func TestAFailedImportLeavesNothingAndCanBeRetried(t *testing.T) {
	env := newEnvironment(t)
	ctx := context.Background()
	request := usecase.ImportAdsRequest{OwnerID: env.owner, Ads: adsOf(10), IdempotencyKey: "retry-after-failure"}

	crash := errors.New("the connection broke after the ads were inserted")
	_, err := usecase.NewImportAdsFunc(failingAfterInsert{DAO: env.dao, failure: crash}, knownUsers{})(ctx, request)

	require.ErrorIs(t, err, crash)
	assert.Zero(t, env.countAds(t, env.owner), "no ad is left behind: this was the reported bug")
	assert.Zero(t, env.countRecordedImports(t, env.owner), "the key is free again, since its reservation was rolled back too")

	// The user runs the import again, with the same key.
	result, err := usecase.NewImportAdsFunc(env.dao, knownUsers{})(ctx, request)

	require.NoError(t, err)
	assert.False(t, result.Replayed)
	assert.Len(t, result.AdIDs, 10)
	assert.Equal(t, 10, env.countAds(t, env.owner), "ten ads, not sixteen: nothing appears twice")
}

func TestARetryAfterALostResponseDoesNotDuplicate(t *testing.T) {
	env := newEnvironment(t)
	ctx := context.Background()
	importAds := usecase.NewImportAdsFunc(env.dao, knownUsers{})
	request := usecase.ImportAdsRequest{OwnerID: env.owner, Ads: adsOf(10), IdempotencyKey: "lost-response"}

	first, err := importAds(ctx, request)
	require.NoError(t, err)
	assert.False(t, first.Replayed)

	// The client never got the answer and sends the very same request again.
	second, err := importAds(ctx, request)

	require.NoError(t, err)
	assert.True(t, second.Replayed)
	assert.Equal(t, first.AdIDs, second.AdIDs, "the retry gets the identifiers of the first import")
	assert.Equal(t, 10, env.countAds(t, env.owner), "nothing was created the second time")
}

func TestTheSameKeyForOtherAdsIsRefused(t *testing.T) {
	env := newEnvironment(t)
	ctx := context.Background()
	importAds := usecase.NewImportAdsFunc(env.dao, knownUsers{})

	_, err := importAds(ctx, usecase.ImportAdsRequest{OwnerID: env.owner, Ads: adsOf(3), IdempotencyKey: "one-key"})
	require.NoError(t, err)

	_, err = importAds(ctx, usecase.ImportAdsRequest{OwnerID: env.owner, Ads: adsOf(5), IdempotencyKey: "one-key"})

	assert.ErrorIs(t, err, domain.ErrIdempotencyKeyReused)
	assert.Equal(t, 3, env.countAds(t, env.owner), "the second import created nothing")
}

func TestKeysBelongToTheirUser(t *testing.T) {
	env := newEnvironment(t)
	ctx := context.Background()
	importAds := usecase.NewImportAdsFunc(env.dao, knownUsers{})
	other := newOwnerID(t)

	t.Cleanup(func() {
		_, _ = env.db.Exec(`DELETE FROM ads WHERE user_id = $1::uuid`, string(other))
		_, _ = env.db.Exec(`DELETE FROM ad_imports WHERE user_id = $1::uuid`, string(other))
	})

	_, err := importAds(ctx, usecase.ImportAdsRequest{OwnerID: env.owner, Ads: adsOf(3), IdempotencyKey: "same-key"})
	require.NoError(t, err)

	result, err := importAds(ctx, usecase.ImportAdsRequest{OwnerID: other, Ads: adsOf(3), IdempotencyKey: "same-key"})

	require.NoError(t, err)
	assert.False(t, result.Replayed, "another user's key is a different key: one user cannot replay the import of another")
	assert.Equal(t, 3, env.countAds(t, other))
}

func TestConcurrentRequestsWithTheSameKeyImportOnce(t *testing.T) {
	env := newEnvironment(t)
	ctx := context.Background()
	importAds := usecase.NewImportAdsFunc(env.dao, knownUsers{})
	request := usecase.ImportAdsRequest{OwnerID: env.owner, Ads: adsOf(20), IdempotencyKey: "double-click"}

	const requests = 12

	var wg sync.WaitGroup

	results := make([]usecase.ImportAdsResult, requests)
	errs := make([]error, requests)

	for i := range requests {
		wg.Add(1)

		go func() {
			defer wg.Done()

			results[i], errs[i] = importAds(ctx, request)
		}()
	}

	wg.Wait()

	replayed := 0

	for i := range requests {
		require.NoError(t, errs[i])
		assert.Equal(t, results[0].AdIDs, results[i].AdIDs, "every request gets the same identifiers")

		if results[i].Replayed {
			replayed++
		}
	}

	assert.Equal(t, requests-1, replayed, "exactly one request did the import, the others waited and replayed it")
	assert.Equal(t, 20, env.countAds(t, env.owner), "twelve simultaneous requests, twenty ads")
	assert.Equal(t, 1, env.countRecordedImports(t, env.owner))
}

func TestWithoutAKeyARepeatedImportCreatesTheAdsAgain(t *testing.T) {
	// This documents the limit of the optional key: the import is atomic either way, but only a key lets the service recognise a retry.
	env := newEnvironment(t)
	ctx := context.Background()
	importAds := usecase.NewImportAdsFunc(env.dao, knownUsers{})
	request := usecase.ImportAdsRequest{OwnerID: env.owner, Ads: adsOf(4)}

	_, err := importAds(ctx, request)
	require.NoError(t, err)
	_, err = importAds(ctx, request)
	require.NoError(t, err)

	assert.Equal(t, 8, env.countAds(t, env.owner))
	assert.Zero(t, env.countRecordedImports(t, env.owner), "nothing is recorded without a key")
}

// ageImport makes a recorded import look as old as age.
func (e environment) ageImport(t *testing.T, key string, age time.Duration) {
	t.Helper()

	_, err := e.db.ExecContext(context.Background(),
		`UPDATE ad_imports SET created_at = now() - make_interval(secs => $3) WHERE user_id = $1::uuid AND idempotency_key = $2`,
		string(e.owner), key, age.Seconds())
	require.NoError(t, err)
}

func TestAnExpiredKeyCanBeUsedAgain(t *testing.T) {
	env := newEnvironment(t)
	ctx := context.Background()
	importAds := usecase.NewImportAdsFunc(env.dao, knownUsers{})
	request := usecase.ImportAdsRequest{OwnerID: env.owner, Ads: adsOf(4), IdempotencyKey: "old-key"}

	_, err := importAds(ctx, request)
	require.NoError(t, err)

	env.ageImport(t, "old-key", adsdao.ImportKeyTTL+time.Hour)

	again, err := importAds(ctx, request)

	require.NoError(t, err)
	assert.False(t, again.Replayed, "an expired key is a new import, even before the purge has run")
	assert.Equal(t, 8, env.countAds(t, env.owner))
}

func TestThePurgeDeletesOnlyTheExpiredKeys(t *testing.T) {
	env := newEnvironment(t)
	ctx := context.Background()
	importAds := usecase.NewImportAdsFunc(env.dao, knownUsers{})

	for _, key := range []string{"expired", "recent"} {
		_, err := importAds(ctx, usecase.ImportAdsRequest{OwnerID: env.owner, Ads: adsOf(1), IdempotencyKey: key})
		require.NoError(t, err)
	}

	env.ageImport(t, "expired", adsdao.ImportKeyTTL+time.Hour)

	purged, err := env.dao.PurgeExpiredImports(ctx)

	require.NoError(t, err)
	assert.GreaterOrEqual(t, purged, int64(1))
	assert.Equal(t, 1, env.countRecordedImports(t, env.owner), "only the recent key is left")

	replay, err := importAds(ctx, usecase.ImportAdsRequest{OwnerID: env.owner, Ads: adsOf(1), IdempotencyKey: "recent"})
	require.NoError(t, err)
	assert.True(t, replay.Replayed)
}
