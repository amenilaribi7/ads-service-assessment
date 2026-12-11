package postgres

import (
	"context"
	"errors"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

func TestReserveImport(t *testing.T) {
	ctx := context.Background()
	reserve := "INSERT INTO ad_imports"

	t.Run("a new key is reserved", func(t *testing.T) {
		dao, mock := newMockDAO(t)
		mock.ExpectExec(reserve).WithArgs("u1", "key-1", "fp").WillReturnResult(sqlmock.NewResult(0, 1))

		got, err := dao.ReserveImport(ctx, "u1", "key-1", "fp")

		require.NoError(t, err)
		assert.Equal(t, adsdao.ImportReservation{Reserved: true}, got)
		require.NoError(t, mock.ExpectationsWereMet(), "no need to read anything when the key was free")
	})

	t.Run("a known key returns what the earlier import recorded", func(t *testing.T) {
		dao, mock := newMockDAO(t)
		mock.ExpectExec(reserve).WithArgs("u1", "key-1", "fp").WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectQuery("SELECT fingerprint, ad_ids FROM ad_imports").
			WithArgs("u1", "key-1").
			WillReturnRows(sqlmock.NewRows([]string{"fingerprint", "ad_ids"}).AddRow("old-fp", []byte(`[10,11,12]`)))

		got, err := dao.ReserveImport(ctx, "u1", "key-1", "fp")

		require.NoError(t, err)
		assert.Equal(t, adsdao.ImportReservation{
			PreviousFingerprint: "old-fp",
			PreviousAdIDs:       []domain.AdID{10, 11, 12},
		}, got)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("returns the error when the reservation fails", func(t *testing.T) {
		dao, mock := newMockDAO(t)
		boom := errors.New("db down")
		mock.ExpectExec(reserve).WillReturnError(boom)

		_, err := dao.ReserveImport(ctx, "u1", "key-1", "fp")

		assert.ErrorIs(t, err, boom)
	})

	t.Run("returns the error when the reserved rows cannot be counted", func(t *testing.T) {
		dao, mock := newMockDAO(t)
		boom := errors.New("not supported")
		mock.ExpectExec(reserve).WillReturnResult(sqlmock.NewErrorResult(boom))

		_, err := dao.ReserveImport(ctx, "u1", "key-1", "fp")

		assert.ErrorIs(t, err, boom)
	})

	t.Run("returns the error when the recorded import cannot be read", func(t *testing.T) {
		dao, mock := newMockDAO(t)
		boom := errors.New("db down")
		mock.ExpectExec(reserve).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectQuery("SELECT fingerprint").WillReturnError(boom)

		_, err := dao.ReserveImport(ctx, "u1", "key-1", "fp")

		assert.ErrorIs(t, err, boom)
	})

	t.Run("returns the error when the recorded ids are not valid", func(t *testing.T) {
		dao, mock := newMockDAO(t)
		mock.ExpectExec(reserve).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectQuery("SELECT fingerprint").
			WillReturnRows(sqlmock.NewRows([]string{"fingerprint", "ad_ids"}).AddRow("old-fp", []byte(`not json`)))

		_, err := dao.ReserveImport(ctx, "u1", "key-1", "fp")

		require.Error(t, err)
		assert.Contains(t, err.Error(), "decode")
	})
}

func TestCompleteImport(t *testing.T) {
	ctx := context.Background()
	update := "UPDATE ad_imports SET ad_ids"

	t.Run("records the ids of the created ads", func(t *testing.T) {
		dao, mock := newMockDAO(t)
		mock.ExpectExec(update).WithArgs("u1", "key-1", "[10,11]").WillReturnResult(sqlmock.NewResult(0, 1))

		require.NoError(t, dao.CompleteImport(ctx, "u1", "key-1", []domain.AdID{10, 11}))
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("fails when the key was not reserved", func(t *testing.T) {
		dao, mock := newMockDAO(t)
		mock.ExpectExec(update).WillReturnResult(sqlmock.NewResult(0, 0))

		err := dao.CompleteImport(ctx, "u1", "key-1", []domain.AdID{10})

		require.Error(t, err)
		assert.Contains(t, err.Error(), "not reserved")
	})

	t.Run("returns the error when the update fails", func(t *testing.T) {
		dao, mock := newMockDAO(t)
		boom := errors.New("db down")
		mock.ExpectExec(update).WillReturnError(boom)

		assert.ErrorIs(t, dao.CompleteImport(ctx, "u1", "key-1", []domain.AdID{10}), boom)
	})

	t.Run("returns the error when the updated rows cannot be counted", func(t *testing.T) {
		dao, mock := newMockDAO(t)
		boom := errors.New("not supported")
		mock.ExpectExec(update).WillReturnResult(sqlmock.NewErrorResult(boom))

		assert.ErrorIs(t, dao.CompleteImport(ctx, "u1", "key-1", []domain.AdID{10}), boom)
	})
}
