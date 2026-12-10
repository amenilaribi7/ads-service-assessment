package usecase

import (
	"context"
	"fmt"

	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

type (
	GetAdByIDFunc func(ctx context.Context, id domain.AdID) (AdDetails, error)

	AdDetails struct {
		Ad domain.Ad
		// Nickname is empty when the owner is unknown or unreachable: the ad is still returned.
		Nickname string
	}

	getAdByID struct {
		adDAO     adsdao.DAO
		nicknames nicknameResolver
	}
)

func NewGetAdByIDFunc(adDAO adsdao.DAO, users UserDirectory) GetAdByIDFunc {
	return getAdByID{adDAO: adDAO, nicknames: nicknameResolver{users: users}}.getAdByID
}

// getAdByID loads the ad first, so a missing ad never causes a call to the users service.
func (uc getAdByID) getAdByID(ctx context.Context, id domain.AdID) (AdDetails, error) {
	found, err := uc.adDAO.GetAdByID(ctx, id)
	if err != nil {
		return AdDetails{}, fmt.Errorf("unable to get ad %s: %w", id, err)
	}

	nicknames := uc.nicknames.resolveNicknames(ctx, []domain.UserID{found.UserID})

	return AdDetails{Ad: found, Nickname: nicknames[found.UserID]}, nil
}
