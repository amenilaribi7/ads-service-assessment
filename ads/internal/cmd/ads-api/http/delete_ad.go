package http

import (
	"net/http"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/usecase"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/common/middleware"
)

// handlerDeleteAd serves DELETE /ads/{adID}: 204 on success, 404 for an unknown ad, 403 when the ad belongs to someone else.
func handlerDeleteAd(deleteAd usecase.DeleteAdFunc) http.HandlerFunc {
	return func(rw http.ResponseWriter, r *http.Request) {
		adID, err := parseAdID(r)
		if err != nil {
			writeBadRequest(rw, "invalid_ad_id", err.Error())

			return
		}

		err = deleteAd(r.Context(), usecase.DeleteAdRequest{
			ID:       adID,
			CallerID: middleware.ReadUserID(r),
		})
		if err != nil {
			writeError(rw, r, err)

			return
		}

		rw.WriteHeader(http.StatusNoContent)
	}
}
