package usecase_test

import (
	"context"
	"errors"
	"testing"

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
	storedAd = adsdao.CreateAdRequest{
		Title:      "mountain bike",
		PriceCents: 15000,
		PhotoURL:   "https://example.com/bike.jpg",
		OwnerID:    owner,
	}
)

func TestCreateAd(t *testing.T) {
	ctx := context.Background()

	t.Run("creates the ad of an existing owner", func(t *testing.T) {
		ads := mock.New(t)
		ads.On("CreateAd", ctx, storedAd).Return(domain.AdID(7), nil)
		users := &fakeDirectory{nickname: "alice"}

		got, err := usecase.NewCreateAdFunc(ads, users)(ctx, request)

		require.NoError(t, err)
		assert.Equal(t, domain.AdID(7), got)
		assert.Equal(t, []domain.UserID{owner}, users.asked, "the owner is verified")
	})

	t.Run("a failed insert is an error", func(t *testing.T) {
		ads := mock.New(t)
		dbErr := errors.New("connection reset")
		ads.On("CreateAd", ctx, storedAd).Return(domain.AdID(0), dbErr)

		_, err := usecase.NewCreateAdFunc(ads, &fakeDirectory{nickname: "alice"})(ctx, request)

		require.Error(t, err)
		assert.ErrorIs(t, err, dbErr)
	})

	t.Run("rejects an unknown owner before touching the database", func(t *testing.T) {
		ads := mock.New(t) // no CreateAd expectation
		users := &fakeDirectory{err: domain.ErrUserNotFound}

		_, err := usecase.NewCreateAdFunc(ads, users)(ctx, request)

		assert.ErrorIs(t, err, domain.ErrUserNotFound)
	})

	t.Run("fails closed, before the database, when the users service cannot answer", func(t *testing.T) {
		ads := mock.New(t)
		outage := errors.New("identity service answered 503")
		users := &fakeDirectory{err: outage}

		_, err := usecase.NewCreateAdFunc(ads, users)(ctx, request)

		assert.ErrorIs(t, err, domain.ErrUserServiceUnavailable)
		assert.ErrorIs(t, err, outage, "the cause stays available for the logs")
		assert.NotErrorIs(t, err, domain.ErrUserNotFound)
	})

	t.Run("validates the ad before calling the users service or the database", func(t *testing.T) {
		ads := mock.New(t)
		users := &fakeDirectory{nickname: "alice"}
		invalid := request
		invalid.PriceCents = -1
		invalid.PhotoURL = "javascript:alert(1)"

		_, err := usecase.NewCreateAdFunc(ads, users)(ctx, invalid)

		require.Error(t, err)
		assert.ErrorIs(t, err, domain.ErrInvalidInput)
		assert.Empty(t, users.asked, "a locally detectable mistake costs no remote call")
	})
}
