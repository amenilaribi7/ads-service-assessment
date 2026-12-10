package postgres

import (
	"fmt"
	"strings"

	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
)

// likeEscaper neutralises the characters that mean something in a LIKE pattern, so that a search for "100%" finds "100%" and not every title starting with "100".
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// buildSearchQuery assembles the SELECT of an ad search. Only the filters that are set become conditions, so every search has exactly the shape its indexes can serve. All values travel as query arguments, never inside the SQL text.
//
// The page boundary uses keyset pagination: "(created_at, id) < cursor" jumps straight to the position after the previous page instead of counting and discarding rows like OFFSET does, so the cost of a page does not grow with its depth.
func buildSearchQuery(req adsdao.SearchAdsRequest) (string, []any) {
	var (
		conditions []string
		args       []any
	)

	// addCondition appends a condition whose single placeholder is replaced by the number of the argument added with it.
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
