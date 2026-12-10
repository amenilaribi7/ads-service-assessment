package identity_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/identity"
	usersclient "github.mpi-internal.com/leboncoin/backend-hiring-assessment/users/pkg"
	usersapi "github.mpi-internal.com/leboncoin/backend-hiring-assessment/users/pkg/api"
	mockusers "github.mpi-internal.com/leboncoin/backend-hiring-assessment/users/pkg/mock"
)

func TestDirectoryNickname(t *testing.T) {
	ctx := context.Background()

	t.Run("returns the nickname given by the users client", func(t *testing.T) {
		client := mockusers.New(t)
		client.On("GetUserByID", ctx, domain.UserID("u1")).
			Return(usersclient.User{UserID: "u1", Nickname: "alice"}, nil)

		got, err := identity.NewDirectory(client).FindNickname(ctx, "u1")

		require.NoError(t, err)
		assert.Equal(t, "alice", got)
	})

	t.Run("translates the client's not found into the domain error", func(t *testing.T) {
		client := mockusers.New(t)
		client.On("GetUserByID", ctx, domain.UserID("u1")).
			Return(usersclient.User{}, fmt.Errorf("wrapped: %w", usersapi.ErrNotFound))

		_, err := identity.NewDirectory(client).FindNickname(ctx, "u1")

		assert.ErrorIs(t, err, domain.ErrUserNotFound)
	})

	t.Run("keeps other errors distinguishable from not found", func(t *testing.T) {
		client := mockusers.New(t)
		boom := errors.New("identity service answered 503")
		client.On("GetUserByID", ctx, domain.UserID("u1")).Return(usersclient.User{}, boom)

		_, err := identity.NewDirectory(client).FindNickname(ctx, "u1")

		assert.ErrorIs(t, err, boom)
		assert.NotErrorIs(t, err, domain.ErrUserNotFound)
	})
}
