package usecase

import (
	"context"
	"log/slog"

	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
)

// withinTransaction commits if work succeeds and rolls back if it fails.
//
// Keep network calls out of work: they would hold locks and a connection open.
func withinTransaction(ctx context.Context, adDAO adsdao.DAO, work func(tx adsdao.Tx) error) error {
	tx, err := adDAO.Begin(ctx)
	if err != nil {
		return err
	}

	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil {
			slog.WarnContext(ctx, "unable to roll back the transaction", slog.Any("error", rollbackErr))
		}
	}()

	if err := work(tx); err != nil {
		return err
	}

	return tx.Commit()
}
