// Package postgres stores the ads in PostgreSQL. It implements the interfaces of the dao package and owns the SQL, the migrations and the connection pool.
package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" driver of database/sql
	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

const adColumns = `id, title, price_cents, photo_url, user_id::text, created_at`

// DAO is a PostgreSQL-backed ad store.
type DAO struct {
	db *sql.DB
	// tx is set when the DAO is scoped to a transaction opened by Begin.
	tx *sql.Tx
}

// queryRunner is the subset of *sql.DB and *sql.Tx the queries need.
type queryRunner interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Config describes the database and its connection pool.
type Config struct {
	// URL is the PostgreSQL connection string.
	URL string
	// MaxOpenConns bounds the connections to the database, busy and idle. It is what protects the database from a burst of traffic: requests beyond it wait for a connection.
	MaxOpenConns int
	// MaxIdleConns is the number of connections kept open when nothing needs them. It cannot exceed MaxOpenConns.
	MaxIdleConns int
	// ConnMaxLifetime is how long a connection is reused before being replaced, which spreads the load again after a database failover.
	ConnMaxLifetime time.Duration
}

// DefaultConfig returns the pool settings used when a service does not choose its own.
func DefaultConfig(url string) Config {
	return Config{URL: url, MaxOpenConns: 10, MaxIdleConns: 5, ConnMaxLifetime: time.Hour}
}

// New opens a connection pool and checks that the database is reachable. The caller is responsible for calling Close.
func New(ctx context.Context, cfg Config) (*DAO, error) {
	if cfg.MaxOpenConns <= 0 || cfg.MaxIdleConns < 0 || cfg.MaxIdleConns > cfg.MaxOpenConns {
		return nil, fmt.Errorf("unable to configure the pool: %d open and %d idle connections are not a valid combination", cfg.MaxOpenConns, cfg.MaxIdleConns)
	}

	db, err := sql.Open("pgx", cfg.URL)
	if err != nil {
		return nil, fmt.Errorf("unable to open database: %w", err)
	}

	db.SetMaxOpenConns(cfg.MaxOpenConns)
	db.SetMaxIdleConns(cfg.MaxIdleConns)
	db.SetConnMaxLifetime(cfg.ConnMaxLifetime)

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()

		return nil, fmt.Errorf("unable to reach database: %w", err)
	}

	return &DAO{db: db}, nil
}

// Ping checks that the database answers. It is what the readiness of the service reports.
func (d *DAO) Ping(ctx context.Context) error {
	if err := d.db.PingContext(ctx); err != nil {
		return fmt.Errorf("unable to reach database: %w", err)
	}

	return nil
}

// Close releases the connection pool.
func (d *DAO) Close() error {
	if err := d.db.Close(); err != nil {
		return fmt.Errorf("unable to close database: %w", err)
	}

	return nil
}

// runner returns the transaction the DAO is scoped to, or the connection pool.
func (d *DAO) runner() queryRunner {
	if d.tx != nil {
		return d.tx
	}

	return d.db
}

// Begin opens a transaction. Every call made on the returned Tx is part of it, and the caller must end it with Commit or Rollback.
func (d *DAO) Begin(ctx context.Context) (adsdao.Tx, error) {
	if d.tx != nil {
		return nil, errors.New("unable to open a nested transaction")
	}

	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("unable to begin transaction: %w", err)
	}

	return &DAO{db: d.db, tx: tx}, nil
}

// Commit applies every change made through the transaction.
func (d *DAO) Commit() error {
	if d.tx == nil {
		return errors.New("unable to commit outside a transaction")
	}

	if err := d.tx.Commit(); err != nil {
		return fmt.Errorf("unable to commit transaction: %w", err)
	}

	return nil
}

// Rollback discards every change made through the transaction. Calling it on an already committed transaction does nothing, so `defer func() { _ = tx.Rollback() }()` is a safe guard.
func (d *DAO) Rollback() error {
	if d.tx == nil {
		return errors.New("unable to roll back outside a transaction")
	}

	if err := d.tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		return fmt.Errorf("unable to roll back transaction: %w", err)
	}

	return nil
}

// SearchAds returns the ads matching the filters, newest first, at most req.Limit of them.
func (d *DAO) SearchAds(ctx context.Context, req adsdao.SearchAdsRequest) ([]domain.Ad, error) {
	if req.Limit <= 0 {
		return nil, fmt.Errorf("unable to search ads: limit must be positive, got %d", req.Limit)
	}

	query, args := buildSearchQuery(req)

	rows, err := d.runner().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("unable to search ads: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var ads []domain.Ad
	for rows.Next() {
		var ad domain.Ad
		if err := rows.Scan(&ad.ID, &ad.Title, &ad.Price, &ad.PhotoURL, &ad.UserID, &ad.CreatedAt); err != nil {
			return nil, fmt.Errorf("unable to scan ad: %w", err)
		}

		ads = append(ads, ad)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("unable to read ads: %w", err)
	}

	return ads, nil
}

// GetAdByID returns a single ad, or dao.ErrNotFound.
func (d *DAO) GetAdByID(ctx context.Context, id domain.AdID) (domain.Ad, error) {
	const query = `SELECT ` + adColumns + ` FROM ads WHERE id = $1`

	ad, err := scanAd(d.runner().QueryRowContext(ctx, query, int64(id)))
	if err != nil {
		return domain.Ad{}, fmt.Errorf("unable to get ad: %w", err)
	}

	return ad, nil
}

// CreateAd inserts an ad and returns its generated identifier.
func (d *DAO) CreateAd(ctx context.Context, req adsdao.CreateAdRequest) (domain.AdID, error) {
	const query = `
		INSERT INTO ads (title, price_cents, photo_url, user_id, source)
		VALUES ($1, $2, $3, $4::uuid, $5)
		RETURNING id`

	var id domain.AdID
	err := d.runner().QueryRowContext(ctx, query, req.Title, req.PriceCents, req.PhotoURL, string(req.OwnerID), string(req.Source)).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("unable to create ad: %w", err)
	}

	return id, nil
}

// CreateAds inserts several ads with a single statement and returns their identifiers in the order of the requests.
//
// The identifiers come from a sequence that hands out its values to the rows in the order they are listed, so sorting the returned identifiers puts them back in the order of the requests whatever order PostgreSQL returns the rows in. The integration test checks this against a real database.
func (d *DAO) CreateAds(ctx context.Context, reqs []adsdao.CreateAdRequest) ([]domain.AdID, error) {
	if len(reqs) == 0 {
		return []domain.AdID{}, nil
	}

	if len(reqs) > maxAdsPerInsert {
		return nil, fmt.Errorf("unable to create ads: %d ads in one statement, the maximum is %d", len(reqs), maxAdsPerInsert)
	}

	query, args := buildInsertAdsQuery(reqs)

	rows, err := d.runner().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("unable to create ads: %w", err)
	}
	defer func() { _ = rows.Close() }()

	adIDs := make([]domain.AdID, 0, len(reqs))

	for rows.Next() {
		var adID domain.AdID
		if err := rows.Scan(&adID); err != nil {
			return nil, fmt.Errorf("unable to read a created ad id: %w", err)
		}

		adIDs = append(adIDs, adID)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("unable to read the created ad ids: %w", err)
	}

	if len(adIDs) != len(reqs) {
		return nil, fmt.Errorf("unable to create ads: %d ads requested, %d created", len(reqs), len(adIDs))
	}

	slices.Sort(adIDs)

	return adIDs, nil
}

// DeleteAd removes an ad from ads and keeps a copy of it, with the date of its deletion, in deleted_ads. Both happen in one statement, so an ad is never lost without its record. It returns dao.ErrNotFound when no row has this identifier.
func (d *DAO) DeleteAd(ctx context.Context, id domain.AdID) error {
	const query = `
		WITH deleted AS (
			DELETE FROM ads WHERE id = $1
			RETURNING id, title, price_cents, photo_url, user_id, created_at, source
		)
		INSERT INTO deleted_ads (id, title, price_cents, photo_url, user_id, created_at, source)
		SELECT id, title, price_cents, photo_url, user_id, created_at, source FROM deleted`

	result, err := d.runner().ExecContext(ctx, query, int64(id))
	if err != nil {
		return fmt.Errorf("unable to delete ad: %w", err)
	}

	deleted, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("unable to count deleted ads: %w", err)
	}

	if deleted == 0 {
		return fmt.Errorf("unable to delete ad: %w", adsdao.ErrNotFound)
	}

	return nil
}

func scanAd(row *sql.Row) (domain.Ad, error) {
	var ad domain.Ad
	if err := row.Scan(&ad.ID, &ad.Title, &ad.Price, &ad.PhotoURL, &ad.UserID, &ad.CreatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Ad{}, adsdao.ErrNotFound
		}

		return domain.Ad{}, err
	}

	return ad, nil
}
