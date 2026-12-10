// Package problem writes error responses as RFC 9457 problem details (application/problem+json), so every failure of the API has the same readable, machine-friendly shape.
package problem

import (
	"encoding/json"
	"net/http"
)

const (
	// ContentType is the media type of a problem details document.
	ContentType = "application/problem+json"
	// HeaderRequestID is the header carrying the identifier of a request, echoed in every problem so a caller can quote it when reporting an issue.
	HeaderRequestID = "X-Request-ID"
)

// Field describes what is wrong with one input field.
type Field struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

type document struct {
	Title     string  `json:"title"`
	Status    int     `json:"status"`
	Code      string  `json:"code"`
	Detail    string  `json:"detail,omitempty"`
	RequestID string  `json:"request_id,omitempty"`
	Errors    []Field `json:"errors,omitempty"`
}

// Write answers with the given status and a problem details body. code is a stable, machine-readable identifier clients can switch on, detail is a human-readable explanation and fields lists the invalid input fields, if any.
func Write(rw http.ResponseWriter, status int, code, detail string, fields ...Field) {
	rw.Header().Set("Content-Type", ContentType)
	rw.Header().Set("X-Content-Type-Options", "nosniff")
	rw.WriteHeader(status)

	_ = json.NewEncoder(rw).Encode(document{
		Title:     http.StatusText(status),
		Status:    status,
		Code:      code,
		Detail:    detail,
		RequestID: rw.Header().Get(HeaderRequestID),
		Errors:    fields,
	})
}
