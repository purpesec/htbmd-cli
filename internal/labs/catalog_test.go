package labs

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestFetchAndMergeCreatorCatalog(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"creator": "purpe",
			"blogHome": "https://purpesec.com",
			"youtubeChannel": "https://youtube.com/@purpesec",
			"entries": [
				{
					"machine": "Meow",
					"os": "Linux",
					"difficulty": "Very Easy",
					"blogUrl": "https://purpesec.com/writeups/meow",
					"youtubeUrl": "https://youtu.be/meow-demo",
					"tags": ["Telnet", "Misconfiguration"],
					"published": "2026-12-09"
				}
			]
		}`))
	}))
	defer srv.Close()

	cachePath := filepath.Join(t.TempDir(), "purpe-cache.json")
	cat, err := FetchCreatorCatalogFromURL(context.Background(), srv.URL, cachePath)
	if err != nil {
		t.Fatalf("FetchCreatorCatalogFromURL failed: %v", err)
	}
	if cat.Creator != "purpe" || len(cat.Entries) != 1 {
		t.Fatalf("unexpected catalog: %+v", cat)
	}

	// Lookup is case-insensitive and works with empty local store.
	wu, ok := ResolveMachineWriteup(Machine{ID: 394, Name: "meow", OS: "Linux", Difficulty: "Very Easy"}, cat, WriteupStore{})
	if !ok || wu.BlogURL != "https://purpesec.com/writeups/meow" || wu.YouTubeURL != "https://youtu.be/meow-demo" {
		t.Fatalf("expected official purpe links, got ok=%v wu=%+v", ok, wu)
	}

	// Combined list surfaces official entries even when local store is empty.
	all := CombinedWriteupEntries(cat, WriteupStore{}, []Machine{{ID: 394, Name: "Meow"}})
	if len(all) != 1 || all[0].MachineName != "Meow" {
		t.Fatalf("expected combined entries with Meow, got %+v", all)
	}
}
