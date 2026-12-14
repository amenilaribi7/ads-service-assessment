package postgres

import (
	"fmt"
	"strings"

	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
)

// likeEscaper makes "100%" match "100%", not every title starting with "100".
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// buildSearchQuery adds only the filters that are set, so each search has the shape its indexes
// serve. Values are arguments.
//
// Keyset pagination: "(created_at, id) < cursor" jumps to the page instead of discarding rows
// like OFFSET, so the cost does not grow with depth.
func buildSearchQuery(req adsdao.SearchAdsRequest) (string, []any) {
	var (
		conditions []string
		args       []any
	)

	addCondition := func(condition string, value any) {
		args = append(args, value)
		conditions = append(conditions, fmt.Sprintf(condition, len(args)))
	}

	if req.OwnerID != "" {
		addCondition("user_id = $%d::uuid", string(req.OwnerID))
	}

	if req.MinPriceCents > 0 {
		addCondition("price_cents >= $%d", req.MinPriceCents)
	}

	if req.MaxPriceCents > 0 {
		addCondition("price_cents <= $%d", req.MaxPriceCents)
	}

	if req.Title != "" {
		addCondition(`title ILIKE '%%' || $%d || '%%' ESCAPE '\'`, likeEscaper.Replace(req.Title))
	}

	if req.After != nil {
		args = append(args, req.After.CreatedAt, int64(req.After.ID))
		conditions = append(conditions, fmt.Sprintf("(created_at, id) < ($%d, $%d)", len(args)-1, len(args)))
	}

	query := "SELECT " + adColumns + " FROM ads"
	if len(conditions) > 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}

	args = append(args, req.Limit)
	query += fmt.Sprintf(" ORDER BY created_at DESC, id DESC LIMIT $%d", len(args))

	return query, args
}
