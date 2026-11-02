package provider

import (
	"context"
	"errors"
	"strings"
)

// Category groups provider errors. It is safe to show and log.
type Category string

const (
	NotFound     Category = "not_found"
	Unauthorized Category = "unauthorized"
	Unavailable  Category = "unavailable"
	Invalid      Category = "invalid"
)

// ErrNotImplemented is returned by providers that are not built yet.
var ErrNotImplemented = errors.New("provider not implemented yet")

// Error is a categorized provider error. Its message is built only from the
// category, provider, operation, key and a fixed detail, so it never carries a
// value or text from a provider response. The cause is kept for errors.As and
// errors.Is and is never printed.
type Error struct {
	Category Category
	Provider string
	Op       string
	Key      string
	// Detail is fixed text written by Rotaseer. Never put provider output here.
	Detail string
	cause  error
}

// NewError builds a categorized error.
func NewError(category Category, providerName, op, key string, cause error) *Error {
	return &Error{Category: category, Provider: providerName, Op: op, Key: key, cause: cause}
}

// WithDetail adds fixed text to the message and returns the error.
func (e *Error) WithDetail(detail string) *Error {
	e.Detail = detail
	return e
}

func (e *Error) Error() string {
	var b strings.Builder
	if e.Provider != "" {
		b.WriteString(e.Provider)
		b.WriteString(" ")
	}
	if e.Op != "" {
		b.WriteString(e.Op)
	} else {
		b.WriteString("request")
	}
	if e.Key != "" {
		b.WriteString(" ")
		b.WriteString(e.Key)
	}
	b.WriteString(": ")
	b.WriteString(string(e.Category))
	if e.Detail != "" {
		b.WriteString(", ")
		b.WriteString(e.Detail)
	}
	return b.String()
}

func (e *Error) Unwrap() error { return e.cause }

// CategoryOf returns the category of any error. Unknown errors count as unavailable.
func CategoryOf(err error) Category {
	if err == nil {
		return ""
	}
	var providerErr *Error
	if errors.As(err, &providerErr) {
		return providerErr.Category
	}
	if errors.Is(err, ErrNotImplemented) {
		return Invalid
	}
	return Unavailable
}

// SafeMessage returns text that can go in a status, an event or a log. For an
// error that is not an *Error it returns only the category.
func SafeMessage(err error) string {
	if err == nil {
		return ""
	}
	var providerErr *Error
	if errors.As(err, &providerErr) {
		return providerErr.Error()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "request timed out: unavailable"
	}
	if errors.Is(err, ErrNotImplemented) {
		return "provider not implemented yet: invalid"
	}
	return "request failed: " + string(CategoryOf(err))
}

// CategoryForStatus maps an HTTP status code to a category.
func CategoryForStatus(code int) Category {
	switch {
	case code == 404 || code == 410:
		return NotFound
	case code == 401 || code == 403:
		return Unauthorized
	case code == 429 || code >= 500:
		return Unavailable
	case code >= 400:
		return Invalid
	default:
		return Unavailable
	}
}

// IsNotFound reports if err is a not_found error.
func IsNotFound(err error) bool { return CategoryOf(err) == NotFound }
