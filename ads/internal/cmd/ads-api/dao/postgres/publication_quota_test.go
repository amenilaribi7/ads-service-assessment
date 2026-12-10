package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
)

func TestLockPublications(t *testing.T) {
	ctx := context.Background()

	t.Run("takes an advisory lock on the owner, released at the end of the transaction", func(t *testing.T) {
		dao, mock := newMockDAO(t)
		mock.ExpectExec("SELECT pg_advisory_xact_lock\\(hashtextextended\\(").WithArgs("u1").WillReturnResult(sqlmock.NewResult(0, 0))

		require.NoError(t, dao.LockPublications(ctx, "u1"))
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("returns the error when the lock cannot be taken", func(t *testing.T) {
		dao, mock := newMockDAO(t)
		boom := errors.New("db down")
		mock.ExpectExec("SELECT pg_advisory_xact_lock").WillReturnError(boom)

		assert.ErrorIs(t, dao.LockPublications(ctx, "u1"), boom)
	})
}

func TestCountManualAds(t *testing.T) {
	ctx := context.Background()
	columns := []string{"count", "seconds"}

	t.Run("counts the ads of the window and says when the oldest leaves it", func(t *testing.T) {
		dao, mock := newMockDAO(t)
		mock.ExpectQuery("SELECT count\\(\\*\\)").
			WithArgs("u1", float64(24*3600)).
			WillReturnRows(sqlmock.NewRows(columns).AddRow(int64(3), 11520.0))

		got, err := dao.CountManualAds(ctx, "u1", 24*time.Hour)

		require.NoError(t, err)
		assert.Equal(t, 3, got.Count)
		assert.Equal(t, 3*time.Hour+12*time.Minute, got.OldestLeavesWindowIn)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("nothing published, nothing to wait for", func(t *testing.T) {
		dao, mock := newMockDAO(t)
		mock.ExpectQuery("SELECT count").WillReturnRows(sqlmock.NewRows(columns).AddRow(int64(0), 0.0))

		got, err := dao.CountManualAds(ctx, "u1", time.Hour)

		require.NoError(t, err)
		assert.Zero(t, got.Count)
		assert.Zero(t, got.OldestLeavesWindowIn)
	})

	t.Run("counts only the ads published by hand, in the window, of the owner", func(t *testing.T) {
		dao, mock := newMockDAO(t)
		// The statement itself carries the rules; this keeps them from being edited out by accident.
		mock.ExpectQuery("WHERE user_id = \\$1::uuid\\s+AND source = 'manual'\\s+AND created_at > now\\(\\) - make_interval").
			WillReturnRows(sqlmock.NewRows(columns).AddRow(int64(0), 0.0))

		_, err := dao.CountManualAds(ctx, "u1", time.Hour)

		require.NoError(t, err)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("returns the error when the count fails", func(t *testing.T) {
		dao, mock := newMockDAO(t)
		boom := errors.New("db down")
		mock.ExpectQuery("SELECT count").WillReturnError(boom)

		_, err := dao.CountManualAds(ctx, "u1", time.Hour)

		assert.ErrorIs(t, err, boom)
	})
}
