package dao

import (
	"context"
	"time"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

// Store reads and writes ads. It is implemented both by the DAO, where every call is its own transaction, and by a Tx opened from it.
type Store interface {
	// CreateAd inserts an ad and returns its generated identifier.
	CreateAd(ctx context.Context, req CreateAdRequest) (domain.AdID, error)
	// CreateAds inserts all the ads with one statement (all or none) and returns their ids in order.
	CreateAds(ctx context.Context, reqs []CreateAdRequest) ([]domain.AdID, error)
	// GetAdByID returns a single ad, or ErrNotFound.
	GetAdByID(ctx context.Context, id domain.AdID) (domain.Ad, error)
	SearchAds(ctx context.Context, req SearchAdsRequest) ([]domain.Ad, error)
	// DeleteAd archives and removes an ad, or returns ErrNotFound.
	DeleteAd(ctx context.Context, id domain.AdID) error
}

// ImportKeyTTL is how long an idempotency key is honoured. After it, the key can be used again.
const ImportKeyTTL = 7 * 24 * time.Hour

// DAO stores and retrieves ads.
type DAO interface {
	Store
	// Begin opens a transaction. Every call made on the returned Tx is part of it, and the caller must end it with Commit or Rollback.
	Begin(ctx context.Context) (Tx, error)
	// PurgeExpiredImports deletes the idempotency keys older than ImportKeyTTL, and says how many.
	PurgeExpiredImports(ctx context.Context) (int64, error)
}

// ImportLedger remembers the bulk imports already done, so a retry is recognised. Only a Tx offers
// it: the record and the imported ads must be committed together.
type ImportLedger interface {
	// ReserveImport claims an idempotency key. If another transaction holds the same key, it waits
	// for it to end, so only one of two concurrent requests performs the import.
	ReserveImport(ctx context.Context, ownerID domain.UserID, key, fingerprint string) (ImportReservation, error)
	CompleteImport(ctx context.Context, ownerID domain.UserID, key string, adIDs []domain.AdID) error
}

type ImportReservation struct {
	Reserved bool
	// PreviousFingerprint and PreviousAdIDs describe the earlier import; set only when Reserved is false.
	PreviousFingerprint string
	PreviousAdIDs       []domain.AdID
}

// PublicationQuota supports the limit on manual publications. Transaction only: counting then
// inserting is a race unless the owner's publications are serialised.
type PublicationQuota interface {
	LockPublications(ctx context.Context, ownerID domain.UserID) error
	// CountManualAds counts the owner's manual ads in the last window (imported and deleted excluded),
	// using the database clock, which stamped created_at.
	CountManualAds(ctx context.Context, ownerID domain.UserID, window time.Duration) (ManualAdsUsage, error)
}

type ManualAdsUsage struct {
	Count                int
	OldestLeavesWindowIn time.Duration
}

type Tx interface {
	Store
	PublicationQuota
	ImportLedger
	// Commit applies every change made through the transaction.
	Commit() error
	// Rollback discards every change made through the transaction. Calling it on an already committed transaction does nothing, so `defer func() { _ = tx.Rollback() }()` is a safe guard.
	Rollback() error
}

type SearchAdsRequest struct {
	// OwnerID must be a valid UUID when set: it is compared as a uuid so the owner index is used.
	OwnerID       domain.UserID
	MinPriceCents int64
	MaxPriceCents int64
	Title         string
	After         *domain.AdCursor
	Limit         int
}

// CreateAdRequest carries the data needed to create an ad.
type CreateAdRequest struct {
	Title      string
	PriceCents int64
	PhotoURL   string
	OwnerID    domain.UserID
	// Source is required: the quota counts the manual ads only.
	Source domain.AdSource
}

// ErrNotFound is returned when no ad matches the requested identifier.
const ErrNotFound sentinelError = "ad not found"

type sentinelError string

// Error implements the error interface.
func (e sentinelError) Error() string { return string(e) }
