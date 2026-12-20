package config

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

const npmLatestURL = "https://registry.npmjs.org/htb2md/latest"

// CheckLatestVersion queries npmjs.com (3s timeout) and returns the latest version string
// ONLY if it is strictly newer than currentVersion. Returns "" on dev builds, up-to-date, or errors.
func CheckLatestVersion(currentVersion string) string {
	return CheckLatestVersionFrom(npmLatestURL, currentVersion)
}

// CheckLatestVersionFrom is the URL-injectable variant for unit tests.
func CheckLatestVersionFrom(endpoint, currentVersion string) string {
	cur := strings.TrimPrefix(strings.TrimSpace(currentVersion), "v")
	if cur == "" || cur == "dev" {
		return ""
	}
	client := &http.Client{Timeout: 3 * time.Second}
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var payload struct {
		Version string `json:"version"`
	}
	if json.NewDecoder(resp.Body).Decode(&payload) != nil {
		return ""
	}
	latest := strings.TrimPrefix(strings.TrimSpace(payload.Version), "v")
	if IsNewerVersion(latest, cur) {
		return latest
	}
	return ""
}

// IsNewerVersion reports whether SemVer `latest` is strictly greater than `current`.
func IsNewerVersion(latest, current string) bool {
	l := "v" + strings.TrimPrefix(strings.TrimSpace(latest), "v")
	c := "v" + strings.TrimPrefix(strings.TrimSpace(current), "v")
	return semver.IsValid(l) && semver.IsValid(c) && semver.Compare(l, c) > 0
}
