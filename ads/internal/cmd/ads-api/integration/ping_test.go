//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// The readiness of the service is the answer of the database to this call.
func TestThePoolReachesTheDatabase(t *testing.T) {
	env := newEnvironment(t)

	require.NoError(t, env.dao.Ping(context.Background()))
}
