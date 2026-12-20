package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/auth"
	"github.com/purpesec/htbmd-cli/internal/config"
)

type catalogueTransport func(*http.Request) (*http.Response, error)

func (rt catalogueTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return rt(req)
}

func TestCatalogueFallbackRetainsWarnings(t *testing.T) {
	costErr := errors.New("cost page unavailable")
	authenticated := &http.Client{Transport: catalogueTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/api/v2/modules" {
			t.Fatalf("unexpected authenticated request: %s", req.URL.Path)
		}
		return &http.Response{StatusCode: http.StatusUnauthorized, Body: http.NoBody}, nil
	})}
	public := &http.Client{Transport: catalogueTransport(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/catalogue":
			page := `<a href="/course/preview/example"><span class="module-name">Example</span></a>`
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(page))}, nil
		case "/catalogue/paths":
			return nil, costErr
		default:
			return nil, fmt.Errorf("unexpected public request: %s", req.URL.Path)
		}
	})}
	result, err := FetchCatalogue(public, authenticated, true)
	if err != nil || result.UsedAuth || len(result.Modules) != 1 || result.Modules[0].CostCubes != nil {
		t.Fatalf("expected usable public snapshot with unknown price, got %+v, err=%v", result, err)
	}
	if !errors.Is(result.Warning, academy.ErrUnauthorized) || !errors.Is(result.Warning, costErr) {
		t.Fatalf("lost diagnostic: %v", result.Warning)
	}
}

func TestPartialLoginDoesNotReuseLabsSession(t *testing.T) {
	prev := config.Settings{Cookies: "old", LabsToken: "previous-token", OutputDir: "vault"}
	next := WithLogin(prev, auth.LoginResult{AcademyCookies: "new"})
	if next.LabsToken != "" || next.OutputDir != prev.OutputDir || CatalogueSessionKey(next.Cookies, false) == CatalogueSessionKey(prev.Cookies, false) {
		t.Fatal("session state was not isolated")
	}
	if CatalogueSessionKey(next.Cookies, true) != "" {
		t.Fatal("public catalogue retained account identity")
	}
	report := LoadProgress(next, "labs")
	if !errors.Is(report.LabsErr, ErrMissingToken) || report.AcademyErr != nil {
		t.Fatalf("invalid progress state: %+v", report)
	}
}

func TestMissingCredentialsAreNotReportData(t *testing.T) {
	report := LoadProgress(config.Settings{}, "all")
	if !errors.Is(report.AcademyErr, ErrMissingCookie) || !errors.Is(report.LabsErr, ErrMissingToken) {
		t.Fatalf("missing provider diagnostics: %+v", report)
	}
	data, err := json.Marshal(report)
	if err != nil || string(data) != "{}" {
		t.Fatalf("unexpected progress JSON %s, err=%v", data, err)
	}
}
