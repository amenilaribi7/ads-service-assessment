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

const MaxImportedAds = 1000

type (
	// ImportAdsFunc creates many ads for the caller, all or none, and returns their ids in order.
	ImportAdsFunc func(ctx context.Context, req ImportAdsRequest) (ImportAdsResult, error)

	ImportAdsRequest struct {
		OwnerID domain.UserID
		Ads     []ImportedAd
		// IdempotencyKey, when set, makes a retry a no-op returning the first result. Optional so
		// existing callers keep working.
		IdempotencyKey string
	}

	ImportedAd struct {
		Title      string
		PriceCents int64
		PhotoURL   string
	}

	ImportAdsResult struct {
		AdIDs    []domain.AdID
		Replayed bool
	}

	importAds struct {
		adDAO adsdao.DAO
		users UserDirectory
	}
)

func NewImportAdsFunc(adDAO adsdao.DAO, users UserDirectory) ImportAdsFunc {
	return importAds{adDAO: adDAO, users: users}.importAds
}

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

// replayImport answers a retry; the same key with other ads is the caller's mistake and is refused.
func replayImport(reservation adsdao.ImportReservation, fingerprint string) (ImportAdsResult, error) {
	if reservation.PreviousFingerprint != fingerprint {
		return ImportAdsResult{}, domain.ErrIdempotencyKeyReused
	}

	return ImportAdsResult{AdIDs: reservation.PreviousAdIDs, Replayed: true}, nil
}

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

func FingerprintImport(ads []ImportedAd) string {
	// Marshaling a slice of plain structs cannot fail, and encoding/json writes struct fields in a fixed order.
	encoded, _ := json.Marshal(ads)
	sum := sha256.Sum256(encoded)

	return hex.EncodeToString(sum[:])
}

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
