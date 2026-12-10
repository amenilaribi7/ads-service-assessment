// Package usecase holds the business operations of the ads service: what can be asked of it, in which order the checks are made, and what has to be stored together. It knows the storage and the users service only through the interfaces it defines.
package usecase

import (
	"context"
	"fmt"

	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

type (
	// CreateAdFunc creates an ad owned by the calling user. It fails with a *domain.ValidationError when the ad is invalid, with domain.ErrUserNotFound when the owner does not exist, and with domain.ErrUserServiceUnavailable when that cannot be verified.
	CreateAdFunc func(ctx context.Context, req CreateAdRequest) (domain.AdID, error)

	// CreateAdRequest describes the ad to create. OwnerID is the authenticated user: a caller can never create an ad on behalf of someone else.
	CreateAdRequest struct {
		Title      string
		PriceCents int64
		PhotoURL   string
		OwnerID    domain.UserID
	}

	createAd struct {
		adDAO adsdao.DAO
		users UserDirectory
	}
)

// NewCreateAdFunc returns a CreateAdFunc backed by the given DAO and user directory.
func NewCreateAdFunc(adDAO adsdao.DAO, users UserDirectory) CreateAdFunc {
	return createAd{adDAO: adDAO, users: users}.createAd
}

// createAd runs the cheapest checks first: the ad is validated locally, then its owner is verified remotely, and only then is the ad stored.
func (uc createAd) createAd(ctx context.Context, req CreateAdRequest) (domain.AdID, error) {
	if err := domain.ValidateNewAd(req.PriceCents, req.PhotoURL); err != nil {
		return 0, err
	}

	if err := verifyOwnerExists(ctx, uc.users, req.OwnerID); err != nil {
		return 0, err
	}

	adID, err := uc.adDAO.CreateAd(ctx, adsdao.CreateAdRequest{
		Title:      req.Title,
		PriceCents: req.PriceCents,
		PhotoURL:   req.PhotoURL,
		OwnerID:    req.OwnerID,
	})
	if err != nil {
		return 0, fmt.Errorf("unable to create ad: %w", err)
	}

	return adID, nil
}
