package mock_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao/mock"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

func TestMock_DeleteAd(t *testing.T) {
	t.Run("returns nil", func(t *testing.T) {
		m := mock.New(t)
		m.On("DeleteAd", ctx, domain.AdID(3)).Return(nil)

		require.NoError(t, m.DeleteAd(ctx, 3))
	})

	t.Run("returns ErrNotFound", func(t *testing.T) {
		m := mock.New(t)
		m.On("DeleteAd", ctx, domain.AdID(99)).Return(adsdao.ErrNotFound)

		assert.ErrorIs(t, m.DeleteAd(ctx, 99), adsdao.ErrNotFound)
	})
}
