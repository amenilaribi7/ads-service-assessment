package usecase

import (
	"context"
	"errors"
	"fmt"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

// verifyOwnerExists enforces the rule "an ad belongs to a user who exists". It fails closed: when the users service cannot answer, the ad is not created, because publishing an ad for an owner nobody could verify is worse than asking the caller to retry.
//
// It returns domain.ErrUserNotFound for an unknown owner and domain.ErrUserServiceUnavailable when no answer could be obtained.
func verifyOwnerExists(ctx context.Context, users UserDirectory, ownerID domain.UserID) error {
	_, err := users.FindNickname(ctx, ownerID)

	switch {
	case err == nil:
		return nil
	case errors.Is(err, domain.ErrUserNotFound):
		return fmt.Errorf("owner %s: %w", ownerID, err)
	default:
		return fmt.Errorf("unable to verify owner %s: %w: %w", ownerID, domain.ErrUserServiceUnavailable, err)
	}
}
