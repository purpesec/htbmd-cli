package tui

import (
	"time"

	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/auth"
	"github.com/purpesec/htbmd-cli/internal/labs"
)

// Bubble Tea messages
type catalogueLoadedMsg struct {
	requestID uint64
	modules   []academy.Module
	usedAuth  bool
	warning   string
	err       error
}

type pathsLoadedMsg struct {
	sessionID uint64
	paths     []academy.PathSummary
	err       error
}

type statsLoadedMsg struct {
	requestID uint64
	mode      string
	content   string
	err       error
}

type dlTickMsg time.Time

type loginEventMsg struct {
	status string
	done   bool
	result auth.LoginResult
	err    error
}

type updateAvailableMsg struct {
	latest string
}

type creatorCatalogLoadedMsg struct {
	catalog labs.CreatorCatalog
}
