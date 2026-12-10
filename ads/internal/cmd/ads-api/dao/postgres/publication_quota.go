package postgres

import (
	"context"
	"fmt"
	"time"

	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

// LockPublications makes the publications of one owner wait for each other until the end of the transaction, with a PostgreSQL advisory lock taken on a hash of the owner.
//
// Two requests of the same owner that both count four ads and then both insert would leave the owner with six. With the lock, the second request waits for the first to commit, then counts five. Only that owner's requests wait; the lock is released at commit or rollback, so it cannot be left behind. Two owners whose hashes collide would share a lock, which only makes them wait for each other a few milliseconds.
func (d *DAO) LockPublications(ctx context.Context, ownerID domain.UserID) error {
	const query = `SELECT pg_advisory_xact_lock(hashtextextended('ads:publication-quota:' || $1::text, 0))`

	if _, err := d.runner().ExecContext(ctx, query, string(ownerID)); err != nil {
		return fmt.Errorf("unable to lock the publications of the owner: %w", err)
	}

	return nil
}

// CountManualAds counts the ads the owner published by hand in the last window, and says when the oldest one leaves the window, in one statement. The partial index on manual ads makes it read only those few entries.
func (d *DAO) CountManualAds(ctx context.Context, ownerID domain.UserID, window time.Duration) (adsdao.ManualAdsUsage, error) {
	const query = `
		SELECT count(*),
		       COALESCE(CEIL(EXTRACT(EPOCH FROM (min(created_at) + make_interval(secs => $2) - now()))), 0)
		FROM ads
		WHERE user_id = $1::uuid
		  AND source = 'manual'
		  AND created_at > now() - make_interval(secs => $2)`

	var (
		count         int
		secondsToFree float64
	)

	if err := d.runner().QueryRowContext(ctx, query, string(ownerID), window.Seconds()).Scan(&count, &secondsToFree); err != nil {
		return adsdao.ManualAdsUsage{}, fmt.Errorf("unable to count the ads published by hand: %w", err)
	}

	return adsdao.ManualAdsUsage{
		Count:                count,
		OldestLeavesWindowIn: time.Duration(secondsToFree * float64(time.Second)),
	}, nil
}
