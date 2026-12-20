package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/labs"
	"github.com/purpesec/htbmd-cli/internal/markdown"
	"golang.org/x/net/websocket"
)

const (
	AcademyLoginURL = "https://academy.hackthebox.com/login"
	LabsSettingsURL = "https://app.hackthebox.com/profile/settings"
	labsLoginURL    = "https://app.hackthebox.com/login"
	labsHomeURL     = "https://app.hackthebox.com/home"
)

// LoginResult holds credentials captured from a single unified HTB browser login.
type LoginResult struct {
	BrowserName    string
	AcademyCookies string
	AcademyUser    string
	LabsToken      string
	LabsUser       string
	LabsNote       string
}

// Options customizes browser login timings and verifiers (mainly for tests).
type Options struct {
	AcademyTimeout time.Duration
	LabsTimeout    time.Duration
	VerifyAcademy  func(cookies string) (string, error)
	VerifyLabs     func(token string) (string, error)
	OnStatus       func(status string)
}

var ErrNoDisplay = errors.New("browser login requires a graphical session (DISPLAY or WAYLAND_DISPLAY); use -config for manual access")
var ErrBrowserStartup = errors.New("could not start the login browser")

// LoginBrowser checks the requirements for interactive login only. Headless
// PDF rendering can still use Chromium. A custom launcher can provide a display.
func LoginBrowser() (name, path string, err error) {
	if runtime.GOOS == "linux" && strings.TrimSpace(os.Getenv("DISPLAY")) == "" &&
		strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) == "" &&
		strings.TrimSpace(os.Getenv("HTB_BROWSER")) == "" {
		return "", "", ErrNoDisplay
	}
	name, path = markdown.FindChromiumBrowser()
	if path == "" {
		return "", "", fmt.Errorf("%w: no Chromium-based browser found; set HTB_BROWSER or use -config for manual access", ErrBrowserStartup)
	}
	return name, path, nil
}

// BrowserLogin opens a visible Chromium-based browser (Brave/Edge/Chrome/Chromium)
// pointed at HTB's unified login, waits for the user to sign in, captures the
// verified HTB Academy session cookies, and then automatically visits HTB Labs
// via the same SSO session to capture the HTB Labs API v4 Bearer token as well.
func BrowserLogin(ctx context.Context, opts Options) (LoginResult, error) {
	if err := ctx.Err(); err != nil {
		return LoginResult{}, err
	}
	browserName, browserPath, err := LoginBrowser()
	if err != nil {
		return LoginResult{}, err
	}

	opts = applyDefaults(opts)
	emit := func(msg string) {
		if opts.OnStatus != nil {
			opts.OnStatus(msg)
		}
	}

	port, err := pickFreePort()
	if err != nil {
		return LoginResult{}, fmt.Errorf("failed to allocate local CDP port: %w", err)
	}

	profileDir, err := os.MkdirTemp("", "htb2md-sso-*")
	if err != nil {
		return LoginResult{}, fmt.Errorf("failed to create temporary browser profile: %w", err)
	}
	defer func() {
		time.Sleep(250 * time.Millisecond)
		_ = os.RemoveAll(profileDir)
	}()

	emit(fmt.Sprintf("Launching %s for HTB unified SSO login...", browserName))
	args := []string{
		fmt.Sprintf("--remote-debugging-port=%d", port),
		fmt.Sprintf("--remote-allow-origins=http://127.0.0.1:%d", port),
		fmt.Sprintf("--user-data-dir=%s", profileDir),
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-default-apps",
		"--window-size=1120,820",
		AcademyLoginURL,
	}
	cmd := exec.Command(browserPath, args...)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return LoginResult{}, fmt.Errorf("%w (%s): %w", ErrBrowserStartup, browserName, err)
	}

	procDone := make(chan error, 1)
	go func() {
		procDone <- cmd.Wait()
	}()
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}()

	wsURL, err := waitForCDPTarget(ctx, port, procDone, 18*time.Second)
	if err != nil {
		if ctx.Err() != nil {
			return LoginResult{}, ctx.Err()
		}
		return LoginResult{}, fmt.Errorf("%w: %w", ErrBrowserStartup, err)
	}

	res, err := runCDPLogin(ctx, wsURL, fmt.Sprintf("http://127.0.0.1:%d", port), procDone, opts)
	res.BrowserName = browserName
	return res, err
}

func applyDefaults(opts Options) Options {
	if opts.AcademyTimeout <= 0 {
		opts.AcademyTimeout = 5 * time.Minute
	}
	if opts.LabsTimeout <= 0 {
		opts.LabsTimeout = 22 * time.Second
	}
	if opts.VerifyAcademy == nil {
		opts.VerifyAcademy = academy.VerifySession
	}
	if opts.VerifyLabs == nil {
		opts.VerifyLabs = labs.VerifyToken
	}
	return opts
}

func pickFreePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port, nil
}

type cdpTarget struct {
	ID                   string `json:"id"`
	Type                 string `json:"type"`
	URL                  string `json:"url"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}

func waitForCDPTarget(ctx context.Context, port int, procDone <-chan error, timeout time.Duration) (string, error) {
	client := &http.Client{Timeout: 2 * time.Second}
	endpoint := fmt.Sprintf("http://127.0.0.1:%d/json/list", port)
	deadline := time.Now().Add(timeout)

	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case err := <-procDone:
			if err != nil {
				return "", fmt.Errorf("browser failed to start: %w", err)
			}
			return "", errors.New("browser closed before login started")
		default:
		}

		resp, err := client.Get(endpoint)
		if err == nil {
			body, readErr := io.ReadAll(resp.Body)
			resp.Body.Close()
			if readErr == nil && resp.StatusCode == http.StatusOK {
				var targets []cdpTarget
				if json.Unmarshal(body, &targets) == nil {
					for _, t := range targets {
						if t.Type == "page" && t.WebSocketDebuggerURL != "" {
							return t.WebSocketDebuggerURL, nil
						}
					}
					for _, t := range targets {
						if t.WebSocketDebuggerURL != "" {
							return t.WebSocketDebuggerURL, nil
						}
					}
				}
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	return "", fmt.Errorf("timed out waiting for browser DevTools endpoint on port %d", port)
}

// cdpClient is a lightweight concurrent Chrome DevTools Protocol client over WebSocket.
type cdpClient struct {
	ws        *websocket.Conn
	writeMu   sync.Mutex
	nextID    atomic.Int64
	pendingMu sync.Mutex
	pending   map[int64]chan cdpResponse
	tokenCh   chan string
	closed    chan struct{}
	closeOnce sync.Once
}

type cdpRequest struct {
	ID     int64          `json:"id"`
	Method string         `json:"method"`
	Params map[string]any `json:"params,omitempty"`
}

type cdpResponse struct {
	ID     int64           `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type cdpCookie struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Domain string `json:"domain"`
	Path   string `json:"path"`
}

func dialCDP(wsURL, origin string) (*cdpClient, error) {
	cfg, err := websocket.NewConfig(wsURL, origin)
	if err != nil {
		return nil, err
	}
	ws, err := websocket.DialConfig(cfg)
	if err != nil {
		return nil, err
	}
	c := &cdpClient{
		ws:      ws,
		pending: make(map[int64]chan cdpResponse),
		tokenCh: make(chan string, 32),
		closed:  make(chan struct{}),
	}
	go c.readLoop()
	return c, nil
}

func (c *cdpClient) Close() {
	c.closeOnce.Do(func() {
		close(c.closed)
		_ = c.ws.Close()
	})
}

func (c *cdpClient) readLoop() {
	defer c.Close()
	for {
		var raw string
		if err := websocket.Message.Receive(c.ws, &raw); err != nil {
			return
		}
		var msg cdpResponse
		if json.Unmarshal([]byte(raw), &msg) != nil {
			continue
		}
		if msg.ID > 0 {
			c.pendingMu.Lock()
			ch := c.pending[msg.ID]
			delete(c.pending, msg.ID)
			c.pendingMu.Unlock()
			if ch != nil {
				ch <- msg
			}
			continue
		}
		if msg.Method == "Network.requestWillBeSent" && len(msg.Params) > 0 {
			if tok := extractBearerFromNetworkEvent(msg.Params); tok != "" {
				select {
				case c.tokenCh <- tok:
				default:
				}
			}
		}
	}
}

func (c *cdpClient) call(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	id := c.nextID.Add(1)
	ch := make(chan cdpResponse, 1)
	c.pendingMu.Lock()
	c.pending[id] = ch
	c.pendingMu.Unlock()

	defer func() {
		c.pendingMu.Lock()
		delete(c.pending, id)
		c.pendingMu.Unlock()
	}()

	payload, err := json.Marshal(cdpRequest{ID: id, Method: method, Params: params})
	if err != nil {
		return nil, err
	}
	c.writeMu.Lock()
	err = websocket.Message.Send(c.ws, string(payload))
	c.writeMu.Unlock()
	if err != nil {
		return nil, err
	}

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.closed:
		return nil, errors.New("browser DevTools connection closed")
	case resp := <-ch:
		if resp.Error != nil {
			return nil, fmt.Errorf("CDP %s: %s", method, resp.Error.Message)
		}
		return resp.Result, nil
	case <-time.After(8 * time.Second):
		return nil, fmt.Errorf("CDP %s timed out", method)
	}
}

func (c *cdpClient) getAllCookies(ctx context.Context) ([]cdpCookie, error) {
	raw, err := c.call(ctx, "Network.getAllCookies", nil)
	if err != nil {
		// Fallback to Storage.getCookies if Network domain was reset during navigation.
		raw, err = c.call(ctx, "Storage.getCookies", nil)
		if err != nil {
			return nil, err
		}
	}
	var resp struct {
		Cookies []cdpCookie `json:"cookies"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	return resp.Cookies, nil
}

func (c *cdpClient) extractStorageTokens(ctx context.Context) []string {
	expr := `(() => {
		const found = [];
		const scan = (store) => {
			if (!store) return;
			for (let i = 0; i < store.length; i++) {
				const k = store.key(i) || "";
				const v = store.getItem(k) || "";
				if (v.startsWith("eyJ") && v.split(".").length === 3 && v.length > 40) {
					found.push(v);
				} else if (v.startsWith("{") && v.includes("eyJ")) {
					const m = v.match(/eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+/g);
					if (m) found.push(...m);
				}
			}
		};
		try { scan(window.localStorage); } catch (_) {}
		try { scan(window.sessionStorage); } catch (_) {}
		return JSON.stringify(found);
	})()`
	raw, err := c.call(ctx, "Runtime.evaluate", map[string]any{
		"expression":    expr,
		"returnByValue": true,
	})
	if err != nil {
		return nil
	}
	var resp struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
	}
	if json.Unmarshal(raw, &resp) != nil || resp.Result.Value == "" {
		return nil
	}
	var tokens []string
	_ = json.Unmarshal([]byte(resp.Result.Value), &tokens)
	return tokens
}

func extractBearerFromNetworkEvent(params json.RawMessage) string {
	var ev struct {
		Request struct {
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
		} `json:"request"`
	}
	if json.Unmarshal(params, &ev) != nil {
		return ""
	}
	u := strings.ToLower(ev.Request.URL)
	if !strings.Contains(u, "labs.hackthebox.com/api/") && !strings.Contains(u, "hackthebox.com/api/v4/") {
		return ""
	}
	for k, v := range ev.Request.Headers {
		if strings.EqualFold(k, "authorization") {
			val := strings.TrimSpace(v)
			if len(val) > 7 && strings.EqualFold(val[:7], "Bearer ") {
				return strings.TrimSpace(val[7:])
			}
		}
	}
	return ""
}

func buildAcademyCookieHeader(cookies []cdpCookie) (header string, sessionVal string) {
	var xsrf string
	for _, ck := range cookies {
		dom := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(ck.Domain)), ".")
		if dom != "academy.hackthebox.com" && !strings.HasSuffix(dom, ".academy.hackthebox.com") {
			continue
		}
		switch ck.Name {
		case "htb_academy_session":
			if ck.Value != "" {
				sessionVal = ck.Value
			}
		case "XSRF-TOKEN":
			if ck.Value != "" {
				xsrf = ck.Value
			}
		}
	}
	if sessionVal == "" {
		return "", ""
	}
	if xsrf != "" {
		return fmt.Sprintf("htb_academy_session=%s; XSRF-TOKEN=%s", sessionVal, xsrf), sessionVal
	}
	return "htb_academy_session=" + sessionVal, sessionVal
}

func extractLabsTokensFromCookies(cookies []cdpCookie) []string {
	var out []string
	for _, ck := range cookies {
		dom := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(ck.Domain)), ".")
		if !strings.HasSuffix(dom, "hackthebox.com") {
			continue
		}
		val := strings.TrimSpace(ck.Value)
		if decoded, err := url.QueryUnescape(val); err == nil && decoded != "" {
			val = decoded
		}
		if strings.HasPrefix(val, "eyJ") && strings.Count(val, ".") == 2 && len(val) > 40 {
			out = append(out, val)
		}
	}
	return out
}

// runCDPLogin runs the 2-phase unified SSO capture against an open CDP target.
func runCDPLogin(ctx context.Context, wsURL, origin string, procDone <-chan error, opts Options) (LoginResult, error) {
	cdp, err := dialCDP(wsURL, origin)
	if err != nil {
		return LoginResult{}, fmt.Errorf("failed to attach to browser DevTools: %w", err)
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = cdp.call(closeCtx, "Browser.close", nil)
		cancel()
		cdp.Close()
	}()

	emit := func(msg string) {
		if opts.OnStatus != nil {
			opts.OnStatus(msg)
		}
	}

	_, _ = cdp.call(ctx, "Network.enable", nil)
	_, _ = cdp.call(ctx, "Page.enable", nil)

	// --- Phase 1: Wait for authenticated HTB Academy session ---
	emit("Browser open -> Sign in to Hack The Box (Account SSO)...")
	acadDeadline := time.Now().Add(opts.AcademyTimeout)
	var lastSession string
	var lastVerifyAt time.Time
	var result LoginResult

	ticker := time.NewTicker(1200 * time.Millisecond)
	defer ticker.Stop()

	for result.AcademyCookies == "" {
		if time.Now().After(acadDeadline) {
			return result, fmt.Errorf("login timed out after %s; please try again", opts.AcademyTimeout.Round(time.Second))
		}
		select {
		case <-ctx.Done():
			return result, ctx.Err()
		case <-procDone:
			return result, fmt.Errorf("browser window was closed before login completed")
		case <-cdp.closed:
			return result, fmt.Errorf("browser was closed before login completed")
		case <-ticker.C:
			cookies, err := cdp.getAllCookies(ctx)
			if err != nil {
				continue
			}
			header, sessVal := buildAcademyCookieHeader(cookies)
			if header == "" {
				continue
			}
			// Re-verify immediately when the session cookie changes, or every 5s in case the
			// existing Laravel session ID was promoted in-place after login.
			if sessVal == lastSession && time.Since(lastVerifyAt) < 5*time.Second {
				continue
			}
			lastSession = sessVal
			lastVerifyAt = time.Now()
			if user, vErr := opts.VerifyAcademy(header); vErr == nil && user != "" {
				result.AcademyCookies = header
				result.AcademyUser = user
			}
		}
	}

	// --- Phase 2: Automatic HTB Labs SSO token capture (best-effort, zero extra login) ---
	emit(fmt.Sprintf("Academy OK (%s)! Syncing HTB Labs SSO token automatically...", result.AcademyUser))
	_, _ = cdp.call(ctx, "Page.navigate", map[string]any{"url": labsLoginURL})

	labsDeadline := time.Now().Add(opts.LabsTimeout)
	triedHome := false
	testedTokens := make(map[string]bool)

	tryToken := func(tok string) bool {
		tok = strings.TrimSpace(tok)
		if tok == "" || testedTokens[tok] {
			return false
		}
		testedTokens[tok] = true
		if user, err := opts.VerifyLabs(tok); err == nil && user != "" {
			result.LabsToken = tok
			result.LabsUser = user
			return true
		}
		return false
	}

	labsTicker := time.NewTicker(1500 * time.Millisecond)
	defer labsTicker.Stop()

	for result.LabsToken == "" && time.Now().Before(labsDeadline) {
		select {
		case <-ctx.Done():
			result.LabsNote = "cancelled while syncing HTB Labs (Academy saved)"
			return result, nil
		case <-procDone:
			result.LabsNote = "browser closed before HTB Labs finished syncing (Academy saved)"
			return result, nil
		case <-cdp.closed:
			result.LabsNote = "browser closed before HTB Labs finished syncing (Academy saved)"
			return result, nil
		case tok := <-cdp.tokenCh:
			if tryToken(tok) {
				emit(fmt.Sprintf("Unified SSO complete! Academy (%s) + HTB Labs (%s)", result.AcademyUser, result.LabsUser))
				return result, nil
			}
		case <-labsTicker.C:
			// Check localStorage/sessionStorage & cookies for a Labs JWT.
			for _, tok := range cdp.extractStorageTokens(ctx) {
				if tryToken(tok) {
					emit(fmt.Sprintf("Unified SSO complete! Academy (%s) + HTB Labs (%s)", result.AcademyUser, result.LabsUser))
					return result, nil
				}
			}
			if cookies, err := cdp.getAllCookies(ctx); err == nil {
				for _, tok := range extractLabsTokensFromCookies(cookies) {
					if tryToken(tok) {
						emit(fmt.Sprintf("Unified SSO complete! Academy (%s) + HTB Labs (%s)", result.AcademyUser, result.LabsUser))
						return result, nil
					}
				}
			}
			if !triedHome && time.Until(labsDeadline) < opts.LabsTimeout/2 {
				triedHome = true
				_, _ = cdp.call(ctx, "Page.navigate", map[string]any{"url": labsHomeURL})
			}
		}
	}

	if result.LabsToken == "" {
		result.LabsNote = "HTB Labs SSO token was not detected automatically (Academy saved; you can also paste an App Token in [9])"
	}
	return result, nil
}
