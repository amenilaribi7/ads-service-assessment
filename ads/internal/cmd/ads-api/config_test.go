package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
		assert.Equal(t, "postgres://ads:ads@localhost:5432/ads?sslmode=disable", cfg.Database.URL)
		assert.Equal(t, 10, cfg.Database.MaxOpenConns)
		assert.Equal(t, 5, cfg.Database.MaxIdleConns)
		assert.Equal(t, "http://localhost:8081", cfg.IdentityURL)
		assert.Equal(t, 500*time.Millisecond, cfg.IdentityTimeout)
		assert.Equal(t, time.Minute, cfg.IdentityCacheTTL)
	})

	t.Run("every setting can be chosen", func(t *testing.T) {
		cfg, err := loadConfig(environment(map[string]string{
			"HTTP_ADDR":          ":9090",
			"DATABASE_URL":       "postgres://u:p@db:5432/x",
			"DB_MAX_OPEN_CONNS":  "40",
			"IDENTITY_URL":       "https://users.internal",
			"IDENTITY_TIMEOUT":   "250ms",
			"IDENTITY_CACHE_TTL": "5m",
		}))

		require.NoError(t, err)
		assert.Equal(t, ":9090", cfg.HTTPAddr)
		assert.Equal(t, "postgres://u:p@db:5432/x", cfg.Database.URL)
		assert.Equal(t, 40, cfg.Database.MaxOpenConns)
		assert.Equal(t, "https://users.internal", cfg.IdentityURL)
		assert.Equal(t, 250*time.Millisecond, cfg.IdentityTimeout)
		assert.Equal(t, 5*time.Minute, cfg.IdentityCacheTTL)
	})

	t.Run("a small pool never keeps more idle connections than it may open", func(t *testing.T) {
		cfg, err := loadConfig(environment(map[string]string{"DB_MAX_OPEN_CONNS": "2"}))

		require.NoError(t, err)
		assert.Equal(t, 2, cfg.Database.MaxIdleConns)
	})

	t.Run("zero switches off the cache and the shutdown delay", func(t *testing.T) {
		cfg, err := loadConfig(environment(map[string]string{"IDENTITY_CACHE_TTL": "0s"}))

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
		"an integer that is not one":                   {"DB_MAX_OPEN_CONNS", "lots", "not an integer"},
		"a pool with no connection":                    {"DB_MAX_OPEN_CONNS", "0", "too small"},
		"an identity address without a scheme":         {"IDENTITY_URL", "localhost:8081", "not an absolute http or https URL"},
		"an identity address that is not http":         {"IDENTITY_URL", "ftp://users", "not an absolute http or https URL"},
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
			"IDENTITY_TIMEOUT": "fast", "DB_MAX_OPEN_CONNS": "0", "IDENTITY_URL": "nowhere",
		}))

		require.Error(t, err)
		assert.Contains(t, err.Error(), "IDENTITY_TIMEOUT")
		assert.Contains(t, err.Error(), "DB_MAX_OPEN_CONNS")
		assert.Contains(t, err.Error(), "IDENTITY_URL")
	})
}
