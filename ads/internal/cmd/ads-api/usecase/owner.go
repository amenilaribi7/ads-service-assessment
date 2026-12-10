package usecase

import (
	"context"
	"errors"
	"fmt"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

// verifyOwnerExists fails closed: an owner nobody could verify is worse than a retry.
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
