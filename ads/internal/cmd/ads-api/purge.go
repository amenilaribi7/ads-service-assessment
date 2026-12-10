package main

import (
	"context"
	"log/slog"
	"time"
)

// importPurgeInterval is how often the expired idempotency keys are deleted.
const importPurgeInterval = time.Hour

type importPurger interface {
	PurgeExpiredImports(ctx context.Context) (int64, error)
}

func purgeExpiredImportsEvery(ctx context.Context, purger importPurger, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		purged, err := purger.PurgeExpiredImports(ctx)

		switch {
		case err != nil && ctx.Err() == nil:
			slog.Error("unable to purge the expired import keys", "error", err)
		case purged > 0:
			slog.Info("purged the expired import keys", "count", purged)
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
