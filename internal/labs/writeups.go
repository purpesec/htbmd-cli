package labs

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/purpesec/htbmd-cli/internal/config"
	"github.com/purpesec/htbmd-cli/internal/storage"
)

// WriteupEntry links an HTB Labs machine to the user's personal blog writeup, YouTube video, and technique tags.
type WriteupEntry struct {
	MachineID       int      `json:"machineId"`
	MachineName     string   `json:"machineName"`
	OS              string   `json:"os"`
	Difficulty      string   `json:"difficulty"`
	Retired         bool     `json:"retired"`
	BlogURL         string   `json:"blogUrl,omitempty"`
	YouTubeURL      string   `json:"youtubeUrl,omitempty"`
	Tags            []string `json:"tags,omitempty"`
	UpdatedAt       string   `json:"updatedAt"`
	OfficialHTB     bool     `json:"-"`
	IsStartingPoint bool     `json:"-"`
	TierNum         int      `json:"-"`
}

// HasLinks reports whether the entry has at least a blog URL, YouTube URL, or tags saved.
func (e WriteupEntry) HasLinks() bool {
	return strings.TrimSpace(e.BlogURL) != "" || strings.TrimSpace(e.YouTubeURL) != "" || len(e.Tags) > 0
}

// WriteupStore maps string(machineID) -> WriteupEntry.
type WriteupStore map[string]WriteupEntry

// WriteupsFilePath returns ~/.config/htbacademy2md/writeups.json.
func WriteupsFilePath() string {
	return filepath.Join(config.ConfigDir(), "writeups.json")
}

// LoadWriteups loads the user's linked HTB Labs writeups & YouTube videos.
func LoadWriteups() WriteupStore {
	s, err := LoadWriteupsFrom(WriteupsFilePath())
	if err != nil || s == nil {
		return make(WriteupStore)
	}
	return s
}

// LoadWriteupsFrom loads writeups from an explicit JSON file path.
func LoadWriteupsFrom(path string) (WriteupStore, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return make(WriteupStore), err
	}
	var store WriteupStore
	if err := json.Unmarshal(raw, &store); err != nil {
		return make(WriteupStore), err
	}
	if store == nil {
		return nil, fmt.Errorf("expected a writeup collection in %s", path)
	}
	return store, nil
}

// UpdateWriteup re-reads the store before editing. Only a missing file is
// considered empty; an invalid or unreadable file must never be overwritten.
func UpdateWriteup(entry WriteupEntry) (WriteupStore, error) {
	path := WriteupsFilePath()
	store, err := LoadWriteupsFrom(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	key := WriteupKey(entry.MachineID)
	if entry.HasLinks() {
		store[key] = entry
	} else {
		delete(store, key)
	}
	if err := SaveWriteupsTo(path, store); err != nil {
		return nil, err
	}
	return store, nil
}

// SaveWriteupsTo persists a writeups store to an explicit path.
func SaveWriteupsTo(path string, store WriteupStore) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return err
	}
	return storage.WriteFile(path, raw)
}

// WriteupKey returns the canonical map key for a machine ID.
func WriteupKey(machineID int) string {
	return strconv.Itoa(machineID)
}

// ParseTags splits a comma-separated tag list into clean trimmed tags.
func ParseTags(raw string) []string {
	var out []string
	seen := make(map[string]bool)
	for _, part := range strings.Split(raw, ",") {
		t := strings.TrimSpace(part)
		if t == "" {
			continue
		}
		low := strings.ToLower(t)
		if !seen[low] {
			seen[low] = true
			out = append(out, t)
		}
	}
	return out
}

// SortedEntries returns all WriteupStore entries with links, sorted newest updated first then by name.
func (s WriteupStore) SortedEntries() []WriteupEntry {
	out := make([]WriteupEntry, 0, len(s))
	for _, e := range s {
		if e.HasLinks() {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdatedAt != out[j].UpdatedAt {
			return out[i].UpdatedAt > out[j].UpdatedAt
		}
		return strings.ToLower(out[i].MachineName) < strings.ToLower(out[j].MachineName)
	})
	return out
}

// ExportPortfolioMarkdown writes a clean GitHub/Blog-ready HTB-Labs-PORTFOLIO.md file.
func ExportPortfolioMarkdown(store WriteupStore, outputDir string) (string, error) {
	entries := store.SortedEntries()
	if strings.TrimSpace(outputDir) == "" {
		outputDir = config.DefaultOutputDir()
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return "", err
	}

	byDiff := map[string]int{}
	byOS := map[string]int{}
	withBlog, withYT := 0, 0
	for _, e := range entries {
		if e.Difficulty != "" {
			byDiff[e.Difficulty]++
		}
		if e.OS != "" {
			byOS[e.OS]++
		}
		if strings.TrimSpace(e.BlogURL) != "" {
			withBlog++
		}
		if strings.TrimSpace(e.YouTubeURL) != "" {
			withYT++
		}
	}

	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("title: \"Hack The Box Labs — Writeups & Portfolio\"\n")
	b.WriteString(fmt.Sprintf("updated_at: %q\n", time.Now().Format("2006-01-02")))
	b.WriteString(fmt.Sprintf("total_machines: %d\n", len(entries)))
	b.WriteString("tags:\n  - hackthebox\n  - htb-labs\n  - writeups\n  - portfolio\n---\n\n")
	b.WriteString("# Hack The Box Labs — Writeups & Video Portfolio\n\n")
	b.WriteString(fmt.Sprintf("> **%d máquinas documentadas** · **%d writeups de blog** · **%d videos de YouTube** · Generado con **htb2md** *(by purpe)*\n\n",
		len(entries), withBlog, withYT))

	if len(entries) > 0 {
		var diffSummary []string
		for _, d := range []string{"Easy", "Medium", "Hard", "Insane"} {
			if n := byDiff[d]; n > 0 {
				diffSummary = append(diffSummary, fmt.Sprintf("**%s**: %d", d, n))
			}
		}
		if len(diffSummary) > 0 {
			b.WriteString("**Por dificultad:** " + strings.Join(diffSummary, " · ") + "\n\n")
		}
	}

	b.WriteString("| Máquina | SO | Dificultad | Técnicas / Tags | Writeup (Blog) | Video (YouTube) | Actualizado |\n")
	b.WriteString("|---|---|---|---|---|---|---|\n")
	for _, e := range entries {
		htbLink := fmt.Sprintf("[%s](https://app.hackthebox.com/machines/%s)", e.MachineName, strings.ReplaceAll(e.MachineName, " ", "%20"))
		tagsStr := "-"
		if len(e.Tags) > 0 {
			formatted := make([]string, 0, len(e.Tags))
			for _, t := range e.Tags {
				formatted = append(formatted, "`"+t+"`")
			}
			tagsStr = strings.Join(formatted, ", ")
		}
		blogCell := "-"
		if u := strings.TrimSpace(e.BlogURL); u != "" {
			blogCell = fmt.Sprintf("[Leer Writeup](%s)", u)
		}
		ytCell := "-"
		if u := strings.TrimSpace(e.YouTubeURL); u != "" {
			ytCell = fmt.Sprintf("[Ver Video](%s)", u)
		}
		b.WriteString(fmt.Sprintf("| %s | %s | %s | %s | %s | %s | %s |\n",
			htbLink, e.OS, e.Difficulty, tagsStr, blogCell, ytCell, e.UpdatedAt))
	}

	outPath := filepath.Join(outputDir, "HTB-Labs-PORTFOLIO.md")
	if err := os.WriteFile(outPath, []byte(b.String()), 0o644); err != nil {
		return "", err
	}
	return outPath, nil
}
