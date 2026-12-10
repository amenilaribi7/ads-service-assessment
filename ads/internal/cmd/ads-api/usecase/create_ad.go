package usecase

import (
	"context"
	"fmt"

	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

type (
	// CreateAdFunc creates a manual ad for the caller and returns their remaining quota.
	CreateAdFunc func(ctx context.Context, req CreateAdRequest) (CreateAdResult, error)

	// CreateAdRequest describes the ad to create. OwnerID is the authenticated user: a caller can never create an ad on behalf of someone else.
	CreateAdRequest struct {
		Title      string
		PriceCents int64
		PhotoURL   string
		OwnerID    domain.UserID
	}

	CreateAdResult struct {
		AdID  domain.AdID
		Quota domain.QuotaStatus
	}

	createAd struct {
		adDAO adsdao.DAO
		users UserDirectory
		quota domain.PublicationQuota
	}
)

func NewCreateAdFunc(adDAO adsdao.DAO, users UserDirectory, quota domain.PublicationQuota) CreateAdFunc {
	return createAd{adDAO: adDAO, users: users, quota: quota}.createAd
}

// createAd orders the checks: local validation, remote owner check (no network inside a
// transaction), then quota and insert together.
func (uc createAd) createAd(ctx context.Context, req CreateAdRequest) (CreateAdResult, error) {
	if err := domain.ValidateNewAd(req.PriceCents, req.PhotoURL); err != nil {
		return CreateAdResult{}, err
	}

	if err := verifyOwnerExists(ctx, uc.users, req.OwnerID); err != nil {
		return CreateAdResult{}, err
	}

	var result CreateAdResult

	err := withinTransaction(ctx, uc.adDAO, func(tx adsdao.Tx) error {
		var publishErr error

		result, publishErr = uc.publishWithinQuota(ctx, tx, req)

		return publishErr
	})
	if err != nil {
		return CreateAdResult{}, err
	}

	return result, nil
}

// publishWithinQuota serialises the owner's publications, then counts and inserts atomically:
// two simultaneous requests cannot both see four ads, deleted ads give their place back, and a
// failed insert costs nothing.
func (uc createAd) publishWithinQuota(ctx context.Context, tx adsdao.Tx, req CreateAdRequest) (CreateAdResult, error) {
	if err := tx.LockPublications(ctx, req.OwnerID); err != nil {
		return CreateAdResult{}, err
	}

	usage, err := tx.CountManualAds(ctx, req.OwnerID, uc.quota.Window)
	if err != nil {
		return CreateAdResult{}, err
	}

	status, err := uc.quota.Admit(usage.Count, usage.OldestLeavesWindowIn)
	if err != nil {
		return CreateAdResult{}, err
	}

	adID, err := tx.CreateAd(ctx, adsdao.CreateAdRequest{
		Title:      req.Title,
		PriceCents: req.PriceCents,
		PhotoURL:   req.PhotoURL,
		OwnerID:    req.OwnerID,
		Source:     domain.SourceManual,
	})
	if err != nil {
		return CreateAdResult{}, fmt.Errorf("unable to create ad: %w", err)
	}

	return CreateAdResult{AdID: adID, Quota: status}, nil
}
