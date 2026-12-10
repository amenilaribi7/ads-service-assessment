package postgres

import (
	"context"
	"encoding/json"
	"fmt"

	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

// ReserveImport claims an idempotency key for an import.
//
// The claim is a single INSERT ... ON CONFLICT DO NOTHING on the primary key (user_id, idempotency_key). Two requests racing for the same key are serialised by PostgreSQL itself: the second INSERT waits until the first transaction commits or rolls back. If the first commits, the second sees the conflict and reads the recorded import; if it rolls back, the second one gets the key. No lock is needed in the application.
func (d *DAO) ReserveImport(ctx context.Context, ownerID domain.UserID, key, fingerprint string) (adsdao.ImportReservation, error) {
	const reserve = `
		INSERT INTO ad_imports (user_id, idempotency_key, fingerprint, ad_ids)
		VALUES ($1::uuid, $2, $3, '[]'::jsonb)
		ON CONFLICT (user_id, idempotency_key) DO NOTHING`

	result, err := d.runner().ExecContext(ctx, reserve, string(ownerID), key, fingerprint)
	if err != nil {
		return adsdao.ImportReservation{}, fmt.Errorf("unable to reserve the import key: %w", err)
	}

	claimed, err := result.RowsAffected()
	if err != nil {
		return adsdao.ImportReservation{}, fmt.Errorf("unable to count the reserved import keys: %w", err)
	}

	if claimed == 1 {
		return adsdao.ImportReservation{Reserved: true}, nil
	}

	return d.findRecordedImport(ctx, ownerID, key)
}

// findRecordedImport reads what an earlier import recorded under a key.
func (d *DAO) findRecordedImport(ctx context.Context, ownerID domain.UserID, key string) (adsdao.ImportReservation, error) {
	const query = `SELECT fingerprint, ad_ids FROM ad_imports WHERE user_id = $1::uuid AND idempotency_key = $2`

	var (
		fingerprint string
		adIDsJSON   []byte
	)

	if err := d.runner().QueryRowContext(ctx, query, string(ownerID), key).Scan(&fingerprint, &adIDsJSON); err != nil {
		return adsdao.ImportReservation{}, fmt.Errorf("unable to read the recorded import: %w", err)
	}

	var rawAdIDs []int64
	if err := json.Unmarshal(adIDsJSON, &rawAdIDs); err != nil {
		return adsdao.ImportReservation{}, fmt.Errorf("unable to decode the recorded ad ids: %w", err)
	}

	adIDs := make([]domain.AdID, 0, len(rawAdIDs))
	for _, rawAdID := range rawAdIDs {
		adIDs = append(adIDs, domain.AdID(rawAdID))
	}

	return adsdao.ImportReservation{PreviousFingerprint: fingerprint, PreviousAdIDs: adIDs}, nil
}

// CompleteImport records the identifiers of the ads created by the import that holds the key.
func (d *DAO) CompleteImport(ctx context.Context, ownerID domain.UserID, key string, adIDs []domain.AdID) error {
	const query = `UPDATE ad_imports SET ad_ids = $3::jsonb WHERE user_id = $1::uuid AND idempotency_key = $2`

	adIDsJSON, err := json.Marshal(adIDs)
	if err != nil {
		return fmt.Errorf("unable to encode the ad ids: %w", err)
	}

	result, err := d.runner().ExecContext(ctx, query, string(ownerID), key, string(adIDsJSON))
	if err != nil {
		return fmt.Errorf("unable to complete the import: %w", err)
	}

	updated, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("unable to count the completed imports: %w", err)
	}

	if updated != 1 {
		return fmt.Errorf("unable to complete the import: key %q was not reserved by this transaction", key)
	}

	return nil
}
