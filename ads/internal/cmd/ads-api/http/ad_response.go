package http

import (
	"time"

	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/usecase"
)

// adResponse is how the API describes an ad, on GET /ads/{id} as well as in every item of GET /ads. A single type guarantees that the two endpoints never drift apart.
type adResponse struct {
	ID         int64  `json:"id"`
	Title      string `json:"title"`
	PriceCents int64  `json:"price_cents"`
	PhotoURL   string `json:"photo_url"`
	UserID     string `json:"user_id"`
	// Owner describes who published the ad. Its id is the one of user_id, which stays for the clients that already read it.
	Owner     ownerResponse `json:"owner"`
	CreatedAt time.Time     `json:"created_at"`
}

// ownerResponse is the owner of an ad: always its id, and its nickname when the users service could give it.
type ownerResponse struct {
	ID string `json:"id"`
	// Nickname is omitted when the owner cannot be resolved by the users service.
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
