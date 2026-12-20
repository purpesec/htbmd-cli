package service

import (
	"errors"
	"fmt"
	"strings"

	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/config"
	"github.com/purpesec/htbmd-cli/internal/labs"
)

var (
	ErrMissingCookie = errors.New("HTB_COOKIES required for Academy progress")
	ErrMissingToken  = errors.New("HTB_LABS_TOKEN not configured")
)

// Progress retains successful data when only one provider is unavailable.
// Diagnostics are printed separately from the CLI's JSON report.
type Progress struct {
	Academy    *academy.ProgressReport `json:"academy,omitempty"`
	Labs       *labs.ProgressReport    `json:"labs,omitempty"`
	AcademyErr error                   `json:"-"`
	LabsErr    error                   `json:"-"`
}

func LoadProgress(settings config.Settings, mode string) Progress {
	var result Progress
	if mode == "academy" || mode == "all" {
		result.Academy, result.AcademyErr = academyProgress(settings.Cookies)
	}
	if mode == "labs" || mode == "all" {
		result.Labs, result.LabsErr = labsProgress(settings.LabsToken)
	}
	return result
}

func academyProgress(cookies string) (*academy.ProgressReport, error) {
	if strings.TrimSpace(cookies) == "" {
		return nil, ErrMissingCookie
	}
	client, err := academy.NewClient(cookies)
	if err != nil {
		return nil, fmt.Errorf("initializing Academy client: %w", err)
	}
	rep, err := academy.FetchProgress(client)
	if err != nil {
		return nil, fmt.Errorf("fetching Academy progress: %w", err)
	}
	return &rep, nil
}

func labsProgress(token string) (*labs.ProgressReport, error) {
	if strings.TrimSpace(token) == "" {
		return nil, ErrMissingToken
	}
	client, err := labs.NewClient(token)
	if err != nil {
		return nil, fmt.Errorf("initializing HTB Labs client: %w", err)
	}
	rep, err := labs.FetchProgress(client)
	if err != nil {
		return nil, fmt.Errorf("fetching HTB Labs progress: %w", err)
	}
	return &rep, nil
}
