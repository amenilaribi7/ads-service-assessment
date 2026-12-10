package usecase

import (
	"context"
	"fmt"

	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

type (
	DeleteAdFunc func(ctx context.Context, req DeleteAdRequest) error

	DeleteAdRequest struct {
		ID       domain.AdID
		CallerID domain.UserID
	}

	deleteAd struct {
		adDAO adsdao.DAO
	}
)

func NewDeleteAdFunc(adDAO adsdao.DAO) DeleteAdFunc {
	return deleteAd{adDAO: adDAO}.deleteAd
}

// deleteAd lets only the owner delete. Ownership never changes, so read-then-delete cannot race.
func (uc deleteAd) deleteAd(ctx context.Context, req DeleteAdRequest) error {
	ad, err := uc.adDAO.GetAdByID(ctx, req.ID)
	if err != nil {
		return fmt.Errorf("unable to find ad %s to delete: %w", req.ID, err)
	}

	if ad.UserID != req.CallerID {
		return fmt.Errorf("user %s cannot delete ad %s: %w", req.CallerID, req.ID, domain.ErrForbidden)
	}

	if err := uc.adDAO.DeleteAd(ctx, req.ID); err != nil {
		return fmt.Errorf("unable to delete ad %s: %w", req.ID, err)
	}

	return nil
}
