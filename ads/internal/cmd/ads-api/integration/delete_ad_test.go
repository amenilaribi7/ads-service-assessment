//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/usecase"
)

func TestADeletedAdMovesToTheArchive(t *testing.T) {
	ctx := context.Background()
	env := newEnvironment(t)
	created := publish(t, usecase.NewCreateAdFunc(env.dao, knownUsers{}, domain.DefaultPublicationQuota), env.owner, 1)[0]

	require.NoError(t, env.dao.DeleteAd(ctx, created.AdID))

	assert.Zero(t, env.countAds(t, env.owner), "the ad is no longer served")

	var (
		title    string
		deleted  time.Time
		archived int
	)

	require.NoError(t, env.db.QueryRow(`SELECT count(*) FROM deleted_ads WHERE id = $1`, int64(created.AdID)).Scan(&archived))
	assert.Equal(t, 1, archived, "its id is kept in the archive")

	require.NoError(t, env.db.QueryRow(`SELECT title, deletion_date FROM deleted_ads WHERE id = $1`, int64(created.AdID)).Scan(&title, &deleted))
	assert.Equal(t, "bike", title, "with what the ad said")
	assert.WithinDuration(t, time.Now(), deleted, time.Minute, "and when it was deleted")

	assert.ErrorIs(t, env.dao.DeleteAd(ctx, created.AdID), adsdao.ErrNotFound, "a second delete finds nothing, as before")
	require.NoError(t, env.db.QueryRow(`SELECT count(*) FROM deleted_ads WHERE id = $1`, int64(created.AdID)).Scan(&archived))
	assert.Equal(t, 1, archived, "and does not archive it twice")
}
