package domain

import (
	"errors"
	"net/url"
	"strings"
)

// ErrInvalidInput matches, with errors.Is, every ValidationError.
var ErrInvalidInput = errors.New("invalid input")

// FieldError describes why one input field is invalid. Field is the name of the field as the API calls it, for a list input prefixed by the position of the item, for example "ads[2].price_cents".
type FieldError struct {
	Field   string
	Message string
}

// ValidationError lists every invalid field of an input, so a caller can fix them all in one go instead of one request per mistake.
type ValidationError struct {
	Fields []FieldError
}

// Error implements the error interface.
func (e *ValidationError) Error() string {
	parts := make([]string, 0, len(e.Fields))

	for _, f := range e.Fields {
		parts = append(parts, f.Field+": "+f.Message)
	}

	return ErrInvalidInput.Error() + ": " + strings.Join(parts, "; ")
}

// Is reports whether target is ErrInvalidInput.
func (e *ValidationError) Is(target error) bool { return target == ErrInvalidInput }

// ValidateNewAd checks the data of an ad about to be created. It returns a *ValidationError listing every invalid field, or nil.
func ValidateNewAd(priceCents int64, photoURL string) error {
	invalidFields := FindInvalidFields(priceCents, photoURL)
	if len(invalidFields) == 0 {
		return nil
	}

	return &ValidationError{Fields: invalidFields}
}

// FindInvalidFields returns what is wrong with the data of an ad about to be created, one FieldError per invalid field. It enforces only the rules listed in docs/DECISIONS.md.
func FindInvalidFields(priceCents int64, photoURL string) []FieldError {
	var invalidFields []FieldError

	if priceCents < 0 {
		invalidFields = append(invalidFields, FieldError{Field: "price_cents", Message: "must not be negative"})
	}

	if parsed, err := url.Parse(photoURL); err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		invalidFields = append(invalidFields, FieldError{Field: "photo_url", Message: "must be an absolute http or https URL"})
	}

	return invalidFields
}
