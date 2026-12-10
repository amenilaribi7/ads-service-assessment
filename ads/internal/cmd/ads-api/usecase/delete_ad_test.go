package usecase_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	mockdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao/mock"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/usecase"
)

func TestDeleteAd(t *testing.T) {
	ctx := context.Background()

	const (
		owner = domain.UserID("00000000-0000-0000-0000-000000000001")
		other = domain.UserID("00000000-0000-0000-0000-000000000002")
	)

	ownedAd := domain.Ad{ID: 42, Title: "bike", UserID: owner}
	req := usecase.DeleteAdRequest{ID: 42, CallerID: owner}

	t.Run("owner deletes the ad", func(t *testing.T) {
		m := mockdao.New(t)
		m.On("GetAdByID", ctx, domain.AdID(42)).Return(ownedAd, nil)
		m.On("DeleteAd", ctx, domain.AdID(42)).Return(nil)

		require.NoError(t, usecase.NewDeleteAdFunc(m)(ctx, req))
	})

	t.Run("unknown ad is not found and nothing is deleted", func(t *testing.T) {
		m := mockdao.New(t) // no DeleteAd expectation: calling it fails the test
		m.On("GetAdByID", ctx, domain.AdID(42)).Return(domain.Ad{}, adsdao.ErrNotFound)

		err := usecase.NewDeleteAdFunc(m)(ctx, req)

		assert.ErrorIs(t, err, adsdao.ErrNotFound)
	})

	t.Run("someone else's ad is forbidden and nothing is deleted", func(t *testing.T) {
		m := mockdao.New(t) // no DeleteAd expectation: calling it fails the test
		m.On("GetAdByID", ctx, domain.AdID(42)).Return(ownedAd, nil)

		err := usecase.NewDeleteAdFunc(m)(ctx, usecase.DeleteAdRequest{ID: 42, CallerID: other})

		assert.ErrorIs(t, err, domain.ErrForbidden)
	})

	t.Run("ad deleted concurrently reports not found", func(t *testing.T) {
		m := mockdao.New(t)
		m.On("GetAdByID", ctx, domain.AdID(42)).Return(ownedAd, nil)
		m.On("DeleteAd", ctx, domain.AdID(42)).Return(adsdao.ErrNotFound)

		err := usecase.NewDeleteAdFunc(m)(ctx, req)

		assert.ErrorIs(t, err, adsdao.ErrNotFound)
	})

	t.Run("error while reading the ad", func(t *testing.T) {
		m := mockdao.New(t)
		dbErr := errors.New("connection reset")
		m.On("GetAdByID", ctx, domain.AdID(42)).Return(domain.Ad{}, dbErr)

		err := usecase.NewDeleteAdFunc(m)(ctx, req)

		assert.ErrorIs(t, err, dbErr)
	})

	t.Run("error while deleting the ad", func(t *testing.T) {
		m := mockdao.New(t)
		dbErr := errors.New("connection reset")
		m.On("GetAdByID", ctx, domain.AdID(42)).Return(ownedAd, nil)
		m.On("DeleteAd", ctx, domain.AdID(42)).Return(dbErr)

		err := usecase.NewDeleteAdFunc(m)(ctx, req)

		assert.ErrorIs(t, err, dbErr)
	})
}
