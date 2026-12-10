package domain_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

func TestMeasure(t *testing.T) {
	quota := domain.DefaultPublicationQuota

	t.Run("counts the places left", func(t *testing.T) {
		assert.Equal(t, domain.QuotaStatus{Limit: 5, Remaining: 5, Window: 24 * time.Hour}, quota.Measure(0, 0))
		assert.Equal(t, domain.QuotaStatus{Limit: 5, Remaining: 3, Window: 24 * time.Hour, ResetsIn: time.Hour}, quota.Measure(2, time.Hour))
		assert.Zero(t, quota.Measure(5, time.Hour).Remaining)
	})

	t.Run("never goes below zero", func(t *testing.T) {
		assert.Zero(t, quota.Measure(12, time.Hour).Remaining)
	})

	t.Run("follows the quota it is asked on, not a fixed rule", func(t *testing.T) {
		small := domain.PublicationQuota{Limit: 2, Window: time.Hour}

		assert.Equal(t, domain.QuotaStatus{Limit: 2, Remaining: 1, Window: time.Hour, ResetsIn: 10 * time.Minute}, small.Measure(1, 10*time.Minute))
		assert.Zero(t, small.Measure(2, time.Minute).Remaining)
	})
}

func TestAdmit(t *testing.T) {
	quota := domain.DefaultPublicationQuota

	t.Run("admits the first ad, which will be the first to leave the window", func(t *testing.T) {
		status, err := quota.Admit(0, 0)

		require.NoError(t, err)
		assert.Equal(t, domain.QuotaStatus{Limit: 5, Remaining: 4, Window: 24 * time.Hour, ResetsIn: 24 * time.Hour}, status)
	})

	t.Run("admits an ad while there is a place, and keeps the time at which the oldest leaves", func(t *testing.T) {
		status, err := quota.Admit(2, 3*time.Hour+12*time.Minute)

		require.NoError(t, err)
		assert.Equal(t, domain.QuotaStatus{Limit: 5, Remaining: 2, Window: 24 * time.Hour, ResetsIn: 3*time.Hour + 12*time.Minute}, status)
	})

	t.Run("the last place is admitted and leaves none", func(t *testing.T) {
		status, err := quota.Admit(4, time.Hour)

		require.NoError(t, err)
		assert.Zero(t, status.Remaining)
	})

	t.Run("refuses at the limit, saying where the user stands and when a place frees up", func(t *testing.T) {
		_, err := quota.Admit(5, 3*time.Hour+12*time.Minute)

		require.ErrorIs(t, err, domain.ErrQuotaExceeded)

		var exceeded *domain.QuotaExceededError
		require.ErrorAs(t, err, &exceeded)
		assert.Equal(t, domain.QuotaStatus{Limit: 5, Remaining: 0, Window: 24 * time.Hour, ResetsIn: 3*time.Hour + 12*time.Minute}, exceeded.Status)
	})

	t.Run("a user above the limit stays refused", func(t *testing.T) {
		_, err := quota.Admit(9, time.Minute)

		assert.ErrorIs(t, err, domain.ErrQuotaExceeded)
	})

	t.Run("decides with the quota it is given", func(t *testing.T) {
		small := domain.PublicationQuota{Limit: 2, Window: time.Hour}

		status, err := small.Admit(1, 20*time.Minute)
		require.NoError(t, err)
		assert.Equal(t, domain.QuotaStatus{Limit: 2, Remaining: 0, Window: time.Hour, ResetsIn: 20 * time.Minute}, status)

		_, err = small.Admit(2, 20*time.Minute)
		assert.ErrorIs(t, err, domain.ErrQuotaExceeded)
	})
}

func TestDefaultPublicationQuota(t *testing.T) {
	assert.Equal(t, domain.PublicationQuota{Limit: 5, Window: 24 * time.Hour}, domain.DefaultPublicationQuota, "five ads in a rolling day, unless a deployment chooses otherwise")
}

func TestQuotaExceededError(t *testing.T) {
	err := &domain.QuotaExceededError{Status: domain.DefaultPublicationQuota.Measure(5, 90*time.Minute)}

	t.Run("matches ErrQuotaExceeded", func(t *testing.T) {
		assert.ErrorIs(t, err, domain.ErrQuotaExceeded)
		assert.NotErrorIs(t, err, domain.ErrForbidden)
	})

	t.Run("says what the limit is and when a place frees up", func(t *testing.T) {
		assert.Contains(t, err.Error(), "5 ads per 24h0m0s")
		assert.Contains(t, err.Error(), "1h30m0s")
	})

	t.Run("says the window of the quota that refused", func(t *testing.T) {
		small := &domain.QuotaExceededError{Status: domain.PublicationQuota{Limit: 2, Window: time.Hour}.Measure(2, time.Minute)}

		assert.Contains(t, small.Error(), "2 ads per 1h0m0s")
	})
}
