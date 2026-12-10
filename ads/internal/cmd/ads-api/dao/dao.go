// Package dao is how the use cases read and write ads. It only says what can be asked of the storage; how the ads are stored is the business of its implementations.
package dao

import (
	"context"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

// Store reads and writes ads. It is implemented both by the DAO, where every call is its own transaction, and by a Tx opened from it.
type Store interface {
	// CreateAd inserts an ad and returns its generated identifier.
	CreateAd(ctx context.Context, req CreateAdRequest) (domain.AdID, error)
	// CreateAds inserts several ads with a single statement, so all of them are stored or none, and returns their identifiers in the order of the requests.
	CreateAds(ctx context.Context, reqs []CreateAdRequest) ([]domain.AdID, error)
	// GetAdByID returns a single ad, or ErrNotFound.
	GetAdByID(ctx context.Context, id domain.AdID) (domain.Ad, error)
	// SearchAds returns one page of the ads matching the filters, newest first: at most req.Limit of them, starting after req.After when it is set.
	SearchAds(ctx context.Context, req SearchAdsRequest) ([]domain.Ad, error)
	// DeleteAd removes an ad and keeps a record of it in the deleted ads, or returns ErrNotFound when no ad has this identifier.
	DeleteAd(ctx context.Context, id domain.AdID) error
}

// DAO stores and retrieves ads.
type DAO interface {
	Store
	// Begin opens a transaction. Every call made on the returned Tx is part of it, and the caller must end it with Commit or Rollback.
	Begin(ctx context.Context) (Tx, error)
}

// ImportLedger remembers which bulk imports were already performed, so that a retry of an import is recognised instead of being done twice. It only makes sense inside a transaction, which is why only a Tx offers it: the record of an import and the ads it created must be committed together or not at all.
type ImportLedger interface {
	// ReserveImport claims an idempotency key for an import. When the key is new the caller owns it and must perform the import; otherwise the returned reservation says what the earlier import recorded. If another transaction is claiming the same key at that moment, the call waits for it to commit or roll back, so exactly one of two concurrent requests performs the import.
	ReserveImport(ctx context.Context, ownerID domain.UserID, key, fingerprint string) (ImportReservation, error)
	// CompleteImport records the identifiers of the ads created by the import that holds the key.
	CompleteImport(ctx context.Context, ownerID domain.UserID, key string, adIDs []domain.AdID) error
}

// ImportReservation is the outcome of claiming an idempotency key.
type ImportReservation struct {
	// Reserved is true when the key was free and now belongs to the caller.
	Reserved bool
	// PreviousFingerprint and PreviousAdIDs describe the earlier import that used the key. They are only set when Reserved is false. A record only becomes visible once its import is committed, so PreviousAdIDs is always complete.
	PreviousFingerprint string
	PreviousAdIDs       []domain.AdID
}

// Tx is a Store and an ImportLedger, scoped to an opened transaction.
type Tx interface {
	Store
	ImportLedger
	// Commit applies every change made through the transaction.
	Commit() error
	// Rollback discards every change made through the transaction. Calling it on an already committed transaction does nothing, so `defer func() { _ = tx.Rollback() }()` is a safe guard.
	Rollback() error
}

// SearchAdsRequest describes an ad search. Empty strings and zero prices mean "no filter on this field". Results are ordered from the newest ad to the oldest.
type SearchAdsRequest struct {
	// OwnerID, when set, must be a valid UUID: it is compared as a uuid, which is what lets the database use its index on the owner.
	OwnerID       domain.UserID
	MinPriceCents int64
	MaxPriceCents int64
	Title         string
	// After, when set, restricts the search to the ads that come after this position in the ordered list: it is how the next page is requested.
	After *domain.AdCursor
	// Limit is the maximum number of ads to return. It must be positive: an unbounded search is never what a caller wants.
	Limit int
}

// CreateAdRequest carries the data needed to create an ad.
type CreateAdRequest struct {
	Title      string
	PriceCents int64
	PhotoURL   string
	OwnerID    domain.UserID
}

// ErrNotFound is returned when no ad matches the requested identifier.
const ErrNotFound sentinelError = "ad not found"

type sentinelError string

// Error implements the error interface.
func (e sentinelError) Error() string { return string(e) }
