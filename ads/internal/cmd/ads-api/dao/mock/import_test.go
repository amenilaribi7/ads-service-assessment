package mock_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao/mock"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

func TestMock_CreateAds(t *testing.T) {
	m := mock.New(t)
	requests := []adsdao.CreateAdRequest{{Title: "bike", OwnerID: "u1"}}
	m.On("CreateAds", ctx, requests).Return([]domain.AdID{4}, nil)

	got, err := m.CreateAds(ctx, requests)

	require.NoError(t, err)
	assert.Equal(t, []domain.AdID{4}, got)
}

func TestMock_ImportLedger(t *testing.T) {
	m := mock.New(t)
	m.On("ReserveImport", ctx, domain.UserID("u1"), "k", "fp").Return(adsdao.ImportReservation{Reserved: true}, nil)
	m.On("CompleteImport", ctx, domain.UserID("u1"), "k", []domain.AdID{4}).Return(nil)

	reservation, err := m.ReserveImport(ctx, "u1", "k", "fp")
	require.NoError(t, err)
	assert.True(t, reservation.Reserved)

	require.NoError(t, m.CompleteImport(ctx, "u1", "k", []domain.AdID{4}))
}

func TestMock_PublicationQuota(t *testing.T) {
	m := mock.New(t)
	m.On("LockPublications", ctx, domain.UserID("u1")).Return(nil)
	m.On("CountManualAds", ctx, domain.UserID("u1"), time.Hour).Return(adsdao.ManualAdsUsage{Count: 2}, nil)

	require.NoError(t, m.LockPublications(ctx, "u1"))

	usage, err := m.CountManualAds(ctx, "u1", time.Hour)
	require.NoError(t, err)
	assert.Equal(t, 2, usage.Count)
}
