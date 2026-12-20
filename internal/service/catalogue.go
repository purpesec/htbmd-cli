// Package service coordinates API calls and session policy shared by the CLI and TUI.
package service

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/purpesec/htbmd-cli/internal/academy"
)

// Catalogue separates a usable public snapshot from errors that prevent loading it.
type Catalogue struct {
	Modules  []academy.Module
	UsedAuth bool
	Warning  error
}

func LoadCatalogue(cookies string, forcePublic, costs bool) (Catalogue, error) {
	var auth *http.Client
	var err error
	if !forcePublic && strings.TrimSpace(cookies) != "" {
		auth, err = academy.NewClient(cookies)
	}
	result, loadErr := FetchCatalogue(academy.NewPublicClient(), auth, costs)
	if err != nil {
		result.Warning = errors.Join(fmt.Errorf("using public catalogue: %w", err), result.Warning)
	}
	return result, loadErr
}

// FetchCatalogue reuses the clients of an existing download session.
func FetchCatalogue(public, auth *http.Client, costs bool) (Catalogue, error) {
	var result Catalogue
	if auth != nil {
		mods, err := academy.FetchAuthenticatedCatalogue(auth)
		if err == nil {
			return Catalogue{Modules: mods, UsedAuth: true}, nil
		}
		result.Warning = fmt.Errorf("using public catalogue: %w", err)
	}
	mods, err := academy.FetchPublicCatalogue(public)
	if err != nil {
		return result, err
	}
	if costs {
		if err := academy.AddPublicCosts(public, mods); err != nil {
			result.Warning = errors.Join(result.Warning, fmt.Errorf("missing public costs: %w", err))
		}
	}
	result.Modules = mods
	return result, nil
}
