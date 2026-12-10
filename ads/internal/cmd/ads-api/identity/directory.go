// Package identity connects the ads service to the users service. It is an adapter: it implements usecase.UserDirectory on top of the client provided by the users team (users/pkg), translates its errors into the vocabulary of the ads domain, and adds a cache.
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

// Directory resolves users through the provided users client.
type Directory struct {
	client usersclient.UserClient
}

// NewDirectory returns a Directory calling the users service through client.
func NewDirectory(client usersclient.UserClient) *Directory {
	return &Directory{client: client}
}

// FindNickname returns the nickname of a user. The UserClient interface cannot express "user not found": a caller learns it by recognising the sentinel of the HTTP implementation. This is the only place that knows it, and it turns it into domain.ErrUserNotFound.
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
