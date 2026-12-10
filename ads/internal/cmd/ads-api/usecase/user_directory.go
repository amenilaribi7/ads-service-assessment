package usecase

import (
	"context"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

// UserDirectory is all the use cases know of the users service; the identity package owns the rest.
type UserDirectory interface {
	// FindNickname returns the nickname, or domain.ErrUserNotFound; any other error means no answer.
	FindNickname(ctx context.Context, id domain.UserID) (string, error)
}
