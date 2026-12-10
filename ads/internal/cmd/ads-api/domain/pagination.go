package domain

import "time"

// AdCursor is a position in the list of ads. The list runs from the newest ad to the oldest and ties on the creation time are broken by identifier, so the pair (CreatedAt, ID) identifies a position without ambiguity, even while ads are being added or removed.
type AdCursor struct {
	CreatedAt time.Time
	ID        AdID
}

// NewAdCursor returns the position of an ad in the list of ads.
func NewAdCursor(ad Ad) AdCursor {
	return AdCursor{CreatedAt: ad.CreatedAt, ID: ad.ID}
}
