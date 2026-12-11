// Package usecase holds the business operations of the ads service: what can be asked of it, in which order the checks are made, and what has to be stored together. It knows the storage and the users service only through the interfaces it defines.
package usecase

import (
	"context"
	"fmt"

	adsdao "github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/dao"
	"github.mpi-internal.com/leboncoin/backend-hiring-assessment/ads/internal/cmd/ads-api/domain"
)

type (
	// CreateAdFunc creates an ad owned by the calling user, published by hand, and says how many places the user has left. It fails with a *domain.ValidationError when the ad is invalid, with domain.ErrUserNotFound when the owner does not exist, with domain.ErrUserServiceUnavailable when that cannot be verified, and with a *domain.QuotaExceededError when the user already published as many ads by hand as the last 24 hours allow.
	CreateAdFunc func(ctx context.Context, req CreateAdRequest) (CreateAdResult, error)

	// CreateAdRequest describes the ad to create. OwnerID is the authenticated user: a caller can never create an ad on behalf of someone else.
	CreateAdRequest struct {
		Title      string
		PriceCents int64
		PhotoURL   string
		OwnerID    domain.UserID
	}

	// CreateAdResult is the ad that was created and where its owner stands afterwards.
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

// NewCreateAdFunc returns a CreateAdFunc backed by the given DAO and user directory, which refuses an ad when its owner has already published as many as the quota allows.
func NewCreateAdFunc(adDAO adsdao.DAO, users UserDirectory, quota domain.PublicationQuota) CreateAdFunc {
	return createAd{adDAO: adDAO, users: users, quota: quota}.createAd
}

// createAd runs the cheapest checks first, and the transaction last: the ad is validated locally, then the owner is verified remotely (a transaction must not wait for the network), and only then are the quota and the insert done together.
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

// publishWithinQuota creates the ad unless the quota refuses it: the quota decides, this function orders the steps. Counting and inserting are one atomic step: the owner's publications are serialised first, so that two simultaneous requests cannot both see "four" and both insert; the count only sees ads that exist, so an ad that was deleted gives its place back; and a failed insert rolls the whole transaction back, so it never costs a place.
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
