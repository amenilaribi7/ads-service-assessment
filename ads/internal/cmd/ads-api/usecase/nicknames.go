package usecase

import (
	"context"
	"errors"
	"log/slog"

	"golang.org/x/sync/errgroup"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

// maxConcurrentLookups bounds how many owners are resolved at the same time for one request.
const maxConcurrentLookups = 8

// nicknameResolver finds the nicknames to display next to ads. A nickname is a complement of an ad, never part of it, so resolving is best effort: an owner that cannot be resolved is simply absent from the result and the ad is shown without a nickname.
type nicknameResolver struct {
	users UserDirectory
}

// resolveNicknames returns the nickname of each distinct user in ids that could be resolved. Users are looked up concurrently, each only once however many ads they own.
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

// findNicknameOrNothing returns the nickname of a user, or an empty string when it cannot be resolved. An unknown user is an expected situation, and a users service known to be down was already reported when the failure started; any other failure is logged.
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

// removeDuplicates returns ids without repetitions, in order of first appearance.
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
