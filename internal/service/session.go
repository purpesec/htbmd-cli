package service

import (
	"crypto/sha256"
	"fmt"

	"github.com/purpesec/htbmd-cli/internal/auth"
	"github.com/purpesec/htbmd-cli/internal/config"
)

func CatalogueSessionKey(cookies string, forcePublic bool) string {
	if forcePublic || cookies == "" {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(cookies)))
}

// WithLogin always replaces both credentials. An Academy-only login must not
// inherit a Labs token from the previous account.
func WithLogin(current config.Settings, login auth.LoginResult) config.Settings {
	current.Cookies, current.LabsToken = login.AcademyCookies, login.LabsToken
	return current
}
