package labs

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOfficialHTBWriteupRules(t *testing.T) {
	sp := Machine{ID: 394, Name: "Meow", IsStartingPoint: true, Retired: true}
	if !HasOfficialHTBWriteup(sp) {
		t.Fatal("Starting Point machine must have an official HTB writeup")
	}
	if got := OfficialHTBWriteupPageURL(sp); got != "https://app.hackthebox.com/machines/Meow" {
		t.Fatalf("unexpected SP writeup URL: %q", got)
	}

	spaced := Machine{ID: 100, Name: "Two Word", Retired: true}
	if got := OfficialHTBWriteupPageURL(spaced); got != "https://app.hackthebox.com/machines/Two%20Word" {
		t.Fatalf("unexpected encoded writeup URL: %q", got)
	}

	active := Machine{ID: 1024, Name: "Spindle", Retired: false, IsStartingPoint: false}
	if HasOfficialHTBWriteup(active) {
		t.Fatal("Active non-SP machine must not have an official HTB writeup")
	}
	if got := OfficialHTBWriteupPageURL(active); got != "" {
		t.Fatalf("expected empty writeup URL for active machine, got %q", got)
	}
}

func TestFetchOfficialWriteupPDFURLWithBase(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/machine/writeup/394":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"url":"https://s3.example.com/writeup.pdf?X-Amz-Signature=abc"}`))
		case "/machine/writeup/1":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"You need VIP"}`))
		case "/machine/writeup/2":
			w.WriteHeader(http.StatusUnauthorized)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := srv.Client()

	got, err := FetchOfficialWriteupPDFURLWithBase(client, srv.URL, 394)
	if err != nil {
		t.Fatalf("unexpected error for 394: %v", err)
	}
	if got != "https://s3.example.com/writeup.pdf?X-Amz-Signature=abc" {
		t.Fatalf("unexpected PDF URL: %q", got)
	}

	if _, err := FetchOfficialWriteupPDFURLWithBase(client, srv.URL, 1); !errors.Is(err, ErrOfficialWriteupVIPRequired) {
		t.Fatalf("expected ErrOfficialWriteupVIPRequired for 403, got %v", err)
	}

	if _, err := FetchOfficialWriteupPDFURLWithBase(client, srv.URL, 2); !errors.Is(err, ErrLabsUnauthorized) {
		t.Fatalf("expected ErrLabsUnauthorized for 401, got %v", err)
	}
}

func TestResolveMachineWriteupPriority(t *testing.T) {
	meow := Machine{ID: 394, Name: "Meow", OS: "Linux", Difficulty: "Very Easy", IsStartingPoint: true, Retired: true}
	lame := Machine{ID: 1, Name: "Lame", OS: "Linux", Difficulty: "Easy", Retired: true, Release: "2017-03-14"}
	active := Machine{ID: 1024, Name: "Spindle", OS: "Linux", Difficulty: "Easy", Retired: false}

	emptyCat := CreatorCatalog{Creator: "purpe"}
	emptyLocal := WriteupStore{}

	// 1. Official HTB fallback works with empty catalog/local store and leaves YouTube blank.
	wu, ok := ResolveMachineWriteup(lame, emptyCat, emptyLocal)
	if !ok || !wu.OfficialHTB || wu.BlogURL != "https://app.hackthebox.com/machines/Lame" || wu.YouTubeURL != "" {
		t.Fatalf("expected HTB official fallback for Retired machine, got ok=%v wu=%+v", ok, wu)
	}

	// 2. Active machine has no official HTB fallback.
	if wuActive, ok := ResolveMachineWriteup(active, emptyCat, emptyLocal); ok {
		t.Fatalf("expected no writeup for active machine, got %+v", wuActive)
	}

	// 3. Creator catalog overrides HTB official.
	cat := CreatorCatalog{
		Creator: "purpe",
		Entries: []CreatorCatalogEntry{
			{Machine: "Meow", BlogURL: "https://purpesec.com/meow", Published: "2026-12-09"},
		},
	}
	cat.index()
	wu, ok = ResolveMachineWriteup(meow, cat, emptyLocal)
	if !ok || wu.OfficialHTB || wu.BlogURL != "https://purpesec.com/meow" || wu.YouTubeURL != "" {
		t.Fatalf("expected creator catalog override, got ok=%v wu=%+v", ok, wu)
	}

	// 4. Local user [l] overrides creator catalog.
	local := WriteupStore{
		WriteupKey(394): {
			MachineID:   394,
			MachineName: "Meow",
			BlogURL:     "https://my-notes.local/meow",
			UpdatedAt:   "2026-12-10",
		},
	}
	wu, ok = ResolveMachineWriteup(meow, cat, local)
	if !ok || wu.OfficialHTB || wu.BlogURL != "https://my-notes.local/meow" || wu.YouTubeURL != "" {
		t.Fatalf("expected local override, got ok=%v wu=%+v", ok, wu)
	}
}

func TestCombinedWriteupEntriesIncludesOfficialAndSorts(t *testing.T) {
	machines := []Machine{
		{ID: 1024, Name: "Spindle", Retired: false},                                                    // Active -> excluded
		{ID: 1, Name: "Lame", Retired: true, Release: "2017-03-14"},                                    // Retired older
		{ID: 500, Name: "Sau", Retired: true, Release: "2023-07-08"},                                   // Retired newer
		{ID: 394, Name: "Meow", IsStartingPoint: true, Tier: "Tier 0", TierNum: 0, Retired: true},      // SP T0
		{ID: 393, Name: "Fawn", IsStartingPoint: true, Tier: "Tier 0", TierNum: 0, Retired: true},      // SP T0
		{ID: 444, Name: "Appointment", IsStartingPoint: true, Tier: "Tier 1", TierNum: 1, Retired: true}, // SP T1
	}
	cat := CreatorCatalog{
		Creator: "purpe",
		Entries: []CreatorCatalogEntry{
			{Machine: "Lame", BlogURL: "https://purpesec.com/lame", Published: "2026-12-01"},
		},
	}
	cat.index()

	got := CombinedWriteupEntries(cat, WriteupStore{}, machines)
	if len(got) != 5 {
		t.Fatalf("expected 5 entries (3 SP + 2 Retired, excluding Active), got %d: %+v", len(got), got)
	}
	// Expected order:
	// 0: Lame (custom/creator override first)
	// 1: Fawn (SP T0 alpha)
	// 2: Meow (SP T0 alpha)
	// 3: Appointment (SP T1)
	// 4: Sau (HTB official retired)
	wantOrder := []string{"Lame", "Fawn", "Meow", "Appointment", "Sau"}
	for i, wantName := range wantOrder {
		if got[i].MachineName != wantName {
			t.Fatalf("position %d: want %s, got %s (full: %+v)", i, wantName, got[i].MachineName, got)
		}
		if got[i].YouTubeURL != "" {
			t.Fatalf("expected empty YouTubeURL for %s, got %q", got[i].MachineName, got[i].YouTubeURL)
		}
	}
	if got[0].OfficialHTB {
		t.Fatal("Lame should not be marked OfficialHTB when overridden by creator catalog")
	}
	if !got[1].OfficialHTB || !got[4].OfficialHTB {
		t.Fatal("Expected Fawn and Sau to be marked OfficialHTB")
	}
}
