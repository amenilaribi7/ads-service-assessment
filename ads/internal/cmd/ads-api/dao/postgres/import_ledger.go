package postgres

import (
	"context"
	"encoding/json"
	"fmt"

	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

// ReserveImport claims an idempotency key for an import. An expired record of the same key is
// deleted first, so the key can be used again even if the purge has not run yet.
//
// The claim is one INSERT ... ON CONFLICT DO NOTHING on (user_id, idempotency_key): PostgreSQL
// makes the second of two racing requests wait for the first to end, so no application lock
// is needed.
func (d *DAO) ReserveImport(ctx context.Context, ownerID domain.UserID, key, fingerprint string) (adsdao.ImportReservation, error) {
	const reserve = `
		INSERT INTO ad_imports (user_id, idempotency_key, fingerprint, ad_ids)
		VALUES ($1::uuid, $2, $3, '[]'::jsonb)
		ON CONFLICT (user_id, idempotency_key) DO NOTHING`

	const dropExpired = `
		DELETE FROM ad_imports
		WHERE user_id = $1::uuid AND idempotency_key = $2 AND created_at < now() - make_interval(secs => $3)`

	if _, err := d.runner().ExecContext(ctx, dropExpired, string(ownerID), key, adsdao.ImportKeyTTL.Seconds()); err != nil {
		return adsdao.ImportReservation{}, fmt.Errorf("unable to drop the expired import key: %w", err)
	}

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

// purgeBatchSize keeps each DELETE short, so a large backlog never holds locks for long.
const purgeBatchSize = 1000

// PurgeExpiredImports deletes the expired keys batch by batch, using the index on created_at.
func (d *DAO) PurgeExpiredImports(ctx context.Context) (int64, error) {
	const query = `
		DELETE FROM ad_imports
		WHERE ctid IN (
			SELECT ctid FROM ad_imports WHERE created_at < now() - make_interval(secs => $1) LIMIT $2
		)`

	var total int64

	for {
		result, err := d.runner().ExecContext(ctx, query, adsdao.ImportKeyTTL.Seconds(), purgeBatchSize)
		if err != nil {
			return total, fmt.Errorf("unable to purge the expired import keys: %w", err)
		}

		deleted, err := result.RowsAffected()
		if err != nil {
			return total, fmt.Errorf("unable to count the purged import keys: %w", err)
		}

		total += deleted

		if deleted < purgeBatchSize {
			return total, nil
		}
	}
}
