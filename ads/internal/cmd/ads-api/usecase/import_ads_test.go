package usecase_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	testifymock "github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao/mock"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/usecase"
)

const importOwner = domain.UserID("user-1")

var (
	bike    = usecase.ImportedAd{Title: "bike", PriceCents: 5000, PhotoURL: "https://example.com/bike.jpg"}
	scooter = usecase.ImportedAd{Title: "scooter", PriceCents: 8000, PhotoURL: "https://example.com/scooter.jpg"}

	bikeAndScooter = []adsdao.CreateAdRequest{
		{Title: "bike", PriceCents: 5000, PhotoURL: "https://example.com/bike.jpg", OwnerID: importOwner, Source: domain.SourceImport},
		{Title: "scooter", PriceCents: 8000, PhotoURL: "https://example.com/scooter.jpg", OwnerID: importOwner, Source: domain.SourceImport},
	}
)

// expectTransaction expects a transaction to be opened and, whatever happens, ended: rolling back a committed transaction is harmless, and the use case always asks for it.
func expectTransaction(ctx context.Context, ads *mock.Mock) {
	ads.On("Begin", ctx).Return(nil)
	ads.On("Rollback").Return(nil)
}

func TestImportAds(t *testing.T) {
	ctx := context.Background()
	request := usecase.ImportAdsRequest{OwnerID: importOwner, Ads: []usecase.ImportedAd{bike, scooter}}
	keyed := request
	keyed.IdempotencyKey = "key-1"
	fingerprint := usecase.FingerprintImport(request.Ads)

	t.Run("without a key: stores every ad in one transaction", func(t *testing.T) {
		ads := mock.New(t) // ReserveImport has no expectation: the ledger is not used without a key
		expectTransaction(ctx, ads)
		ads.On("CreateAds", ctx, bikeAndScooter).Return([]domain.AdID{10, 11}, nil)
		ads.On("Commit").Return(nil)
		users := &fakeDirectory{nickname: "alice"}

		got, err := usecase.NewImportAdsFunc(ads, users)(ctx, request)

		require.NoError(t, err)
		assert.Equal(t, usecase.ImportAdsResult{AdIDs: []domain.AdID{10, 11}}, got)
		assert.Equal(t, []domain.UserID{importOwner}, users.asked, "the owner is verified once for the whole batch")
	})

	t.Run("with a new key: reserves it, stores the ads and records their ids, in one transaction", func(t *testing.T) {
		ads := mock.New(t)
		expectTransaction(ctx, ads)
		ads.On("ReserveImport", ctx, importOwner, "key-1", fingerprint).Return(adsdao.ImportReservation{Reserved: true}, nil)
		ads.On("CreateAds", ctx, bikeAndScooter).Return([]domain.AdID{10, 11}, nil)
		ads.On("CompleteImport", ctx, importOwner, "key-1", []domain.AdID{10, 11}).Return(nil)
		ads.On("Commit").Return(nil)

		got, err := usecase.NewImportAdsFunc(ads, &fakeDirectory{nickname: "alice"})(ctx, keyed)

		require.NoError(t, err)
		assert.Equal(t, usecase.ImportAdsResult{AdIDs: []domain.AdID{10, 11}}, got)
		assert.False(t, got.Replayed)
	})

	t.Run("a retry with the same key creates nothing and returns the first result", func(t *testing.T) {
		ads := mock.New(t) // no CreateAds expectation: creating anything would fail the test
		expectTransaction(ctx, ads)
		ads.On("ReserveImport", ctx, importOwner, "key-1", fingerprint).Return(adsdao.ImportReservation{
			PreviousFingerprint: fingerprint,
			PreviousAdIDs:       []domain.AdID{10, 11},
		}, nil)
		ads.On("Commit").Return(nil)

		got, err := usecase.NewImportAdsFunc(ads, &fakeDirectory{nickname: "alice"})(ctx, keyed)

		require.NoError(t, err)
		assert.Equal(t, usecase.ImportAdsResult{AdIDs: []domain.AdID{10, 11}, Replayed: true}, got)
	})

	t.Run("the same key with other ads is refused, not answered with ads that were not sent", func(t *testing.T) {
		ads := mock.New(t) // no CreateAds and no Commit expectation
		expectTransaction(ctx, ads)
		ads.On("ReserveImport", ctx, importOwner, "key-1", fingerprint).Return(adsdao.ImportReservation{
			PreviousFingerprint: "the fingerprint of other ads",
			PreviousAdIDs:       []domain.AdID{10, 11},
		}, nil)

		_, err := usecase.NewImportAdsFunc(ads, &fakeDirectory{nickname: "alice"})(ctx, keyed)

		assert.ErrorIs(t, err, domain.ErrIdempotencyKeyReused)
	})

	t.Run("a failure while storing commits nothing", func(t *testing.T) {
		ads := mock.New(t) // no Commit expectation: committing would fail the test
		expectTransaction(ctx, ads)
		dbErr := errors.New("connection reset")
		ads.On("CreateAds", ctx, bikeAndScooter).Return(nil, dbErr)

		_, err := usecase.NewImportAdsFunc(ads, &fakeDirectory{nickname: "alice"})(ctx, request)

		assert.ErrorIs(t, err, dbErr)
	})

	t.Run("a failure while storing after the key was reserved commits nothing, so the key is free again", func(t *testing.T) {
		ads := mock.New(t) // no CompleteImport and no Commit expectation
		expectTransaction(ctx, ads)
		dbErr := errors.New("connection reset")
		ads.On("ReserveImport", ctx, importOwner, "key-1", fingerprint).Return(adsdao.ImportReservation{Reserved: true}, nil)
		ads.On("CreateAds", ctx, bikeAndScooter).Return(nil, dbErr)

		_, err := usecase.NewImportAdsFunc(ads, &fakeDirectory{nickname: "alice"})(ctx, keyed)

		assert.ErrorIs(t, err, dbErr)
	})

	t.Run("a failure while recording the import commits nothing", func(t *testing.T) {
		ads := mock.New(t)
		expectTransaction(ctx, ads)
		dbErr := errors.New("connection reset")
		ads.On("ReserveImport", ctx, importOwner, "key-1", fingerprint).Return(adsdao.ImportReservation{Reserved: true}, nil)
		ads.On("CreateAds", ctx, bikeAndScooter).Return([]domain.AdID{10, 11}, nil)
		ads.On("CompleteImport", ctx, importOwner, "key-1", []domain.AdID{10, 11}).Return(dbErr)

		_, err := usecase.NewImportAdsFunc(ads, &fakeDirectory{nickname: "alice"})(ctx, keyed)

		assert.ErrorIs(t, err, dbErr)
	})

	t.Run("a failure while reserving the key stores nothing", func(t *testing.T) {
		ads := mock.New(t)
		expectTransaction(ctx, ads)
		dbErr := errors.New("connection reset")
		ads.On("ReserveImport", ctx, importOwner, "key-1", fingerprint).Return(adsdao.ImportReservation{}, dbErr)

		_, err := usecase.NewImportAdsFunc(ads, &fakeDirectory{nickname: "alice"})(ctx, keyed)

		assert.ErrorIs(t, err, dbErr)
	})

	t.Run("a failed commit is an error", func(t *testing.T) {
		ads := mock.New(t)
		expectTransaction(ctx, ads)
		dbErr := errors.New("connection reset")
		ads.On("CreateAds", ctx, bikeAndScooter).Return([]domain.AdID{10, 11}, nil)
		ads.On("Commit").Return(dbErr)

		_, err := usecase.NewImportAdsFunc(ads, &fakeDirectory{nickname: "alice"})(ctx, request)

		assert.ErrorIs(t, err, dbErr)
	})

	t.Run("a transaction that cannot be opened is an error", func(t *testing.T) {
		ads := mock.New(t)
		dbErr := errors.New("no connection available")
		ads.On("Begin", ctx).Return(dbErr)

		_, err := usecase.NewImportAdsFunc(ads, &fakeDirectory{nickname: "alice"})(ctx, request)

		assert.ErrorIs(t, err, dbErr)
	})

	t.Run("a rollback that fails does not hide the original error", func(t *testing.T) {
		ads := mock.New(t)
		dbErr := errors.New("connection reset")
		ads.On("Begin", ctx).Return(nil)
		ads.On("Rollback").Return(errors.New("rollback failed too"))
		ads.On("CreateAds", ctx, bikeAndScooter).Return(nil, dbErr)

		_, err := usecase.NewImportAdsFunc(ads, &fakeDirectory{nickname: "alice"})(ctx, request)

		assert.ErrorIs(t, err, dbErr)
	})

	t.Run("an empty import succeeds without a transaction or a remote call", func(t *testing.T) {
		users := &fakeDirectory{}

		got, err := usecase.NewImportAdsFunc(mock.New(t), users)(ctx, usecase.ImportAdsRequest{OwnerID: importOwner})

		require.NoError(t, err)
		assert.NotNil(t, got.AdIDs, "an empty list, not a missing one")
		assert.Empty(t, got.AdIDs)
		assert.Empty(t, users.asked)
	})

	t.Run("reports every invalid ad by position, before any remote call or transaction", func(t *testing.T) {
		users := &fakeDirectory{nickname: "alice"}
		invalidPrice := usecase.ImportedAd{Title: "x", PriceCents: -1, PhotoURL: "https://example.com/x.jpg"}
		invalidURL := usecase.ImportedAd{Title: "y", PriceCents: 1, PhotoURL: "nope"}

		_, err := usecase.NewImportAdsFunc(mock.New(t), users)(ctx, usecase.ImportAdsRequest{
			OwnerID: importOwner,
			Ads:     []usecase.ImportedAd{bike, invalidPrice, scooter, invalidURL},
		})

		var validationErr *domain.ValidationError
		require.ErrorAs(t, err, &validationErr)
		require.Len(t, validationErr.Fields, 2)
		assert.Equal(t, "ads[1].price_cents", validationErr.Fields[0].Field)
		assert.Equal(t, "ads[3].photo_url", validationErr.Fields[1].Field)
		assert.Empty(t, users.asked)
	})

	t.Run("refuses an import larger than the maximum", func(t *testing.T) {
		tooMany := make([]usecase.ImportedAd, usecase.MaxImportedAds+1)
		for i := range tooMany {
			tooMany[i] = bike
		}

		_, err := usecase.NewImportAdsFunc(mock.New(t), &fakeDirectory{})(ctx, usecase.ImportAdsRequest{OwnerID: importOwner, Ads: tooMany})

		var validationErr *domain.ValidationError
		require.ErrorAs(t, err, &validationErr)
		assert.Equal(t, "ads", validationErr.Fields[0].Field)
	})

	t.Run("accepts an import of exactly the maximum", func(t *testing.T) {
		atTheLimit := make([]usecase.ImportedAd, usecase.MaxImportedAds)
		for i := range atTheLimit {
			atTheLimit[i] = bike
		}

		ads := mock.New(t)
		expectTransaction(ctx, ads)
		ads.On("CreateAds", ctx, testifymock.MatchedBy(func(creations []adsdao.CreateAdRequest) bool {
			return len(creations) == usecase.MaxImportedAds
		})).Return(make([]domain.AdID, usecase.MaxImportedAds), nil)
		ads.On("Commit").Return(nil)

		_, err := usecase.NewImportAdsFunc(ads, &fakeDirectory{nickname: "alice"})(ctx, usecase.ImportAdsRequest{OwnerID: importOwner, Ads: atTheLimit})

		assert.NoError(t, err)
	})

	t.Run("rejects an unknown owner before opening a transaction", func(t *testing.T) {
		users := &fakeDirectory{err: domain.ErrUserNotFound}

		_, err := usecase.NewImportAdsFunc(mock.New(t), users)(ctx, request)

		assert.ErrorIs(t, err, domain.ErrUserNotFound)
	})

	t.Run("fails closed, before any transaction, when the users service cannot answer", func(t *testing.T) {
		users := &fakeDirectory{err: errors.New("identity service answered 503")}

		_, err := usecase.NewImportAdsFunc(mock.New(t), users)(ctx, request)

		assert.ErrorIs(t, err, domain.ErrUserServiceUnavailable)
	})
}

func TestFingerprintImport(t *testing.T) {
	t.Run("is the same for the same ads", func(t *testing.T) {
		assert.Equal(t, usecase.FingerprintImport([]usecase.ImportedAd{bike, scooter}), usecase.FingerprintImport([]usecase.ImportedAd{bike, scooter}))
	})

	t.Run("changes with the order, the content and the number of ads", func(t *testing.T) {
		original := usecase.FingerprintImport([]usecase.ImportedAd{bike, scooter})

		cheaperBike := bike
		cheaperBike.PriceCents--

		assert.NotEqual(t, original, usecase.FingerprintImport([]usecase.ImportedAd{scooter, bike}), "order")
		assert.NotEqual(t, original, usecase.FingerprintImport([]usecase.ImportedAd{cheaperBike, scooter}), "content")
		assert.NotEqual(t, original, usecase.FingerprintImport([]usecase.ImportedAd{bike}), "number of ads")
	})

	t.Run("is a hex sha-256", func(t *testing.T) {
		assert.Regexp(t, `^[0-9a-f]{64}$`, usecase.FingerprintImport([]usecase.ImportedAd{bike}))
	})
}
