package postgres

import (
	"fmt"
	"strings"

	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
)

const (
	columnsPerAd = 5
	// maxAdsPerInsert keeps the statement under PostgreSQL's 65,535 parameters (5 per ad).
	maxAdsPerInsert = 10_000
)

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
