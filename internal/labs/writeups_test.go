package labs

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteupFailuresPreserveOriginal(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	path := WriteupsFilePath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := SaveWriteupsTo(filepath.Dir(path), WriteupStore{}); err == nil {
		t.Fatal("writing over directory reported success")
	}
	if err := os.WriteFile(path, []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := UpdateWriteup(WriteupEntry{MachineID: 1, BlogURL: "https://example.org"}); err == nil {
		t.Fatal("accepted a corrupt collection")
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != "{broken" {
		t.Fatal("corrupted original was overwritten")
	}
}

func TestMachineCacheBoundToSession(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := SaveMachinesCache([]Machine{{ID: 1, UserOwned: true}}, "account-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadMachinesCache("account-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadMachinesCache("account-b"); !os.IsNotExist(err) {
		t.Fatal("cache reused across accounts")
	}
}

func TestFetchMachinesWithBaseActiveAndRetired(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/machine/profile/Meow"):
			_, _ = w.Write([]byte(`{"info":{"id":394,"name":"Meow","os":"Linux","difficultyText":"Very Easy","star":4.8,"release":"2021-10-07T00:00:00Z","authUserInRootOwns":true,"root_owns_count":500000}}`))
		case strings.HasPrefix(r.URL.Path, "/machine/paginated"):
			_, _ = w.Write([]byte(`{"data":[{"id":1024,"name":"Spindle","os":"Linux","difficultyText":"Easy","points":20,"star":4.1,"release":"2026-12-05T19:00:00Z","free":true,"authUserInUserOwns":true,"authUserInRootOwns":false}],"meta":{"current_page":1,"last_page":1,"total":1}}`))
		case strings.HasPrefix(r.URL.Path, "/machine/list/retired/paginated"):
			_, _ = w.Write([]byte(`{"data":[{"id":351,"name":"Cap","os":"Linux","difficultyText":"Easy","static_points":20,"star":4.6,"release":"2021-06-05T19:00:00Z","free":true,"authUserInUserOwns":true,"authUserInRootOwns":true}],"meta":{"current_page":1,"last_page":1,"total":1}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client, err := NewClient("test-token")
	if err != nil {
		t.Fatal(err)
	}
	machines, err := FetchMachinesWithBase(client, srv.URL)
	if err != nil {
		t.Fatalf("FetchMachinesWithBase error: %v", err)
	}
	wantTotal := len(officialStartingPoint) + 2
	if len(machines) != wantTotal {
		t.Fatalf("got %d machines, want %d", len(machines), wantTotal)
	}
	if machines[0].Name != "Meow" || !machines[0].IsStartingPoint || machines[0].ID != 394 || !machines[0].RootOwned || machines[0].Tier != "Tier 0" {
		t.Fatalf("expected enriched Starting Point Tier 0 Meow first, got %+v", machines[0])
	}
	activeIdx := len(officialStartingPoint)
	if machines[activeIdx].Name != "Spindle" || machines[activeIdx].Retired || machines[activeIdx].IsStartingPoint {
		t.Fatalf("expected active Spindle right after Starting Point, got %+v", machines[activeIdx])
	}
	retiredIdx := activeIdx + 1
	if machines[retiredIdx].Name != "Cap" || !machines[retiredIdx].Retired || !machines[retiredIdx].RootOwned {
		t.Fatalf("expected retired pwned Cap last, got %+v", machines[retiredIdx])
	}
}

func TestWriteupStoreAndExportPortfolio(t *testing.T) {
	dir := t.TempDir()
	storePath := filepath.Join(dir, "writeups.json")

	store := WriteupStore{
		WriteupKey(351): {
			MachineID:   351,
			MachineName: "Cap",
			OS:          "Linux",
			Difficulty:  "Easy",
			Retired:     true,
			BlogURL:     "https://purpesec.com/writeups/cap",
			YouTubeURL:  "https://youtu.be/cap-demo",
			Tags:        ParseTags("IDOR, PCAP, Linux Capabilities"),
			UpdatedAt:   "2026-12-08",
		},
	}
	if err := SaveWriteupsTo(storePath, store); err != nil {
		t.Fatalf("SaveWriteupsTo error: %v", err)
	}
	loaded, err := LoadWriteupsFrom(storePath)
	if err != nil {
		t.Fatalf("LoadWriteupsFrom error: %v", err)
	}
	if loaded["351"].BlogURL != "https://purpesec.com/writeups/cap" || len(loaded["351"].Tags) != 3 {
		t.Fatalf("unexpected loaded entry: %+v", loaded["351"])
	}

	outPath, err := ExportPortfolioMarkdown(loaded, dir)
	if err != nil {
		t.Fatalf("ExportPortfolioMarkdown error: %v", err)
	}
	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	md := string(raw)
	for _, want := range []string{
		"# Hack The Box Labs — Writeups & Video Portfolio",
		"[Cap](https://app.hackthebox.com/machines/Cap)",
		"`IDOR`, `PCAP`, `Linux Capabilities`",
		"[Leer Writeup](https://purpesec.com/writeups/cap)",
		"[Ver Video](https://youtu.be/cap-demo)",
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("PORTFOLIO.md missing %q:\n%s", want, md)
		}
	}
}
