package usecase_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	mockdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao/mock"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/usecase"
)

// fakeDirectory is a usecase.UserDirectory answering from a fixed result and recording who was asked.
type fakeDirectory struct {
	nickname string
	err      error
	asked    []domain.UserID
}

func (f *fakeDirectory) FindNickname(_ context.Context, id domain.UserID) (string, error) {
	f.asked = append(f.asked, id)

	return f.nickname, f.err
}

func TestGetAdByID(t *testing.T) {
	ctx := context.Background()
	want := domain.Ad{ID: 42, Title: "bike", Price: 5000, UserID: "user-1"}

	t.Run("returns the ad with the nickname of its owner", func(t *testing.T) {
		ads := mockdao.New(t)
		ads.On("GetAdByID", ctx, domain.AdID(42)).Return(want, nil)
		users := &fakeDirectory{nickname: "alice"}

		got, err := usecase.NewGetAdByIDFunc(ads, users)(ctx, 42)

		require.NoError(t, err)
		assert.Equal(t, usecase.AdDetails{Ad: want, Nickname: "alice"}, got)
		assert.Equal(t, []domain.UserID{"user-1"}, users.asked, "asks about the owner of the ad")
	})

	t.Run("returns the ad without nickname when the owner is unknown", func(t *testing.T) {
		ads := mockdao.New(t)
		ads.On("GetAdByID", ctx, domain.AdID(42)).Return(want, nil)
		users := &fakeDirectory{err: fmt.Errorf("wrapped: %w", domain.ErrUserNotFound)}

		got, err := usecase.NewGetAdByIDFunc(ads, users)(ctx, 42)

		require.NoError(t, err)
		assert.Equal(t, usecase.AdDetails{Ad: want}, got)
	})

	t.Run("returns the ad without nickname when the users service is known to be down", func(t *testing.T) {
		ads := mockdao.New(t)
		ads.On("GetAdByID", ctx, domain.AdID(42)).Return(want, nil)
		users := &fakeDirectory{err: domain.ErrUserServiceUnavailable}

		got, err := usecase.NewGetAdByIDFunc(ads, users)(ctx, 42)

		require.NoError(t, err)
		assert.Equal(t, usecase.AdDetails{Ad: want}, got)
	})

	t.Run("returns the ad without nickname when the users service fails", func(t *testing.T) {
		ads := mockdao.New(t)
		ads.On("GetAdByID", ctx, domain.AdID(42)).Return(want, nil)
		users := &fakeDirectory{err: errors.New("identity service answered 503")}

		got, err := usecase.NewGetAdByIDFunc(ads, users)(ctx, 42)

		require.NoError(t, err, "a failing users service must not fail the read")
		assert.Equal(t, usecase.AdDetails{Ad: want}, got)
	})

	t.Run("does not ask the users service when the ad does not exist", func(t *testing.T) {
		ads := mockdao.New(t)
		ads.On("GetAdByID", ctx, domain.AdID(99)).Return(domain.Ad{}, adsdao.ErrNotFound)
		users := &fakeDirectory{}

		_, err := usecase.NewGetAdByIDFunc(ads, users)(ctx, 99)

		require.Error(t, err)
		assert.ErrorIs(t, err, adsdao.ErrNotFound)
		assert.Empty(t, users.asked)
	})

	t.Run("error from dao", func(t *testing.T) {
		ads := mockdao.New(t)
		dbErr := errors.New("connection reset")
		ads.On("GetAdByID", ctx, domain.AdID(1)).Return(domain.Ad{}, dbErr)

		_, err := usecase.NewGetAdByIDFunc(ads, &fakeDirectory{})(ctx, 1)

		assert.ErrorIs(t, err, dbErr)
	})
}
