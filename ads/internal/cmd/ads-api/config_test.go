package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

// environment is a getenv backed by a map.
func environment(values map[string]string) func(string) string {
	return func(name string) string { return values[name] }
}

func TestLoadConfig(t *testing.T) {
	t.Run("an empty environment gives the defaults", func(t *testing.T) {
		cfg, err := loadConfig(environment(nil))

		require.NoError(t, err)
		assert.Equal(t, ":8080", cfg.HTTPAddr)
		assert.Zero(t, cfg.ShutdownDelay)
		assert.Equal(t, "postgres://ads:ads@localhost:5432/ads?sslmode=disable", cfg.Database.URL)
		assert.Equal(t, 10, cfg.Database.MaxOpenConns)
		assert.Equal(t, 5, cfg.Database.MaxIdleConns)
		assert.Equal(t, "http://localhost:8081", cfg.IdentityURL)
		assert.Equal(t, 500*time.Millisecond, cfg.IdentityTimeout)
		assert.Equal(t, time.Minute, cfg.IdentityCacheTTL)
		assert.Equal(t, domain.DefaultPublicationQuota, cfg.PublicationQuota, "five ads in a rolling 24 hours")
	})

	t.Run("every setting can be chosen", func(t *testing.T) {
		cfg, err := loadConfig(environment(map[string]string{
			"HTTP_ADDR":          ":9090",
			"SHUTDOWN_DELAY":     "5s",
			"DATABASE_URL":       "postgres://u:p@db:5432/x",
			"DB_MAX_OPEN_CONNS":  "40",
			"IDENTITY_URL":       "https://users.internal",
			"IDENTITY_TIMEOUT":   "250ms",
			"IDENTITY_CACHE_TTL": "5m",

			"PUBLICATION_QUOTA_LIMIT":  "20",
			"PUBLICATION_QUOTA_WINDOW": "168h",
		}))

		require.NoError(t, err)
		assert.Equal(t, ":9090", cfg.HTTPAddr)
		assert.Equal(t, 5*time.Second, cfg.ShutdownDelay)
		assert.Equal(t, "postgres://u:p@db:5432/x", cfg.Database.URL)
		assert.Equal(t, 40, cfg.Database.MaxOpenConns)
		assert.Equal(t, "https://users.internal", cfg.IdentityURL)
		assert.Equal(t, 250*time.Millisecond, cfg.IdentityTimeout)
		assert.Equal(t, 5*time.Minute, cfg.IdentityCacheTTL)
		assert.Equal(t, domain.PublicationQuota{Limit: 20, Window: 168 * time.Hour}, cfg.PublicationQuota)
	})

	t.Run("the limit and the window of the quota can be chosen one at a time", func(t *testing.T) {
		onlyLimit, err := loadConfig(environment(map[string]string{"PUBLICATION_QUOTA_LIMIT": "3"}))
		require.NoError(t, err)
		assert.Equal(t, domain.PublicationQuota{Limit: 3, Window: 24 * time.Hour}, onlyLimit.PublicationQuota)

		onlyWindow, err := loadConfig(environment(map[string]string{"PUBLICATION_QUOTA_WINDOW": "1h"}))
		require.NoError(t, err)
		assert.Equal(t, domain.PublicationQuota{Limit: 5, Window: time.Hour}, onlyWindow.PublicationQuota)
	})

	t.Run("a small pool never keeps more idle connections than it may open", func(t *testing.T) {
		cfg, err := loadConfig(environment(map[string]string{"DB_MAX_OPEN_CONNS": "2"}))

		require.NoError(t, err)
		assert.Equal(t, 2, cfg.Database.MaxIdleConns)
	})

	t.Run("zero switches off the cache and the shutdown delay", func(t *testing.T) {
		cfg, err := loadConfig(environment(map[string]string{"IDENTITY_CACHE_TTL": "0s", "SHUTDOWN_DELAY": "0s"}))

		require.NoError(t, err)
		assert.Zero(t, cfg.IdentityCacheTTL)
	})

	t.Run("spaces around a value are ignored, and a blank value is not set", func(t *testing.T) {
		cfg, err := loadConfig(environment(map[string]string{"HTTP_ADDR": "  :9090  ", "IDENTITY_TIMEOUT": "   "}))

		require.NoError(t, err)
		assert.Equal(t, ":9090", cfg.HTTPAddr)
		assert.Equal(t, 500*time.Millisecond, cfg.IdentityTimeout)
	})

	invalid := map[string]struct {
		setting, value, complaint string
	}{
		"a duration written with a day unit":           {"IDENTITY_CACHE_TTL", "1d", "not a duration"},
		"a duration that is not one":                   {"IDENTITY_TIMEOUT", "fast", "not a duration"},
		"a duration of zero where it must be positive": {"IDENTITY_TIMEOUT", "0s", "too short"},
		"a negative shutdown delay":                    {"SHUTDOWN_DELAY", "-1s", "too short"},
		"an integer that is not one":                   {"DB_MAX_OPEN_CONNS", "lots", "not an integer"},
		"a pool with no connection":                    {"DB_MAX_OPEN_CONNS", "0", "too small"},
		"an identity address without a scheme":         {"IDENTITY_URL", "localhost:8081", "not an absolute http or https URL"},
		"an identity address that is not http":         {"IDENTITY_URL", "ftp://users", "not an absolute http or https URL"},
		"a quota that allows no ad":                    {"PUBLICATION_QUOTA_LIMIT", "0", "too small"},
		"a quota limit that is not a number":           {"PUBLICATION_QUOTA_LIMIT", "five", "not an integer"},
		"a quota window written with a day unit":       {"PUBLICATION_QUOTA_WINDOW", "1d", "not a duration"},
		"a quota window shorter than a minute":         {"PUBLICATION_QUOTA_WINDOW", "30s", "too short"},
	}

	for name, tc := range invalid {
		t.Run("refuses "+name+", naming the setting", func(t *testing.T) {
			_, err := loadConfig(environment(map[string]string{tc.setting: tc.value}))

			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.setting)
			assert.Contains(t, err.Error(), tc.complaint)
		})
	}

	t.Run("reports every problem at once, not one per restart", func(t *testing.T) {
		_, err := loadConfig(environment(map[string]string{
			"IDENTITY_TIMEOUT": "fast", "DB_MAX_OPEN_CONNS": "0", "IDENTITY_URL": "nowhere", "PUBLICATION_QUOTA_LIMIT": "0",
		}))

		require.Error(t, err)
		assert.Contains(t, err.Error(), "IDENTITY_TIMEOUT")
		assert.Contains(t, err.Error(), "DB_MAX_OPEN_CONNS")
		assert.Contains(t, err.Error(), "IDENTITY_URL")
		assert.Contains(t, err.Error(), "PUBLICATION_QUOTA_LIMIT")
	})
}
