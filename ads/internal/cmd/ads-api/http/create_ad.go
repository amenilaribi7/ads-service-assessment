package http

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/usecase"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/common/middleware"
)

type createAdBody struct {
	Title      string `json:"title"`
	PriceCents int64  `json:"price_cents"`
	PhotoURL   string `json:"photo_url"`
}

type createAdResponse struct {
	ID int64 `json:"id"`
}

// handlerCreateAd serves POST /ads: 201 with the Location of the ad and the places the user has left, 429 when the user already published as many ads as the last 24 hours allow.
func handlerCreateAd(createAd usecase.CreateAdFunc) http.HandlerFunc {
	return func(rw http.ResponseWriter, r *http.Request) {
		var body createAdBody
		if err := decodeBody(rw, r, &body); err != nil {
			writeBodyError(rw, err)

			return
		}

		result, err := createAd(r.Context(), usecase.CreateAdRequest{
			Title:      body.Title,
			PriceCents: body.PriceCents,
			PhotoURL:   body.PhotoURL,
			OwnerID:    middleware.ReadUserID(r),
		})
		if err != nil {
			writeError(rw, r, err)

			return
		}

		writeQuotaHeaders(rw, result.Quota)
		rw.Header().Set("Location", fmt.Sprintf("/ads/%d", result.AdID))
		rw.Header().Set("Content-Type", "application/json")
		rw.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(rw).Encode(createAdResponse{ID: int64(result.AdID)})
	}
}
