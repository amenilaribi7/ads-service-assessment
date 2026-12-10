package usecase

import (
	"context"
	"errors"
	"log/slog"

	"golang.org/x/sync/errgroup"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

const maxConcurrentLookups = 8

// nicknameResolver is best effort: an unresolved owner is shown without a nickname.
type nicknameResolver struct {
	users UserDirectory
}

func (r nicknameResolver) resolveNicknames(ctx context.Context, ids []domain.UserID) map[domain.UserID]string {
	distinctIDs := removeDuplicates(ids)
	nicknames := make([]string, len(distinctIDs)) // one slot per goroutine: no lock needed

	var group errgroup.Group
	group.SetLimit(maxConcurrentLookups)

	for i, id := range distinctIDs {
		group.Go(func() error {
			nicknames[i] = r.findNicknameOrNothing(ctx, id)

			return nil // a failed lookup is not a failure of the request
		})
	}

	_ = group.Wait()

	resolved := make(map[domain.UserID]string, len(distinctIDs))

	for i, id := range distinctIDs {
		if nicknames[i] != "" {
			resolved[id] = nicknames[i]
		}
	}

	return resolved
}

// findNicknameOrNothing returns "" when it cannot resolve. Unknown users and a known-down
// service are expected and not logged again; other failures are.
func (r nicknameResolver) findNicknameOrNothing(ctx context.Context, id domain.UserID) string {
	nickname, err := r.users.FindNickname(ctx, id)

	switch {
	case err == nil:
		return nickname
	case errors.Is(err, domain.ErrUserNotFound), errors.Is(err, domain.ErrUserServiceUnavailable):
		return ""
	default:
		slog.WarnContext(ctx, "unable to resolve a nickname, showing the ad without it",
			slog.String("user_id", id.String()),
			slog.Any("error", err),
		)

		return ""
	}
}

func removeDuplicates(ids []domain.UserID) []domain.UserID {
	seen := make(map[domain.UserID]struct{}, len(ids))
	distinct := make([]domain.UserID, 0, len(ids))

	for _, id := range ids {
		if _, alreadySeen := seen[id]; alreadySeen {
			continue
		}

		seen[id] = struct{}{}
		distinct = append(distinct, id)
	}

	return distinct
}
