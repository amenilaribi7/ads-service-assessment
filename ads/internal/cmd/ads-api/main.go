// Command ads-api is the ads service.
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
	// Structured logs from the first line: a configuration error must reach the log pipeline like anything else.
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

	// One directory for every use case, so that they share its cache.
	users := newUserDirectory(cfg)

	// The service stops being ready the moment it is asked to stop, while it still serves what is in flight: that is how a load balancer learns to send it nothing new before connections are refused.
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

// newHandler assembles the use cases on their dependencies and puts them behind the router. It is the whole application minus the process (configuration, listening, shutdown), which is what lets the end-to-end test run the real thing.
func newHandler(adDAO adsdao.DAO, users usecase.UserDirectory, readiness http.ReadinessCheck, quota domain.PublicationQuota) nethttp.Handler {
	return http.NewRouter(http.Usecases{
		CreateAd:  usecase.NewCreateAdFunc(adDAO, users, quota),
		DeleteAd:  usecase.NewDeleteAdFunc(adDAO),
		GetAd:     usecase.NewGetAdByIDFunc(adDAO, users),
		ImportAds: usecase.NewImportAdsFunc(adDAO, users),
		ListAds:   usecase.NewListAdsFunc(adDAO, users),
	}, readiness, slog.Default())
}

// newUserDirectory builds the way the use cases reach the users service: the provided HTTP client adapted to the ads domain, behind a cache unless it is disabled.
func newUserDirectory(cfg Config) usecase.UserDirectory {
	var directory usecase.UserDirectory = identity.NewDirectory(
		usersapi.NewClient(cfg.IdentityURL, cfg.IdentityTimeout),
	)

	if cfg.IdentityCacheTTL > 0 {
		directory = identity.NewCache(directory, cfg.IdentityCacheTTL)
	}

	return directory
}
