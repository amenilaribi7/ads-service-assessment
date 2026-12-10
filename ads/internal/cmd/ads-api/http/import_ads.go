package http

import (
	"encoding/json"
	"net/http"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/usecase"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/common/middleware"
)

type importAdsBody struct {
	Ads []createAdBody `json:"ads"`
}

type importAdsResponse struct {
	IDs []int64 `json:"ids"`
}

// handlerImportAds serves POST /ads/import. The optional Idempotency-Key header makes a retry safe: the ads are not created again and the response is the one of the first import, flagged by the Idempotent-Replayed header.
func handlerImportAds(importAds usecase.ImportAdsFunc) http.HandlerFunc {
	return func(rw http.ResponseWriter, r *http.Request) {
		idempotencyKey, err := parseIdempotencyKey(r)
		if err != nil {
			writeBadRequest(rw, "invalid_idempotency_key", err.Error())

			return
		}

		var body importAdsBody
		if err := decodeBody(rw, r, &body); err != nil {
			writeBodyError(rw, err)

			return
		}

		result, err := importAds(r.Context(), newImportAdsRequest(middleware.ReadUserID(r), idempotencyKey, body))
		if err != nil {
			writeError(rw, r, err)

			return
		}

		if result.Replayed {
			rw.Header().Set(headerIdempotentReplayed, "true")
		}

		rw.Header().Set("Content-Type", "application/json")
		rw.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(rw).Encode(newImportAdsResponse(result))
	}
}

func newImportAdsRequest(ownerID domain.UserID, idempotencyKey string, body importAdsBody) usecase.ImportAdsRequest {
	ads := make([]usecase.ImportedAd, 0, len(body.Ads))

	for _, ad := range body.Ads {
		ads = append(ads, usecase.ImportedAd{Title: ad.Title, PriceCents: ad.PriceCents, PhotoURL: ad.PhotoURL})
	}

	return usecase.ImportAdsRequest{OwnerID: ownerID, Ads: ads, IdempotencyKey: idempotencyKey}
}

func newImportAdsResponse(result usecase.ImportAdsResult) importAdsResponse {
	response := importAdsResponse{IDs: make([]int64, 0, len(result.AdIDs))}

	for _, adID := range result.AdIDs {
		response.IDs = append(response.IDs, int64(adID))
	}

	return response
}
