package config

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestParseSessionCookies(t *testing.T) {
	cookies, err := ParseSessionCookies("htb_academy_session=fixture==; XSRF-TOKEN=fixture%3D")
	if err != nil || len(cookies) != 2 || cookies[0].Value != "fixture==" {
		t.Fatalf("valid session cookie not preserved: %v", err)
	}
	for _, invalid := range []string{
		"fixture",
		"XSRF-TOKEN=fixture",
		"htb_academy_session=",
		"htb_academy_session=fixture; htb_academy_session=fixture",
	} {
		if _, err := ParseSessionCookies(invalid); err == nil || strings.Contains(err.Error(), "fixture") {
			t.Errorf("expected validation error without leaking cookie, got %v", err)
		}
	}
}

func TestNormalizeCookieJSONAndSaveLoad(t *testing.T) {
	jsonDump := `{"url":"https://academy.hackthebox.com","cookies":[{"name":"XSRF-TOKEN","value":"tok%3D"},{"name":"htb_academy_session","value":"sess%3D"}]}`
	ck, _, err := NormalizeCookieInput(jsonDump)
	if err != nil {
		t.Fatalf("NormalizeCookieInput JSON failed: %v", err)
	}
	if ck != "htb_academy_session=sess%3D; XSRF-TOKEN=tok%3D" {
		t.Fatalf("unexpected extracted cookie: %q", ck)
	}

	tmpEnv := filepath.Join(t.TempDir(), ".env")
	in := Defaults()
	in.EnvPath = tmpEnv
	in.Cookies = ck
	in.LabsToken = "labs-jwt-1234567890"
	in.Lang = "es"
	in.Workers = 4

	savedPath, err := Save(in)
	if err != nil || savedPath != tmpEnv {
		t.Fatalf("Save failed: %s, %v", savedPath, err)
	}

	loaded, err := Load(tmpEnv)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if loaded.Cookies != ck || loaded.LabsToken != in.LabsToken || loaded.Workers != 4 || !loaded.GeneratePDF {
		t.Fatalf("loaded mismatch: %+v", loaded)
	}
}
