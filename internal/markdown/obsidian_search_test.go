package markdown

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFrontmatterPrependStripAndVaultIndex(t *testing.T) {
	body := "# Network Enumeration\n\n## Nmap Basics\n\n```bash\nnmap -sC -sV 10.10.10.5\n```\n"
	withFM := PrependFrontmatter(body, FrontmatterMeta{
		Title:      "Network Enumeration",
		ModuleID:   "19",
		Area:       "Offensive",
		Difficulty: "Easy",
		URL:        "https://academy.hackthebox.com/app/module/19",
		Lang:       "es",
	})

	if !strings.HasPrefix(withFM, "---\n") || !strings.Contains(withFM, "  - htb-academy\n  - offensive\n  - easy\n") {
		t.Fatalf("unexpected frontmatter:\n%s", withFM)
	}
	stripped := StripFrontmatter(withFM)
	if strings.Contains(stripped, "exported_at:") || !strings.HasPrefix(stripped, "# Network Enumeration") {
		t.Fatalf("StripFrontmatter failed:\n%s", stripped)
	}

	root := t.TempDir()
	for _, name := range []string{"INDEX.md", "Notes.md", "HTB-Labs-PORTFOLIO.md"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("personal"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	modDir := filepath.Join(root, "Offensive", "network-enumeration")
	if err := os.MkdirAll(modDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modDir, "Network Enumeration.md"), []byte(withFM), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modDir, "Network Enumeration.pdf"), []byte("%PDF-1.4"), 0o644); err != nil {
		t.Fatal(err)
	}

	idxPath, err := RebuildVaultIndex(root)
	if err != nil {
		t.Fatalf("RebuildVaultIndex error: %v", err)
	}
	idxRaw, err := os.ReadFile(idxPath)
	if err != nil {
		t.Fatalf("could not read INDEX.md: %v", err)
	}
	idx := string(idxRaw)
	if !strings.Contains(idx, "total_modules: 1\n") || strings.Contains(idx, "Notes") {
		t.Fatalf("unrelated documents in index: %s", idx)
	}
	if raw, err := os.ReadFile(filepath.Join(root, "INDEX.md")); err != nil || string(raw) != "personal" {
		t.Fatal("personal index was changed")
	}
	if _, err := RebuildVaultIndex(root); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(idxPath, []byte("personal"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := RebuildVaultIndex(root); err == nil {
		t.Fatal("unsigned index was overwritten")
	}
	if !strings.Contains(idx, "[[Offensive/network-enumeration/Network Enumeration|Network Enumeration]]") || !strings.Contains(idx, "[PDF]") {
		t.Fatalf("unexpected INDEX.md:\n%s", idx)
	}
}
