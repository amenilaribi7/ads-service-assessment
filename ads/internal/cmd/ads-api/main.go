package main

import (
	"context"
	"errors"
	"log/slog"
	nethttp "net/http"
	"os"
	"sync/atomic"

	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao/postgres"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/http"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/identity"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/usecase"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/common/httpserver"
	usersapi "github.mpi-internal.com/leboncoin/backend-hiring-assessment/users/pkg/api"
)

var errShuttingDown = errors.New("the service is shutting down")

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

	// Not ready as soon as asked to stop, while still serving in-flight requests, so the load
	// balancer drains before connections are refused.
	var shuttingDown atomic.Bool

	readiness := func(ctx context.Context) error {
		if shuttingDown.Load() {
			return errShuttingDown
		}

		return adDAO.Ping(ctx)
	}

	server := httpserver.DefaultConfig(cfg.HTTPAddr)
	server.ShutdownDelay = cfg.ShutdownDelay
	server.OnShutdown = func() { shuttingDown.Store(true) }

	return httpserver.Serve(ctx, server, newHandler(adDAO, users, readiness, cfg.PublicationQuota))
}

// newHandler is the whole application minus the process, so the e2e test runs the real thing.
func newHandler(adDAO adsdao.DAO, users userDirectories, readiness http.ReadinessCheck, quota domain.PublicationQuota) nethttp.Handler {
	return http.NewRouter(http.Usecases{
		CreateAd:  usecase.NewCreateAdFunc(adDAO, users.writes, quota),
		DeleteAd:  usecase.NewDeleteAdFunc(adDAO),
		GetAd:     usecase.NewGetAdByIDFunc(adDAO, users.reads),
		ImportAds: usecase.NewImportAdsFunc(adDAO, users.writes),
		ListAds:   usecase.NewListAdsFunc(adDAO, users.reads),
	}, readiness, slog.Default())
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
