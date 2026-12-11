// Package http is the HTTP face of the ads service: routes, JSON in and out, and the translation of the errors of the use cases into HTTP answers.
package http

import (
	"log/slog"
	"net/http"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/usecase"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/common/middleware"
)

// Usecases groups the business functions the HTTP layer depends on.
type Usecases struct {
	ListAds   usecase.ListAdsFunc
	GetAd     usecase.GetAdByIDFunc
	CreateAd  usecase.CreateAdFunc
	DeleteAd  usecase.DeleteAdFunc
	ImportAds usecase.ImportAdsFunc
}

// NewRouter wires the routes of the API, with the readiness check behind GET /ready, and wraps them in the cross-cutting middlewares: request id, access log and panic recovery.
func NewRouter(usecases Usecases, readiness ReadinessCheck, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()

	mux.Handle("GET /ads", handlerListAds(usecases.ListAds))
	mux.Handle("GET /ads/{adID}", handlerGetAd(usecases.GetAd))
	mux.Handle("DELETE /ads/{adID}", middleware.RequireAuth(handlerDeleteAd(usecases.DeleteAd)))
	mux.Handle("POST /ads", middleware.RequireAuth(handlerCreateAd(usecases.CreateAd)))
	mux.Handle("POST /ads/import", middleware.RequireAuth(handlerImportAds(usecases.ImportAds)))

	mux.Handle("GET /ready", handlerReady(readiness))

	mux.HandleFunc("GET /health", func(rw http.ResponseWriter, _ *http.Request) {
		rw.WriteHeader(http.StatusOK)
	})

	return middleware.RequestID(middleware.AccessLog(logger)(middleware.Recover(logger)(mux)))
}
