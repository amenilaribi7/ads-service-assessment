package usecase

import (
	"context"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

// UserDirectory tells who the users are. It is the only thing the use cases know about the users service: how it is reached, cached or protected from failures is the business of the identity package.
type UserDirectory interface {
	// FindNickname returns the nickname of a user, or domain.ErrUserNotFound when the user is unknown. Any other error means the answer could not be obtained.
	FindNickname(ctx context.Context, id domain.UserID) (string, error)
}
