package http

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/usecase"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/common/model"
)

type listAdsResponse struct {
	Ads []adResponse `json:"ads"`
	// NextCursor is the value of the cursor parameter that returns the following page. It is absent on the last page.
	NextCursor string `json:"next_cursor,omitempty"`
}

func handlerListAds(listAds usecase.ListAdsFunc) http.HandlerFunc {
	return func(rw http.ResponseWriter, r *http.Request) {
		req, err := parseListAdsRequest(r.URL.Query())
		if err != nil {
			writeBadRequest(rw, "invalid_query", err.Error())

			return
		}

		page, err := listAds(r.Context(), req)
		if err != nil {
			writeError(rw, r, err)

			return
		}

		rw.Header().Set("Content-Type", "application/json")
		rw.Header().Set("Cache-Control", readCacheControl)
		_ = json.NewEncoder(rw).Encode(newListAdsResponse(page))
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

	if req.PageSize, err = parsePageSize(query); err != nil {
		return usecase.ListAdsRequest{}, err
	}

	if req.After, err = parseCursor(query); err != nil {
		return usecase.ListAdsRequest{}, err
	}

	return req, nil
}

// parsePageSize reads the limit parameter. It returns 0, which asks for the default page size, when the parameter is absent.
func parsePageSize(query url.Values) (int, error) {
	raw := query.Get("limit")
	if raw == "" {
		return 0, nil
	}

	pageSize, err := strconv.Atoi(raw)
	if err != nil || pageSize < 1 || pageSize > usecase.MaxPageSize {
		return 0, fmt.Errorf("query parameter limit must be an integer between 1 and %d, got %q", usecase.MaxPageSize, raw)
	}

	return pageSize, nil
}

// parseCursor reads the cursor parameter. It returns nil, which asks for the first page, when the parameter is absent.
func parseCursor(query url.Values) (*domain.AdCursor, error) {
	raw := query.Get("cursor")
	if raw == "" {
		return nil, nil //nolint:nilnil // nil is the meaningful "no cursor"
	}

	cursor, err := decodeCursor(raw)
	if err != nil {
		return nil, err
	}

	return &cursor, nil
}

func newListAdsResponse(page usecase.AdsPage) listAdsResponse {
	response := listAdsResponse{Ads: make([]adResponse, 0, len(page.Ads))}

	for _, details := range page.Ads {
		response.Ads = append(response.Ads, newAdResponse(details))
	}

	if page.Next != nil {
		response.NextCursor = encodeCursor(*page.Next)
	}

	return response
}
