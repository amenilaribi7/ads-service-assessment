// Package model holds the types shared by the services.
package model

import (
	"errors"
	"strings"
)

// ErrInvalidUserID is returned when a user identifier is not a UUID.
var ErrInvalidUserID = errors.New("user id must be a UUID such as 00000000-0000-0000-0000-000000000001")

// uuidLength is the length of the canonical textual form of a UUID (8-4-4-4-12 hexadecimal digits).
const uuidLength = 36

// UserID uniquely identifies a user.
type UserID string

// String returns the raw identifier.
func (id UserID) String() string { return string(id) }

// ParseUserID validates that raw is a UUID in its canonical textual form and returns it in lower case, the form PostgreSQL uses when it prints a uuid.
func ParseUserID(raw string) (UserID, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) != uuidLength {
		return "", ErrInvalidUserID
	}

	for i := range len(raw) {
		switch i {
		case 8, 13, 18, 23:
			if raw[i] != '-' {
				return "", ErrInvalidUserID
			}
		default:
			if !isHexDigit(raw[i]) {
				return "", ErrInvalidUserID
			}
		}
	}

	return UserID(strings.ToLower(raw)), nil
}

func isHexDigit(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}
