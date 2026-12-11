package usecase

import (
	"context"
	"fmt"

	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

const (
	// DefaultPageSize is the number of ads in a page when the caller does not ask for a size.
	DefaultPageSize = 20
	// MaxPageSize is the largest page a caller can ask for.
	MaxPageSize = 100
)

type (
	// ListAdsFunc returns one page of the ads matching the filters, newest first, each with the nickname of its owner.
	ListAdsFunc func(ctx context.Context, req ListAdsRequest) (AdsPage, error)

	// ListAdsRequest describes which ads to return.
	ListAdsRequest struct {
		OwnerID       domain.UserID
		MinPriceCents int64
		MaxPriceCents int64
		Title         string
		// After is the position the page starts after, taken from the previous page. Nil asks for the first page.
		After *domain.AdCursor
		// PageSize is the number of ads wanted. Zero means DefaultPageSize and anything above MaxPageSize is lowered to it.
		PageSize int
	}

	// AdsPage is a page of ads.
	AdsPage struct {
		Ads []AdDetails
		// Next is the position to pass as After to get the following page. Nil when this is the last page.
		Next *domain.AdCursor
	}

	listAds struct {
		adDAO     adsdao.DAO
		nicknames nicknameResolver
	}
)

// NewListAdsFunc returns a ListAdsFunc backed by the given DAO and user directory.
func NewListAdsFunc(adDAO adsdao.DAO, users UserDirectory) ListAdsFunc {
	return listAds{adDAO: adDAO, nicknames: nicknameResolver{users: users}}.listAds
}

func (uc listAds) listAds(ctx context.Context, req ListAdsRequest) (AdsPage, error) {
	pageSize := clampPageSize(req.PageSize)

	// One ad more than the page holds is requested: its presence tells that a next page exists, without a second query to count.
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

// addNicknames pairs each ad with the nickname of its owner. Each distinct owner is looked up once, however many ads of the page they own.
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
