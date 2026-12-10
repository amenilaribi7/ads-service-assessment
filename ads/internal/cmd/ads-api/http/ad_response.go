package http

import (
	"time"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/usecase"
)

// adResponse is shared by GET /ads/{id} and GET /ads so they never drift apart.
type adResponse struct {
	ID         int64  `json:"id"`
	Title      string `json:"title"`
	PriceCents int64  `json:"price_cents"`
	PhotoURL   string `json:"photo_url"`
	UserID     string `json:"user_id"`
	// Owner carries the id of user_id, which stays for existing clients.
	Owner     ownerResponse `json:"owner"`
	CreatedAt time.Time     `json:"created_at"`
}

type ownerResponse struct {
	ID       string `json:"id"`
	Nickname string `json:"nickname,omitempty"`
}

func newAdResponse(details usecase.AdDetails) adResponse {
	ad := details.Ad

	return adResponse{
		ID:         int64(ad.ID),
		Title:      ad.Title,
		PriceCents: ad.Price,
		PhotoURL:   ad.PhotoURL,
		UserID:     ad.UserID.String(),
		Owner:      ownerResponse{ID: ad.UserID.String(), Nickname: details.Nickname},
		CreatedAt:  ad.CreatedAt.UTC(),
	}
}
