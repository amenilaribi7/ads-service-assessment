package domain

import "time"

// AdCursor is a position in the list (newest first, ties broken by id): (CreatedAt, ID).
type AdCursor struct {
	CreatedAt time.Time
	ID        AdID
}

func NewAdCursor(ad Ad) AdCursor {
	return AdCursor{CreatedAt: ad.CreatedAt, ID: ad.ID}
}
