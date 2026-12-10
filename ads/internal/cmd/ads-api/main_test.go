package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/identity"
)

func TestNewUserDirectory(t *testing.T) {
	cfg := Config{IdentityURL: "http://users", IdentityTimeout: time.Second}

	t.Run("without a cache it is the plain adapter", func(t *testing.T) {
		directories := newUserDirectories(cfg)

		assert.IsType(t, &identity.Directory{}, directories.reads)
		assert.Same(t, directories.reads, directories.writes)
	})

	t.Run("with a cache TTL the adapter is cached", func(t *testing.T) {
		cfg.IdentityCacheTTL = time.Minute

		assert.IsType(t, &identity.Cache{}, newUserDirectories(cfg).reads)
	})
}
