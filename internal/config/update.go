package config

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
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
	l := parseSemVer(latest)
	c := parseSemVer(current)
	if l[0] == 0 && l[1] == 0 && l[2] == 0 {
		return false
	}
	for i := 0; i < 3; i++ {
		if l[i] > c[i] {
			return true
		}
		if l[i] < c[i] {
			return false
		}
	}
	return false
}

func parseSemVer(v string) [3]int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	parts := strings.Split(v, ".")
	var out [3]int
	for i := 0; i < 3 && i < len(parts); i++ {
		n, err := strconv.Atoi(parts[i])
		if err == nil && n >= 0 {
			out[i] = n
		}
	}
	return out
}
