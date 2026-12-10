package identity

import (
	"context"
	"errors"
	"fmt"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/usecase"
	usersclient "github.mpi-internal.com/leboncoin/backend-hiring-assessment/users/pkg"
	usersapi "github.mpi-internal.com/leboncoin/backend-hiring-assessment/users/pkg/api"
)

var _ usecase.UserDirectory = (*Directory)(nil)

type Directory struct {
	client usersclient.UserClient
}

func NewDirectory(client usersclient.UserClient) *Directory {
	return &Directory{client: client}
}

// FindNickname maps the client's HTTP sentinel for "not found" to domain.ErrUserNotFound;
// this is the only place that knows it.
func (d *Directory) FindNickname(ctx context.Context, id domain.UserID) (string, error) {
	user, err := d.client.GetUserByID(ctx, id)

	switch {
	case err == nil:
		return user.Nickname, nil
	case errors.Is(err, usersapi.ErrNotFound):
		return "", fmt.Errorf("user %s: %w", id, domain.ErrUserNotFound)
	default:
		return "", fmt.Errorf("unable to get user %s: %w", id, err)
	}
}
