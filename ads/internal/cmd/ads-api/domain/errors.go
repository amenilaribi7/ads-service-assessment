package domain

import "errors"

var (
	// ErrForbidden is returned when the caller is authenticated but is not allowed to perform the action, for example deleting an ad owned by someone else.
	ErrForbidden = errors.New("forbidden")

	// ErrUserNotFound is returned when the users service does not know a user. It is the ads service's own way to say it, so that nothing above the identity adapter depends on how the users service is reached.
	ErrUserNotFound = errors.New("user not found")

	// ErrUserServiceUnavailable is returned without calling the users service when it is known to be failing. The failure was already reported when it started, so callers do not need to report it again for every request.
	ErrUserServiceUnavailable = errors.New("users service unavailable")
)
