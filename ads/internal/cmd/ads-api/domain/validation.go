package domain

import (
	"errors"
	"net/url"
	"strings"
)

var ErrInvalidInput = errors.New("invalid input")

// FieldError says why one field is invalid, named as in the API, e.g. "ads[2].price_cents".
type FieldError struct {
	Field   string
	Message string
}

type ValidationError struct {
	Fields []FieldError
}

func (e *ValidationError) Error() string {
	parts := make([]string, 0, len(e.Fields))

	for _, f := range e.Fields {
		parts = append(parts, f.Field+": "+f.Message)
	}

	return ErrInvalidInput.Error() + ": " + strings.Join(parts, "; ")
}

func (e *ValidationError) Is(target error) bool { return target == ErrInvalidInput }

func ValidateNewAd(priceCents int64, photoURL string) error {
	invalidFields := FindInvalidFields(priceCents, photoURL)
	if len(invalidFields) == 0 {
		return nil
	}

	return &ValidationError{Fields: invalidFields}
}

// FindInvalidFields enforces only the rules listed in docs/DECISIONS.md.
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
