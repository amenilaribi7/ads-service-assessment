package http

import (
	"encoding/json"
	"net/http"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/usecase"
)

func handlerGetAd(getAd usecase.GetAdByIDFunc) http.HandlerFunc {
	return func(rw http.ResponseWriter, r *http.Request) {
		adID, err := parseAdID(r)
		if err != nil {
			writeBadRequest(rw, "invalid_ad_id", err.Error())

			return
		}

		details, err := getAd(r.Context(), adID)
		if err != nil {
			writeError(rw, r, err)

			return
		}

		rw.Header().Set("Content-Type", "application/json")
		rw.Header().Set("Cache-Control", readCacheControl)
		_ = json.NewEncoder(rw).Encode(newAdResponse(details))
	}
}
