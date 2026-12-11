package usecase

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

// MaxImportedAds is the largest number of ads one import can carry. It bounds the time a transaction stays open and the size of the statement.
const MaxImportedAds = 1000

type (
	// ImportAdsFunc creates many ads for the calling user, all or none of them, and returns their identifiers in the order of the request.
	//
	// It fails with a *domain.ValidationError, domain.ErrUserNotFound, domain.ErrUserServiceUnavailable, or domain.ErrIdempotencyKeyReused.
	ImportAdsFunc func(ctx context.Context, req ImportAdsRequest) (ImportAdsResult, error)

	// ImportAdsRequest carries the ads to import. OwnerID is the authenticated user, the owner of every imported ad.
	ImportAdsRequest struct {
		OwnerID domain.UserID
		Ads     []ImportedAd
		// IdempotencyKey, when set, makes the import safe to retry: sending the same ads again with the same key creates nothing and returns the result of the first import. It is optional so that existing callers keep working; without it the import is still all or nothing, but a retry after a lost response imports the ads a second time.
		IdempotencyKey string
	}

	// ImportedAd is one ad of an import.
	ImportedAd struct {
		Title      string
		PriceCents int64
		PhotoURL   string
	}

	// ImportAdsResult is what an import produced.
	ImportAdsResult struct {
		// AdIDs are the identifiers of the ads, in the order of the request.
		AdIDs []domain.AdID
		// Replayed is true when nothing was created because the idempotency key had already served this very import: AdIDs are those of that first import.
		Replayed bool
	}

	importAds struct {
		adDAO adsdao.DAO
		users UserDirectory
	}
)

// NewImportAdsFunc returns an ImportAdsFunc backed by the given DAO and user directory.
func NewImportAdsFunc(adDAO adsdao.DAO, users UserDirectory) ImportAdsFunc {
	return importAds{adDAO: adDAO, users: users}.importAds
}

// importAds does the cheap, local checks first, then the remote one, and only then opens the transaction: nothing is waited for over the network while the transaction is open.
func (uc importAds) importAds(ctx context.Context, req ImportAdsRequest) (ImportAdsResult, error) {
	if err := validateImportedAds(req.Ads); err != nil {
		return ImportAdsResult{}, err
	}

	if len(req.Ads) == 0 {
		return ImportAdsResult{AdIDs: []domain.AdID{}}, nil
	}

	if err := verifyOwnerExists(ctx, uc.users, req.OwnerID); err != nil {
		return ImportAdsResult{}, err
	}

	var result ImportAdsResult

	err := withinTransaction(ctx, uc.adDAO, func(tx adsdao.Tx) error {
		var importErr error

		result, importErr = uc.importInTransaction(ctx, tx, req)

		return importErr
	})
	if err != nil {
		return ImportAdsResult{}, err
	}

	return result, nil
}

// importInTransaction performs the import, or recognises a retry of one that was already performed.
func (uc importAds) importInTransaction(ctx context.Context, tx adsdao.Tx, req ImportAdsRequest) (ImportAdsResult, error) {
	if req.IdempotencyKey == "" {
		return storeImportedAds(ctx, tx, req)
	}

	fingerprint := FingerprintImport(req.Ads)

	reservation, err := tx.ReserveImport(ctx, req.OwnerID, req.IdempotencyKey, fingerprint)
	if err != nil {
		return ImportAdsResult{}, fmt.Errorf("unable to reserve the idempotency key: %w", err)
	}

	if !reservation.Reserved {
		return replayImport(reservation, fingerprint)
	}

	result, err := storeImportedAds(ctx, tx, req)
	if err != nil {
		return ImportAdsResult{}, err
	}

	if err := tx.CompleteImport(ctx, req.OwnerID, req.IdempotencyKey, result.AdIDs); err != nil {
		return ImportAdsResult{}, fmt.Errorf("unable to record the import: %w", err)
	}

	return result, nil
}

// replayImport answers a retry with the result of the import that was already done. The same key with other ads is not a retry but a mistake of the caller, and is refused rather than answered with ads that are not the ones sent.
func replayImport(reservation adsdao.ImportReservation, fingerprint string) (ImportAdsResult, error) {
	if reservation.PreviousFingerprint != fingerprint {
		return ImportAdsResult{}, domain.ErrIdempotencyKeyReused
	}

	return ImportAdsResult{AdIDs: reservation.PreviousAdIDs, Replayed: true}, nil
}

// storeImportedAds inserts every ad of the import with a single statement.
func storeImportedAds(ctx context.Context, adStore adsdao.Store, req ImportAdsRequest) (ImportAdsResult, error) {
	creations := make([]adsdao.CreateAdRequest, 0, len(req.Ads))
	for _, ad := range req.Ads {
		creations = append(creations, adsdao.CreateAdRequest{
			Title:      ad.Title,
			PriceCents: ad.PriceCents,
			PhotoURL:   ad.PhotoURL,
			OwnerID:    req.OwnerID,
			Source:     domain.SourceImport, // an import is a separate process: it never counts against the quota of the owner
		})
	}

	adIDs, err := adStore.CreateAds(ctx, creations)
	if err != nil {
		return ImportAdsResult{}, fmt.Errorf("unable to import ads: %w", err)
	}

	return ImportAdsResult{AdIDs: adIDs}, nil
}

// FingerprintImport summarises the ads of an import in a short, stable hash. Two imports have the same fingerprint when they carry the same ads in the same order, which is how a retry is told from a key reused for something else.
func FingerprintImport(ads []ImportedAd) string {
	// Marshaling a slice of plain structs cannot fail, and encoding/json writes struct fields in a fixed order.
	encoded, _ := json.Marshal(ads)
	sum := sha256.Sum256(encoded)

	return hex.EncodeToString(sum[:])
}

// validateImportedAds checks the size of the import and every ad, and reports all the problems at once, each field named after the position of its ad, for example "ads[2].price_cents".
func validateImportedAds(ads []ImportedAd) error {
	if len(ads) > MaxImportedAds {
		return &domain.ValidationError{Fields: []domain.FieldError{{
			Field:   "ads",
			Message: fmt.Sprintf("must contain at most %d ads, got %d", MaxImportedAds, len(ads)),
		}}}
	}

	var invalidFields []domain.FieldError

	for position, ad := range ads {
		for _, field := range domain.FindInvalidFields(ad.PriceCents, ad.PhotoURL) {
			invalidFields = append(invalidFields, domain.FieldError{
				Field:   fmt.Sprintf("ads[%d].%s", position, field.Field),
				Message: field.Message,
			})
		}
	}

	if len(invalidFields) == 0 {
		return nil
	}

	return &domain.ValidationError{Fields: invalidFields}
}
