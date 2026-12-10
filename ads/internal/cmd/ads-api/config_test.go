package main

import (
	"testing"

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
	})

	t.Run("every setting can be chosen", func(t *testing.T) {
		cfg, err := loadConfig(environment(map[string]string{
			"HTTP_ADDR":         ":9090",
			"DATABASE_URL":      "postgres://u:p@db:5432/x",
			"DB_MAX_OPEN_CONNS": "40",
		}))

		require.NoError(t, err)
		assert.Equal(t, ":9090", cfg.HTTPAddr)
		assert.Equal(t, "postgres://u:p@db:5432/x", cfg.Database.URL)
		assert.Equal(t, 40, cfg.Database.MaxOpenConns)
	})

	t.Run("a small pool never keeps more idle connections than it may open", func(t *testing.T) {
		cfg, err := loadConfig(environment(map[string]string{"DB_MAX_OPEN_CONNS": "2"}))

		require.NoError(t, err)
		assert.Equal(t, 2, cfg.Database.MaxIdleConns)
	})

	t.Run("spaces around a value are ignored, and a blank value is not set", func(t *testing.T) {
		cfg, err := loadConfig(environment(map[string]string{"HTTP_ADDR": "  :9090  ", "DATABASE_URL": "   "}))

		require.NoError(t, err)
		assert.Equal(t, ":9090", cfg.HTTPAddr)
		assert.Equal(t, "postgres://ads:ads@localhost:5432/ads?sslmode=disable", cfg.Database.URL)
	})

	invalid := map[string]struct {
		setting, value, complaint string
	}{
		"an integer that is not one": {"DB_MAX_OPEN_CONNS", "lots", "not an integer"},
		"a pool with no connection":  {"DB_MAX_OPEN_CONNS", "0", "too small"},
	}

	for name, tc := range invalid {
		t.Run("refuses "+name+", naming the setting", func(t *testing.T) {
			_, err := loadConfig(environment(map[string]string{tc.setting: tc.value}))

			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.setting)
			assert.Contains(t, err.Error(), tc.complaint)
		})
	}
}
