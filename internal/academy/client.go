package academy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/purpesec/htbmd-cli/internal/config"
	"golang.org/x/net/publicsuffix"
)

const (
	BaseURL        = "https://academy.hackthebox.com"
	browserUA      = "Mozilla/5.0 (X11; Linux x86_64; rv:128.0) Gecko/20100101 Firefox/128.0"
	maxAPIInflight = 6
)

var (
	apiSem   = make(chan struct{}, maxAPIInflight)
	unlockMu sync.Mutex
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

type userAgentTransport struct {
	Transport http.RoundTripper
	UserAgent string
}

func (ua *userAgentTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", ua.UserAgent)
	}
	return ua.Transport.RoundTrip(req)
}

// NewClient builds an authenticated HTTP client for HTB Academy API calls.
func NewClient(cookies string) (*http.Client, error) {
	sessionCookies, err := config.ParseSessionCookies(cookies)
	if err != nil {
		return nil, err
	}
	baseTransport := http.DefaultTransport.(*http.Transport).Clone()
	baseTransport.MaxIdleConns = 32
	baseTransport.MaxIdleConnsPerHost = 16
	baseTransport.IdleConnTimeout = 60 * time.Second

	jar, err := cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
	if err != nil {
		return nil, err
	}
	u, _ := url.Parse(BaseURL)
	jar.SetCookies(u, sessionCookies)
	return &http.Client{
		Timeout:   90 * time.Second,
		Jar:       jar,
		Transport: &userAgentTransport{Transport: baseTransport, UserAgent: browserUA},
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}, nil
}

// NewPublicClient builds an unauthenticated HTTP client restricted to academy.hackthebox.com.
func NewPublicClient() *http.Client {
	return &http.Client{
		Timeout: 20 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 || !IsAcademyURL(req.URL) {
				return fmt.Errorf("refusing catalogue redirect")
			}
			return nil
		},
	}
}

// IsAcademyURL reports whether u is an HTTPS URL on academy.hackthebox.com without userinfo.
func IsAcademyURL(u *url.URL) bool {
	return u.Scheme == "https" && strings.EqualFold(u.Host, "academy.hackthebox.com") && u.User == nil
}

func getJSON(client *http.Client, apiURL, refererURL, resource string, result any) error {
	return getJSONContext(context.Background(), client, apiURL, refererURL, resource, result)
}

func getJSONContext(ctx context.Context, client *http.Client, apiURL, refererURL, resource string, result any) error {
	const maxAttempts = 4
	for attempt := 0; attempt < maxAttempts; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
		if refererURL != "" {
			req.Header.Set("Referer", refererURL)
		}

		select {
		case apiSem <- struct{}{}:
		case <-ctx.Done():
			return ctx.Err()
		}
		resp, err := client.Do(req)
		if err != nil {
			<-apiSem
			return fmt.Errorf("could not fetch %s: %w", resource, err)
		}

		if resp.StatusCode == http.StatusTooManyRequests && attempt < maxAttempts-1 {
			wait := retryDelay(resp.Header.Get("Retry-After"), attempt)
			resp.Body.Close()
			<-apiSem
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return ctx.Err()
			}
			continue
		}

		switch resp.StatusCode {
		case http.StatusOK:
			decodeErr := json.NewDecoder(resp.Body).Decode(result)
			resp.Body.Close()
			<-apiSem
			if decodeErr != nil {
				return fmt.Errorf("HTB Academy did not return valid JSON for %s: %w", resource, decodeErr)
			}
			return nil
		case http.StatusUnauthorized:
			resp.Body.Close()
			<-apiSem
			return &HTTPStatusError{
				StatusCode: http.StatusUnauthorized,
				Resource:   resource,
				Message:    "HTTP 401: HTB Academy rejected the session. Update HTB_COOKIES via Ctrl-E.",
			}
		case http.StatusForbidden:
			resp.Body.Close()
			<-apiSem
			return &HTTPStatusError{
				StatusCode: http.StatusForbidden,
				Resource:   resource,
				Message:    fmt.Sprintf("HTTP 403: HTB Academy denied access to %s. Module may be locked or require Cubes.", resource),
			}
		default:
			code := resp.StatusCode
			resp.Body.Close()
			<-apiSem
			return &HTTPStatusError{
				StatusCode: code,
				Resource:   resource,
				Message:    fmt.Sprintf("could not fetch %s from HTB Academy (HTTP %d)", resource, code),
			}
		}
	}
	return fmt.Errorf("could not fetch %s from HTB Academy after retries", resource)
}

func retryDelay(retryAfter string, attempt int) time.Duration {
	if secs, err := strconv.Atoi(strings.TrimSpace(retryAfter)); err == nil && secs > 0 {
		if secs > 10 {
			secs = 10
		}
		return time.Duration(secs) * time.Second
	}
	return time.Duration(attempt+1) * 2 * time.Second
}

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

// A missing or unrecognised price must never be interpreted as free. Unlike
// progress fields, prices cannot be rounded, negative or percentages.
type cubePrice struct {
	value *int
}

func (p *cubePrice) UnmarshalJSON(raw []byte) error {
	p.value = nil
	var number json.Number
	if err := json.Unmarshal(raw, &number); err != nil {
		return nil
	}
	n, err := strconv.ParseUint(number.String(), 10, strconv.IntSize-1)
	if err == nil {
		v := int(n)
		p.value = &v
	}
	return nil
}

func (p cubePrice) free() bool { return p.value != nil && *p.value == 0 }

// FlexInt decodes a JSON integer, float (rounded), or quoted numeric string.
type FlexInt int

func (f *FlexInt) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*f = 0
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return nil
		}
		s = strings.TrimSuffix(strings.TrimSpace(s), "%")
		if v, err := strconv.ParseFloat(s, 64); err == nil {
			*f = FlexInt(math.Round(v))
		}
		return nil
	}
	var v float64
	if err := json.Unmarshal(trimmed, &v); err == nil {
		*f = FlexInt(math.Round(v))
	}
	return nil
}

// FlexFloat decodes a JSON number or quoted numeric string.
type FlexFloat float64

func (f *FlexFloat) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*f = 0
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return nil
		}
		s = strings.TrimSuffix(strings.TrimSpace(s), "%")
		if v, err := strconv.ParseFloat(s, 64); err == nil {
			*f = FlexFloat(v)
		}
		return nil
	}
	var v float64
	if err := json.Unmarshal(trimmed, &v); err == nil {
		*f = FlexFloat(v)
	}
	return nil
}

// FlexCategory decodes a string or object with title/name.
type FlexCategory string

func (c *FlexCategory) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*c = ""
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err == nil {
			*c = FlexCategory(strings.TrimSpace(s))
		}
		return nil
	}
	var obj struct {
		Title string `json:"title"`
		Name  string `json:"name"`
	}
	if json.Unmarshal(trimmed, &obj) == nil {
		if obj.Title != "" {
			*c = FlexCategory(strings.TrimSpace(obj.Title))
		} else {
			*c = FlexCategory(strings.TrimSpace(obj.Name))
		}
	}
	return nil
}

// FlexLabel decodes a string, number, or object with title/name.
type FlexLabel string

func (l *FlexLabel) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*l = ""
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err == nil {
			*l = FlexLabel(strings.TrimSpace(s))
		}
		return nil
	}
	if trimmed[0] == '{' {
		var obj struct {
			Title string `json:"title"`
			Name  string `json:"name"`
		}
		if json.Unmarshal(trimmed, &obj) == nil {
			if obj.Title != "" {
				*l = FlexLabel(strings.TrimSpace(obj.Title))
			} else {
				*l = FlexLabel(strings.TrimSpace(obj.Name))
			}
		}
		return nil
	}
	*l = FlexLabel(string(trimmed))
	return nil
}
