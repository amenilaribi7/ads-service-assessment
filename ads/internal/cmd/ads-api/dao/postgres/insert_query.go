package postgres

import (
	"fmt"
	"strings"

	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
)

const (
	columnsPerAd = 5
	// maxAdsPerInsert keeps the statement far below the 65 535 parameters PostgreSQL accepts (5 per ad). Callers cap their batches much lower: this is a safety net, not a quota.
	maxAdsPerInsert = 10_000
)

// buildInsertAdsQuery assembles one INSERT with a row per ad. A single statement is a single round trip, and it is atomic by itself. The values travel as arguments, never inside the SQL text.
func buildInsertAdsQuery(reqs []adsdao.CreateAdRequest) (string, []any) {
	var query strings.Builder

	query.WriteString("INSERT INTO ads (title, price_cents, photo_url, user_id, source) VALUES ")

	args := make([]any, 0, len(reqs)*columnsPerAd)

	for i, req := range reqs {
		if i > 0 {
			query.WriteString(", ")
		}

		first := i*columnsPerAd + 1
		fmt.Fprintf(&query, "($%d, $%d, $%d, $%d::uuid, $%d)", first, first+1, first+2, first+3, first+4)

		args = append(args, req.Title, req.PriceCents, req.PhotoURL, string(req.OwnerID), string(req.Source))
	}

	query.WriteString(" RETURNING id")

	return query.String(), args
}
