package resolve

import (
	"context"
	"errors"
	"fmt"
)

// FetchError classifies fetch failures for audit / UI.
type FetchError struct {
	Code    string // not_found|forbidden|external|empty_glob|not_scanned|other
	Message string
}

func (e *FetchError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return e.Code
}

func ErrNotFound(msg string) error  { return &FetchError{Code: "not_found", Message: msg} }
func ErrForbidden(msg string) error { return &FetchError{Code: "forbidden", Message: msg} }
func ErrExternal(msg string) error  { return &FetchError{Code: "external", Message: msg} }
func ErrNotScanned(msg string) error {
	return &FetchError{Code: "not_scanned", Message: msg}
}
func ErrEmptyGlob(pattern string) error {
	return &FetchError{Code: "empty_glob", Message: fmt.Sprintf("local glob matched nothing: %s", pattern)}
}

func IsNotFound(err error) bool {
	var fe *FetchError
	return errors.As(err, &fe) && fe.Code == "not_found"
}
func IsForbidden(err error) bool {
	var fe *FetchError
	return errors.As(err, &fe) && fe.Code == "forbidden"
}
func IsExternal(err error) bool {
	var fe *FetchError
	return errors.As(err, &fe) && fe.Code == "external"
}
func IsEmptyGlob(err error) bool {
	var fe *FetchError
	return errors.As(err, &fe) && fe.Code == "empty_glob"
}
func IsNotScanned(err error) bool {
	var fe *FetchError
	return errors.As(err, &fe) && fe.Code == "not_scanned"
}

// IsAbort reports context cancel/deadline or an explicit not_scanned fetch error.
func IsAbort(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	return IsNotScanned(err)
}

func FetchCode(err error) string {
	var fe *FetchError
	if errors.As(err, &fe) {
		return fe.Code
	}
	return "other"
}
