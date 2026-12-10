package main

import (
	"context"
	"log/slog"
	"os"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao/postgres"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/http"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/identity"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/usecase"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/common/httpserver"
	usersapi "github.mpi-internal.com/leboncoin/backend-hiring-assessment/users/pkg/api"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))

	if err := run(); err != nil {
		slog.Error("api stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	ctx := context.Background()

	cfg, err := loadConfig(os.Getenv)
	if err != nil {
		return err
	}

	adDAO, err := postgres.New(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer func() {
		if err := adDAO.Close(); err != nil {
			slog.Error("unable to close the database", "error", err)
		}
	}()

	purgeCtx, stopPurge := context.WithCancel(ctx)
	defer stopPurge()

	go purgeExpiredImportsEvery(purgeCtx, adDAO, importPurgeInterval)

	// One directory for every use case, so that they share its cache.
	users := newUserDirectories(cfg)

	router := http.NewRouter(http.Usecases{
		CreateAd:  usecase.NewCreateAdFunc(adDAO, users.writes, cfg.PublicationQuota),
		DeleteAd:  usecase.NewDeleteAdFunc(adDAO),
		GetAd:     usecase.NewGetAdByIDFunc(adDAO, users.reads),
		ImportAds: usecase.NewImportAdsFunc(adDAO, users.writes),
		ListAds:   usecase.NewListAdsFunc(adDAO, users.reads),
	}, slog.Default())

	return httpserver.Run(ctx, cfg.HTTPAddr, router)
}

// userDirectories are the two ways the use cases reach the users service: reads tolerate a remembered
// "not found", writes must not refuse a user who has just signed up.
type userDirectories struct {
	reads  usecase.UserDirectory
	writes usecase.UserDirectory
}

func newUserDirectories(cfg Config) userDirectories {
	var directory usecase.UserDirectory = identity.NewDirectory(
		usersapi.NewClient(cfg.IdentityURL, cfg.IdentityTimeout),
	)

	if cfg.IdentityCacheTTL <= 0 {
		return userDirectories{reads: directory, writes: directory}
	}

	cache := identity.NewCache(directory, cfg.IdentityCacheTTL)

	return userDirectories{reads: cache, writes: cache.ForWrites()}
}
