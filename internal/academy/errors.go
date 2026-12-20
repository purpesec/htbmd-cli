package academy

import (
	"errors"
	"fmt"
	"net/http"
)

// ErrUnauthorized indicates an expired or rejected htb_academy_session cookie.
var ErrUnauthorized = errors.New("unauthorized")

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
	return target == ErrUnauthorized && e.StatusCode == http.StatusUnauthorized
}
