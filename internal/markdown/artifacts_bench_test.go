package markdown

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkScanLocalDownloads(b *testing.B) {
	root := b.TempDir()
	const modules = 100
	for id := range modules {
		dir := filepath.Join(root, "General", fmt.Sprintf("module-%d", id))
		if err := os.MkdirAll(dir, 0700); err != nil {
			b.Fatal(err)
		}
		for _, file := range []string{"notes.md", "notes-embedded.md", "notes.pdf", "info.json", "demo.png", "assets.zip", "notes.txt", "archive.tar", "demo.jpg"} {
			if err := os.WriteFile(filepath.Join(dir, file), []byte("sample"), 0600); err != nil {
				b.Fatal(err)
			}
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		if got := ScanLocalDownloads(root); len(got) != modules {
			b.Fatalf("found %d modules", len(got))
		}
	}
}
