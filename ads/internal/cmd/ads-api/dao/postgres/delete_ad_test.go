package postgres

import (
	"context"
	"errors"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
)

// archiveStatement matches the one statement that deletes the ad and copies it to deleted_ads.
const archiveStatement = "WITH deleted AS .*DELETE FROM ads WHERE id = \\$1.*INSERT INTO deleted_ads"

func TestDeleteAd(t *testing.T) {
	ctx := context.Background()

	t.Run("deletes the ad with this id and archives it", func(t *testing.T) {
		dao, mock := newMockDAO(t)
		mock.ExpectExec(archiveStatement).
			WithArgs(int64(5)).
			WillReturnResult(sqlmock.NewResult(0, 1))

		require.NoError(t, dao.DeleteAd(ctx, 5))
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("returns ErrNotFound when no row matches", func(t *testing.T) {
		dao, mock := newMockDAO(t)
		mock.ExpectExec(archiveStatement).
			WithArgs(int64(404)).
			WillReturnResult(sqlmock.NewResult(0, 0))

		err := dao.DeleteAd(ctx, 404)

		assert.ErrorIs(t, err, adsdao.ErrNotFound)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("returns error when the statement fails", func(t *testing.T) {
		dao, mock := newMockDAO(t)
		boom := errors.New("db down")
		mock.ExpectExec(archiveStatement).WithArgs(int64(1)).WillReturnError(boom)

		err := dao.DeleteAd(ctx, 1)

		assert.ErrorIs(t, err, boom)
		assert.NotErrorIs(t, err, adsdao.ErrNotFound)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("returns error when the affected rows cannot be read", func(t *testing.T) {
		dao, mock := newMockDAO(t)
		boom := errors.New("no rows affected support")
		mock.ExpectExec(archiveStatement).
			WithArgs(int64(1)).
			WillReturnResult(sqlmock.NewErrorResult(boom))

		err := dao.DeleteAd(ctx, 1)

		assert.ErrorIs(t, err, boom)
	})
}
