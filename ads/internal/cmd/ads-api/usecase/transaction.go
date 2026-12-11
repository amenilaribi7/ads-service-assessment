package usecase

import (
	"context"
	"log/slog"

	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
)

// withinTransaction runs work inside one database transaction: the transaction is committed if work succeeds and rolled back if it fails, so a use case never has to remember to end it. Whatever work stores is stored entirely or not at all.
//
// Keep calls to other services out of work: a transaction held open while waiting for the network keeps its locks and a pooled connection for as long as the remote call lasts.
func withinTransaction(ctx context.Context, adDAO adsdao.DAO, work func(tx adsdao.Tx) error) error {
	tx, err := adDAO.Begin(ctx)
	if err != nil {
		return err
	}

	// Rolling back a transaction that was committed does nothing, so this is safe on every path.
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
