package http

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/usecase"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/common/model"
)

type listAdsItem struct {
	ID         int64     `json:"id"`
	Title      string    `json:"title"`
	PriceCents int64     `json:"price_cents"`
	PhotoURL   string    `json:"photo_url"`
	UserID     string    `json:"user_id"`
	CreatedAt  time.Time `json:"created_at"`
}

type listAdsResponse struct {
	Ads []listAdsItem `json:"ads"`
}

func adToListAdsItem(a domain.Ad) listAdsItem {
	return listAdsItem{
		ID:         int64(a.ID),
		Title:      a.Title,
		PriceCents: a.Price,
		PhotoURL:   a.PhotoURL,
		UserID:     a.UserID.String(),
		CreatedAt:  a.CreatedAt.UTC(),
	}
}

func handlerListAds(listAds usecase.ListAdsFunc) http.HandlerFunc {
	return func(rw http.ResponseWriter, r *http.Request) {
		req, err := parseListAdsRequest(r.URL.Query())
		if err != nil {
			writeBadRequest(rw, "invalid_query", err.Error())

			return
		}

		ads, err := listAds(r.Context(), req)
		if err != nil {
			writeError(rw, r, err)

			return
		}

		items := make([]listAdsItem, 0, len(ads))
		for _, a := range ads {
			items = append(items, adToListAdsItem(a))
		}

		rw.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(rw).Encode(listAdsResponse{Ads: items})
	}
}

func parseListAdsRequest(query url.Values) (usecase.ListAdsRequest, error) {
	req := usecase.ListAdsRequest{Title: query.Get("title")}

	var err error

	if rawOwnerID := query.Get("user_id"); rawOwnerID != "" {
		if req.OwnerID, err = model.ParseUserID(rawOwnerID); err != nil {
			return usecase.ListAdsRequest{}, fmt.Errorf("query parameter user_id: %w", err)
		}
	}

	if req.MinPriceCents, err = parseOptionalInt(query, "min_price_cents"); err != nil {
		return usecase.ListAdsRequest{}, err
	}

	if req.MaxPriceCents, err = parseOptionalInt(query, "max_price_cents"); err != nil {
		return usecase.ListAdsRequest{}, err
	}

	return req, nil
}
