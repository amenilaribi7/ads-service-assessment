package domain

import "errors"

var (
	ErrForbidden = errors.New("forbidden")

	ErrUserNotFound = errors.New("user not found")

	// ErrIdempotencyKeyReused means the key already served a different request; replaying the first
	// result would hide the caller's mistake.
	ErrIdempotencyKeyReused = errors.New("idempotency key already used for a different request")

	ErrUserServiceUnavailable = errors.New("users service unavailable")
)
