package usecase

import (
	"context"
	"fmt"

	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

type (
	// DeleteAdFunc deletes an ad on behalf of its owner. It fails with dao.ErrNotFound when no ad matches the identifier and with domain.ErrForbidden when the ad belongs to someone else.
	DeleteAdFunc func(ctx context.Context, req DeleteAdRequest) error

	// DeleteAdRequest identifies the ad to delete and who asks for it. CallerID is the authenticated user.
	DeleteAdRequest struct {
		ID       domain.AdID
		CallerID domain.UserID
	}

	deleteAd struct {
		adDAO adsdao.DAO
	}
)

// NewDeleteAdFunc returns a DeleteAdFunc backed by the given DAO.
func NewDeleteAdFunc(adDAO adsdao.DAO) DeleteAdFunc {
	return deleteAd{adDAO: adDAO}.deleteAd
}

// deleteAd lets only the owner delete an ad. Ownership never changes once an ad is created, so reading the ad first and deleting by id afterwards cannot race with another owner; if the ad vanishes in between, the delete reports dao.ErrNotFound.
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
