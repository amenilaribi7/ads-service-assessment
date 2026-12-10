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

func adRequest(title string, priceCents int64) adsdao.CreateAdRequest {
	return adsdao.CreateAdRequest{Title: title, PriceCents: priceCents, PhotoURL: "https://example.com/" + title + ".jpg", OwnerID: "u1", Source: domain.SourceImport}
}

func TestBuildInsertAdsQuery(t *testing.T) {
	t.Run("one row per ad, with numbered placeholders and the values as arguments", func(t *testing.T) {
		query, args := buildInsertAdsQuery([]adsdao.CreateAdRequest{adRequest("bike", 100), adRequest("scooter", 200)})

		assert.Equal(t,
			"INSERT INTO ads (title, price_cents, photo_url, user_id, source) VALUES ($1, $2, $3, $4::uuid, $5), ($6, $7, $8, $9::uuid, $10) RETURNING id",
			query)
		assert.Equal(t, []any{
			"bike", int64(100), "https://example.com/bike.jpg", "u1", "import",
			"scooter", int64(200), "https://example.com/scooter.jpg", "u1", "import",
		}, args)
	})

	t.Run("a title cannot inject SQL: it only ever travels as an argument", func(t *testing.T) {
		query, args := buildInsertAdsQuery([]adsdao.CreateAdRequest{adRequest("x'); DROP TABLE ads; --", 1)})

		assert.NotContains(t, query, "DROP")
		assert.Equal(t, "x'); DROP TABLE ads; --", args[0])
	})
}

func TestCreateAds(t *testing.T) {
	ctx := context.Background()
	requests := []adsdao.CreateAdRequest{adRequest("bike", 100), adRequest("scooter", 200), adRequest("car", 300)}

	t.Run("inserts every ad with one statement and returns the identifiers in order", func(t *testing.T) {
		dao, mock := newMockDAO(t)
		// PostgreSQL may return the rows in any order: the identifiers still come back sorted.
		mock.ExpectQuery("INSERT INTO ads").
			WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(12)).AddRow(int64(10)).AddRow(int64(11)))

		got, err := dao.CreateAds(ctx, requests)

		require.NoError(t, err)
		assert.Equal(t, []domain.AdID{10, 11, 12}, got)
		require.NoError(t, mock.ExpectationsWereMet(), "a single statement was enough")
	})

	t.Run("does nothing for an empty list", func(t *testing.T) {
		dao, mock := newMockDAO(t) // no expectation: any statement fails the test

		got, err := dao.CreateAds(ctx, nil)

		require.NoError(t, err)
		assert.NotNil(t, got)
		assert.Empty(t, got)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("refuses a statement larger than PostgreSQL can take", func(t *testing.T) {
		dao, mock := newMockDAO(t)

		_, err := dao.CreateAds(ctx, make([]adsdao.CreateAdRequest, maxAdsPerInsert+1))

		require.Error(t, err)
		assert.Contains(t, err.Error(), "maximum")
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("returns the error when the statement fails", func(t *testing.T) {
		dao, mock := newMockDAO(t)
		boom := errors.New("db down")
		mock.ExpectQuery("INSERT INTO ads").WillReturnError(boom)

		_, err := dao.CreateAds(ctx, requests)

		assert.ErrorIs(t, err, boom)
	})

	t.Run("refuses a result that does not have one identifier per ad", func(t *testing.T) {
		dao, mock := newMockDAO(t)
		mock.ExpectQuery("INSERT INTO ads").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(10)))

		_, err := dao.CreateAds(ctx, requests)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "3 ads requested, 1 created")
	})

	t.Run("returns the error when an identifier cannot be read", func(t *testing.T) {
		dao, mock := newMockDAO(t)
		mock.ExpectQuery("INSERT INTO ads").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("not a number"))

		_, err := dao.CreateAds(ctx, requests[:1])

		assert.Error(t, err)
	})

	t.Run("returns the error when reading the rows fails midway", func(t *testing.T) {
		dao, mock := newMockDAO(t)
		boom := errors.New("connection lost")
		mock.ExpectQuery("INSERT INTO ads").
			WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(10)).AddRow(int64(11)).RowError(1, boom))

		_, err := dao.CreateAds(ctx, requests[:2])

		assert.ErrorIs(t, err, boom)
	})
}
