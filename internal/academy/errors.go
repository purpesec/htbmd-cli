package academy

import (
	"errors"
	"fmt"
	"net/http"
)

var (
	ErrUnauthorized = errors.New("unauthorized")
	ErrRateLimited  = errors.New("rate limited")
	ErrUnknownPrice = errors.New("no confirmed price")
	ErrIncomplete   = errors.New("incomplete module")
)

// ErrModuleLockedPaid is returned when a module is locked and requires Cubes.
type ErrModuleLockedPaid struct {
	ModuleID   string
	ModuleName string
	Cubes      int
}

func (e *ErrModuleLockedPaid) Error() string {
	return fmt.Sprintf("module %q (ID %s) is locked and requires %d Cubes; unlock it in HTB Academy first", e.ModuleName, e.ModuleID, e.Cubes)
}

type HTTPStatusError struct {
	StatusCode int
	Resource   string
	Message    string
}

func (e *HTTPStatusError) Error() string { return e.Message }

func (e *HTTPStatusError) Is(target error) bool {
	return (target == ErrUnauthorized && e.StatusCode == http.StatusUnauthorized) ||
		(target == ErrRateLimited && e.StatusCode == http.StatusTooManyRequests)
}

func apiStatusError(code int, resource string) *HTTPStatusError {
	err := &HTTPStatusError{StatusCode: code, Resource: resource}
	switch code {
	case http.StatusUnauthorized:
		err.Message = "HTTP 401: HTB Academy rejected the session. Update HTB_COOKIES via Ctrl-E."
	case http.StatusForbidden:
		err.Message = fmt.Sprintf("HTTP 403: HTB Academy denied access to %s. Module may be locked or require Cubes.", resource)
	case http.StatusTooManyRequests:
		err.Message = fmt.Sprintf("HTTP 429: HTB Academy rate limit reached for %s. Try again later.", resource)
	default:
		err.Message = fmt.Sprintf("could not fetch %s from HTB Academy (HTTP %d)", resource, code)
	}
	return err
}
