package usecase

import (
	"context"
	"fmt"

	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

const (
	DefaultPageSize = 20
	MaxPageSize     = 100
)

type (
	ListAdsFunc func(ctx context.Context, req ListAdsRequest) (AdsPage, error)

	// ListAdsRequest describes which ads to return.
	ListAdsRequest struct {
		OwnerID       domain.UserID
		MinPriceCents int64
		MaxPriceCents int64
		Title         string
		After         *domain.AdCursor
		// PageSize 0 means DefaultPageSize; above MaxPageSize it is lowered.
		PageSize int
	}

	AdsPage struct {
		Ads  []AdDetails
		Next *domain.AdCursor
	}

	listAds struct {
		adDAO     adsdao.DAO
		nicknames nicknameResolver
	}
)

func NewListAdsFunc(adDAO adsdao.DAO, users UserDirectory) ListAdsFunc {
	return listAds{adDAO: adDAO, nicknames: nicknameResolver{users: users}}.listAds
}

func (uc listAds) listAds(ctx context.Context, req ListAdsRequest) (AdsPage, error) {
	pageSize := clampPageSize(req.PageSize)

	// Ask for one ad more than the page: its presence says a next page exists, without a count query.
	found, err := uc.adDAO.SearchAds(ctx, adsdao.SearchAdsRequest{
		OwnerID:       req.OwnerID,
		MinPriceCents: req.MinPriceCents,
		MaxPriceCents: req.MaxPriceCents,
		Title:         req.Title,
		After:         req.After,
		Limit:         pageSize + 1,
	})
	if err != nil {
		return AdsPage{}, fmt.Errorf("unable to search ads: %w", err)
	}

	hasNextPage := len(found) > pageSize
	if hasNextPage {
		found = found[:pageSize]
	}

	page := AdsPage{Ads: uc.addNicknames(ctx, found)}

	if hasNextPage {
		next := domain.NewAdCursor(found[len(found)-1])
		page.Next = &next
	}

	return page, nil
}

func (uc listAds) addNicknames(ctx context.Context, ads []domain.Ad) []AdDetails {
	ownerIDs := make([]domain.UserID, 0, len(ads))
	for _, ad := range ads {
		ownerIDs = append(ownerIDs, ad.UserID)
	}

	nicknames := uc.nicknames.resolveNicknames(ctx, ownerIDs)

	details := make([]AdDetails, 0, len(ads))
	for _, ad := range ads {
		details = append(details, AdDetails{Ad: ad, Nickname: nicknames[ad.UserID]})
	}

	return details
}

func clampPageSize(requested int) int {
	switch {
	case requested <= 0:
		return DefaultPageSize
	case requested > MaxPageSize:
		return MaxPageSize
	default:
		return requested
	}
}
