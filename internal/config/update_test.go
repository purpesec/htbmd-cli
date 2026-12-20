package config

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIsNewerVersionAndUpdateCheck(t *testing.T) {
	if !IsNewerVersion("1.4.0", "v1.4.0-rc.1") || IsNewerVersion("1.4.0-rc.1", "1.4.0") || IsNewerVersion("1.4.0+build", "1.4.0") {
		t.Fatal("incorrect prerelease or build metadata precedence")
	}
	if !IsNewerVersion("1.4.0", "1.3.1") {
		t.Fatalf("expected 1.4.0 > 1.3.1")
	}
	if IsNewerVersion("1.3.1", "1.3.1") {
		t.Fatalf("expected 1.3.1 not newer than 1.3.1")
	}
	if IsNewerVersion("1.2.9", "1.3.1") {
		t.Fatalf("expected 1.2.9 not newer than 1.3.1")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"version":"1.5.0"}`))
	}))
	defer srv.Close()

	if got := CheckLatestVersionFrom(srv.URL, "1.3.1"); got != "1.5.0" {
		t.Fatalf("got %q, want 1.5.0", got)
	}
	if got := CheckLatestVersionFrom(srv.URL, "dev"); got != "" {
		t.Fatalf("dev builds should skip update check, got %q", got)
	}
}
