package postgres

import (
	"context"
	"fmt"
	"time"

	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

// LockPublications takes a PostgreSQL advisory lock on a hash of the owner, released at
// commit or rollback. Two requests of one owner would otherwise both count four and insert.
func (d *DAO) LockPublications(ctx context.Context, ownerID domain.UserID) error {
	const query = `SELECT pg_advisory_xact_lock(hashtextextended('ads:publication-quota:' || $1::text, 0))`

	if _, err := d.runner().ExecContext(ctx, query, string(ownerID)); err != nil {
		return fmt.Errorf("unable to lock the publications of the owner: %w", err)
	}

	return nil
}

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
