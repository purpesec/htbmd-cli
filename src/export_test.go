package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseSessionCookies(t *testing.T) {
	cookies, err := parseSessionCookies("htb_academy_session=fixture==; XSRF-TOKEN=fixture%3D")
	if err != nil || len(cookies) != 2 || cookies[0].Value != "fixture==" {
		t.Fatalf("valid session cookie not preserved: %v", err)
	}
	for _, invalid := range []string{
		"fixture",
		"XSRF-TOKEN=fixture",
		"htb_academy_session=",
		"htb_academy_session=fixture; htb_academy_session=fixture",
	} {
		if _, err := parseSessionCookies(invalid); err == nil || strings.Contains(err.Error(), "fixture") {
			t.Errorf("expected a validation error without the cookie value, got %v", err)
		}
	}
}

func TestAcademyJSONResponse(t *testing.T) {
	for _, tc := range []struct {
		status  int
		body    string
		wantErr string
	}{
		{http.StatusOK, `{"data":{"id":15,"name":"Intro to Academy"}}`, ""},
		{http.StatusOK, "<html>Sign in</html>", "did not return valid JSON"},
		{http.StatusUnauthorized, `{"message":"Unauthenticated.", "detail":"fixture-body"}`, "update HTB_COOKIES"},
		{http.StatusForbidden, "fixture-body", "denied access to module metadata"},
		{http.StatusFound, "fixture-body", "HTTP 302"},
	} {
		t.Run(http.StatusText(tc.status)+tc.wantErr, func(t *testing.T) {
			transport := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.URL.Path != "/module" || req.Header.Get("Accept") != "application/json" {
					t.Error("expected a single JSON request to the module")
				}
				if tc.status == http.StatusFound {
					w.Header().Set("Location", "/login")
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer transport.Close()
			client, err := newClient("htb_academy_session=fixture")
			if err != nil {
				t.Fatal(err)
			}
			var data ModuleResponse
			err = getAcademyJSON(client, transport.URL+"/module", academyBase, "module metadata", &data)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) || strings.Contains(err.Error(), "fixture-body") {
					t.Fatalf("unexpected error: %v", err)
				}
			} else if err != nil || data.Data.ID != 15 {
				t.Fatalf("got %+v, %v; want module 15", data, err)
			}
		})
	}
}
