package academy

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

func readXSRFToken(client *http.Client, baseURL string) string {
	if client.Jar == nil {
		return ""
	}
	u, err := url.Parse(baseURL)
	if err != nil {
		return ""
	}
	for _, c := range client.Jar.Cookies(u) {
		if c.Name == "XSRF-TOKEN" && c.Value != "" {
			if decoded, err := url.QueryUnescape(c.Value); err == nil {
				return decoded
			}
			return c.Value
		}
	}
	return ""
}

func refreshCSRFCookie(ctx context.Context, client *http.Client, baseURL string) string {
	base := strings.TrimRight(baseURL, "/")
	for _, ep := range []string{base + "/api/v2/csrf-cookie", base + "/sanctum/csrf-cookie"} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, ep, nil)
		if err != nil {
			continue
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Referer", base+"/app/dashboard")
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		if token := readXSRFToken(client, base); token != "" {
			return token
		}
	}
	return readXSRFToken(client, base)
}

func unlockModule(ctx context.Context, client *http.Client, baseURL, moduleID string) error {
	unlockMu.Lock()
	defer unlockMu.Unlock()

	base := strings.TrimRight(baseURL, "/")
	token := readXSRFToken(client, base)
	if token == "" {
		token = refreshCSRFCookie(ctx, client, base)
	}
	unlockURL := fmt.Sprintf("%s/api/v2/modules/%s/unlock", base, moduleID)
	referer := fmt.Sprintf("%s/app/module/%s", base, moduleID)

	for attempt := 0; attempt < 2; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, unlockURL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Origin", base)
		req.Header.Set("Referer", referer)
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
		if token != "" {
			req.Header.Set("X-XSRF-TOKEN", token)
		}

		resp, err := client.Do(req)
		if err != nil {
			return fmt.Errorf("could not unlock module %s: %w", moduleID, err)
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return nil
		}
		if resp.StatusCode == 419 && attempt == 0 {
			token = refreshCSRFCookie(ctx, client, base)
			continue
		}
		if resp.StatusCode == http.StatusUnauthorized {
			return &HTTPStatusError{
				StatusCode: http.StatusUnauthorized,
				Resource:   "module unlock",
				Message:    "HTTP 401: HTB Academy rejected the session while unlocking module.",
			}
		}
		var payload struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(body, &payload) == nil && strings.TrimSpace(payload.Message) != "" {
			return fmt.Errorf("could not unlock module %s (HTTP %d: %s)", moduleID, resp.StatusCode, strings.TrimSpace(payload.Message))
		}
		return fmt.Errorf("could not unlock module %s (HTTP %d)", moduleID, resp.StatusCode)
	}
	return fmt.Errorf("could not unlock module %s after CSRF refresh", moduleID)
}

// VerifySession checks whether cookies authenticate against /api/v2/user and returns the username.
func VerifySession(cookies string) (string, error) {
	return VerifySessionWithBase(cookies, BaseURL)
}

// VerifySessionWithBase is the base-URL-injectable variant of VerifySession for tests.
func VerifySessionWithBase(cookies, baseURL string) (string, error) {
	client, err := NewClient(cookies)
	if err != nil {
		return "", err
	}
	base := strings.TrimRight(baseURL, "/")
	var resp struct {
		Data struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := getJSON(client, base+"/api/v2/user", base+"/app/dashboard", "academy user profile", &resp); err != nil {
		return "", err
	}
	if strings.TrimSpace(resp.Data.Name) == "" {
		return "", fmt.Errorf("session did not return an authenticated user")
	}
	return strings.TrimSpace(resp.Data.Name), nil
}
