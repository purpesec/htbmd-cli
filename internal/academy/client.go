package academy

import (
	"context"
	"encoding/json"
	"fmt"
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
