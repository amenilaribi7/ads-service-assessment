package usecase

import (
	"context"
	"fmt"

	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

type (
	// GetAdByIDFunc returns a single ad with the nickname of its owner. It fails with dao.ErrNotFound when no ad matches the identifier.
	GetAdByIDFunc func(ctx context.Context, id domain.AdID) (AdDetails, error)

	// AdDetails is an ad enriched with information owned by the users service. It is what both GET /ads/{id} and GET /ads show, so that the two always describe an ad the same way.
	AdDetails struct {
		Ad domain.Ad
		// Nickname is the nickname of the ad's owner. It is empty when the users service does not know the owner or cannot be reached: the ad itself is still worth returning.
		Nickname string
	}

	getAdByID struct {
		adDAO     adsdao.DAO
		nicknames nicknameResolver
	}
)

// NewGetAdByIDFunc returns a GetAdByIDFunc backed by the given DAO and user directory.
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
