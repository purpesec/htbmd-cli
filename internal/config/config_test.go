package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestProjectEnvIsPreserved(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(t.TempDir())
	s := Defaults()
	s.LabsToken = "global-only"
	if _, err := Save(s); err != nil {
		t.Fatal(err)
	}
	for _, original := range []string{"# Project\nOTHER=keep\n", "OTHER=keep\nHTB_WORKERS=6\n"} {
		if err := os.WriteFile(".env", []byte(original), 0644); err != nil {
			t.Fatal(err)
		}
		loaded, err := Load("")
		if err != nil {
			t.Fatal(err)
		}
		loaded.Workers = 2
		_, err = Save(loaded)
		if (err != nil) != strings.Contains(original, "HTB_WORKERS") {
			t.Fatalf("unexpected save result: %v", err)
		}
		if b, err := os.ReadFile(".env"); err != nil || string(b) != original {
			t.Fatal("implicit .env was modified")
		}
	}
	local, err := Load(".env")
	if err != nil {
		t.Fatal(err)
	}
	local.Workers = 4
	if _, err := Save(local); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(".env")
	if err != nil || !strings.Contains(string(b), "OTHER=keep\n") || !strings.Contains(string(b), "HTB_WORKERS=4\n") || strings.Contains(string(b), s.LabsToken) {
		t.Fatal("explicit save did not preserve project configuration")
	}
	if info, err := os.Stat(".env"); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
		t.Fatal("saved configuration is not private")
	}
}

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

func TestNormalizeOutputDirForWSL(t *testing.T) {
	gotWSL := normalizeOutputDirForOS("linux", `C:\Users\anthg\HTB-Academy`, func(p string) bool {
		return p == "/mnt/c"
	})
	if gotWSL != "/mnt/c/Users/anthg/HTB-Academy" {
		t.Fatalf("expected /mnt/c path on WSL, got %q", gotWSL)
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("HTB_OUTPUT_DIR", "")
	gotNoMnt := normalizeOutputDirForOS("linux", `C:\Users\anthg\HTB-Academy`, func(string) bool {
		return false
	})
	wantFallback := filepath.Join(home, "HTB-Academy")
	if gotNoMnt != wantFallback {
		t.Fatalf("expected fallback %q on plain Linux, got %q", wantFallback, gotNoMnt)
	}

	gotWin := normalizeOutputDirForOS("windows", `C:\Users\anthg\HTB-Academy`, func(string) bool {
		return false
	})
	if gotWin != `C:\Users\anthg\HTB-Academy` {
		t.Fatalf("expected unchanged Windows path, got %q", gotWin)
	}
}

func TestLoadMergesMissingTokenFromGlobalEnv(t *testing.T) {
	home := t.TempDir()
	work := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(work)

	globalDir := filepath.Join(home, ".config", "htbacademy2md")
	if err := os.MkdirAll(globalDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(globalDir, ".env"), []byte("HTB_COOKIES=\"htb_academy_session=global\"\nHTB_LABS_TOKEN=\"global-jwt-token\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, ".env"), []byte("HTB_COOKIES=\"htb_academy_session=local\"\nHTB_LABS_TOKEN=\"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	s, err := Load("")
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if s.Cookies != "htb_academy_session=local" || s.LabsToken != "global-jwt-token" {
		t.Fatalf("expected merged global token, got cookies=%q token=%q", s.Cookies, s.LabsToken)
	}
}
