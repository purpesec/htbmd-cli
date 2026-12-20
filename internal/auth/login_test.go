package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

func TestLinuxLoginNeedsDisplayNotLocalTerminal(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux display environment")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "chromium")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 7\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("SSH_CONNECTION", "fixture")
	t.Setenv("HTB_BROWSER", "")
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	_, err := BrowserLogin(t.Context(), Options{OnStatus: func(string) {
		t.Error("attempted to launch a browser without a display")
	}})
	if !errors.Is(err, ErrNoDisplay) {
		t.Fatalf("expected display diagnostic, got %v", err)
	}
	for _, env := range []string{"DISPLAY", "WAYLAND_DISPLAY", "HTB_BROWSER"} {
		t.Run(env, func(t *testing.T) {
			value := map[string]string{"DISPLAY": "localhost:10.0", "WAYLAND_DISPLAY": "wayland-0", "HTB_BROWSER": bin}
			t.Setenv(env, value[env])
			if _, path, err := LoginBrowser(); err != nil || path != bin {
				t.Fatalf("valid launcher rejected: %s %v", path, err)
			}
		})
	}
}

func TestStartupFailureIsNotReportedAsWindowClose(t *testing.T) {
	done := make(chan error, 1)
	failure := errors.New("exit status 7")
	done <- failure
	_, err := waitForCDPTarget(t.Context(), 0, done, time.Second)
	if !errors.Is(err, failure) {
		t.Fatalf("lost browser startup failure: %v", err)
	}
}

func TestRunCDPLoginCapturesAcademyAndLabsUnifiedSSO(t *testing.T) {
	var navigatedToLabs atomic.Bool
	var cookieCalls atomic.Int32

	srv := httptest.NewServer(websocket.Handler(func(ws *websocket.Conn) {
		for {
			var raw string
			if err := websocket.Message.Receive(ws, &raw); err != nil {
				return
			}
			var req cdpRequest
			if json.Unmarshal([]byte(raw), &req) != nil {
				continue
			}

			var result any = map[string]any{}
			switch req.Method {
			case "Network.getAllCookies":
				n := cookieCalls.Add(1)
				if n == 1 {
					// First poll returns an unauthenticated guest session cookie
					result = map[string]any{
						"cookies": []cdpCookie{
							{Name: "htb_academy_session", Value: "guest-cookie", Domain: "academy.hackthebox.com"},
						},
					}
				} else {
					// Second poll returns the real authenticated session + XSRF cookie
					result = map[string]any{
						"cookies": []cdpCookie{
							{Name: "htb_academy_session", Value: "auth-session-xyz", Domain: ".academy.hackthebox.com"},
							{Name: "XSRF-TOKEN", Value: "xsrf-123", Domain: "academy.hackthebox.com"},
						},
					}
				}
			case "Page.navigate":
				if u, _ := req.Params["url"].(string); strings.Contains(u, "app.hackthebox.com") {
					navigatedToLabs.Store(true)
					// Simulate app.hackthebox.com calling HTB Labs API v4 with Bearer JWT
					ev, _ := json.Marshal(map[string]any{
						"method": "Network.requestWillBeSent",
						"params": map[string]any{
							"request": map[string]any{
								"url": "https://labs.hackthebox.com/api/v4/user/info",
								"headers": map[string]string{
									"Authorization": "Bearer eyJhbGciOiJIUzI1NiJ9.payload.sig",
								},
							},
						},
					})
					_ = websocket.Message.Send(ws, string(ev))
				}
			}

			respBytes, _ := json.Marshal(map[string]any{
				"id":     req.ID,
				"result": result,
			})
			_ = websocket.Message.Send(ws, string(respBytes))
		}
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	procDone := make(chan error, 1)

	res, err := runCDPLogin(context.Background(), wsURL, srv.URL, procDone, Options{
		AcademyTimeout: 10 * time.Second,
		LabsTimeout:    5 * time.Second,
		VerifyAcademy: func(cookies string) (string, error) {
			if strings.Contains(cookies, "auth-session-xyz") {
				return "socuni", nil
			}
			return "", fmt.Errorf("HTTP 401 guest session")
		},
		VerifyLabs: func(token string) (string, error) {
			if token == "eyJhbGciOiJIUzI1NiJ9.payload.sig" {
				return "socuni", nil
			}
			return "", fmt.Errorf("invalid token")
		},
	})
	if err != nil {
		t.Fatalf("runCDPLogin returned error: %v", err)
	}
	if !navigatedToLabs.Load() {
		t.Fatalf("expected CDP to navigate to app.hackthebox.com for unified Labs SSO")
	}
	if res.AcademyUser != "socuni" || !strings.Contains(res.AcademyCookies, "htb_academy_session=auth-session-xyz") || !strings.Contains(res.AcademyCookies, "XSRF-TOKEN=xsrf-123") {
		t.Fatalf("unexpected Academy capture: %+v", res)
	}
	if res.LabsUser != "socuni" || res.LabsToken != "eyJhbGciOiJIUzI1NiJ9.payload.sig" {
		t.Fatalf("unexpected Labs capture: %+v", res)
	}
}

func TestExtractBearerFromNetworkEvent(t *testing.T) {
	ev := []byte(`{"request":{"url":"https://labs.hackthebox.com/api/v4/profile/basic/1","headers":{"authorization":"Bearer abc.def.ghi"}}}`)
	if got := extractBearerFromNetworkEvent(ev); got != "abc.def.ghi" {
		t.Fatalf("got %q, want abc.def.ghi", got)
	}
	nonHTB := []byte(`{"request":{"url":"https://example.com/api/v4/test","headers":{"Authorization":"Bearer secret"}}}`)
	if got := extractBearerFromNetworkEvent(nonHTB); got != "" {
		t.Fatalf("should ignore non-HTB URLs, got %q", got)
	}
	_ = http.StatusOK
}
