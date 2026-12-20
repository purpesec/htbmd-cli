package labs

import (
	"context"
	_ "embed"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/purpesec/htbmd-cli/internal/config"
	"github.com/purpesec/htbmd-cli/internal/storage"
)

//go:embed catalog_writeups.json
var embeddedWriteupsCatalog []byte

// OfficialWriteupsCatalogURL is the live GitHub raw catalog maintained by purpe.
// Updating this file on GitHub automatically delivers new blog writeups and YouTube
// videos to all htb2md users without requiring an npm release.
const OfficialWriteupsCatalogURL = "https://raw.githubusercontent.com/purpesec/htbmd-cli/main/writeups-catalog.json"

// CreatorCatalogEntry is a curated Blog Writeup / YouTube Video published by the creator.
type CreatorCatalogEntry struct {
	Machine    string   `json:"machine"`
	OS         string   `json:"os,omitempty"`
	Difficulty string   `json:"difficulty,omitempty"`
	BlogURL    string   `json:"blogUrl,omitempty"`
	YouTubeURL string   `json:"youtubeUrl,omitempty"`
	Tags       []string `json:"tags,omitempty"`
	Published  string   `json:"published,omitempty"`
}

// CreatorCatalog holds the creator's official writeup and YouTube catalog.
type CreatorCatalog struct {
	Creator        string                `json:"creator"`
	BlogHome       string                `json:"blogHome,omitempty"`
	YouTubeChannel string                `json:"youtubeChannel,omitempty"`
	Entries        []CreatorCatalogEntry `json:"entries"`
	byName         map[string]CreatorCatalogEntry
}

func (c *CreatorCatalog) index() {
	if c.Creator == "" {
		c.Creator = "purpe"
	}
	c.byName = make(map[string]CreatorCatalogEntry, len(c.Entries))
	for _, e := range c.Entries {
		key := strings.ToLower(strings.TrimSpace(e.Machine))
		if key == "" {
			continue
		}
		if strings.TrimSpace(e.BlogURL) == "" && strings.TrimSpace(e.YouTubeURL) == "" && len(e.Tags) == 0 {
			continue
		}
		c.byName[key] = e
	}
}

// Lookup finds an official creator writeup/video entry by machine name (case-insensitive).
func (c CreatorCatalog) Lookup(machineName string) (CreatorCatalogEntry, bool) {
	if len(c.byName) == 0 && len(c.Entries) > 0 {
		c.index()
	}
	e, ok := c.byName[strings.ToLower(strings.TrimSpace(machineName))]
	return e, ok
}

// CreatorCatalogCachePath returns ~/.config/htbacademy2md/purpe-writeups-cache.json.
func CreatorCatalogCachePath() string {
	return filepath.Join(config.ConfigDir(), "purpe-writeups-cache.json")
}

// LoadCreatorCatalog loads the cached remote catalog if available, falling back to the embedded catalog.
func LoadCreatorCatalog() CreatorCatalog {
	if raw, err := os.ReadFile(CreatorCatalogCachePath()); err == nil {
		if cat, perr := parseCreatorCatalog(raw); perr == nil {
			return cat
		}
	}
	cat, _ := parseCreatorCatalog(embeddedWriteupsCatalog)
	return cat
}

func parseCreatorCatalog(raw []byte) (CreatorCatalog, error) {
	var cat CreatorCatalog
	if err := json.Unmarshal(raw, &cat); err != nil {
		return CreatorCatalog{Creator: "purpe"}, err
	}
	cat.index()
	return cat, nil
}

// FetchCreatorCatalog downloads the latest writeups-catalog.json from GitHub and updates local cache.
func FetchCreatorCatalog(ctx context.Context) (CreatorCatalog, error) {
	return FetchCreatorCatalogFromURL(ctx, OfficialWriteupsCatalogURL, CreatorCatalogCachePath())
}

func FetchCreatorCatalogFromURL(ctx context.Context, rawURL, cachePath string) (CreatorCatalog, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	tctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(tctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return CreatorCatalog{}, err
	}
	req.Header.Set("User-Agent", "htb2md-catalog/1.4")
	req.Header.Set("Accept", "application/json")

	resp, err := (&http.Client{Timeout: 6 * time.Second}).Do(req)
	if err != nil {
		return CreatorCatalog{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return CreatorCatalog{}, os.ErrNotExist
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return CreatorCatalog{}, err
	}
	cat, err := parseCreatorCatalog(raw)
	if err != nil {
		return CreatorCatalog{}, err
	}
	if cachePath != "" {
		_ = os.MkdirAll(filepath.Dir(cachePath), 0o700)
		_ = storage.WriteFile(cachePath, raw)
	}
	return cat, nil
}

// ResolveMachineWriteup merges local user overrides, official creator links (purpe),
// and HTB's official writeup link fallback for Starting Point & Retired machines.
// Priority: local [l] > creator catalog (purpe) > HTB Official Writeup.
func ResolveMachineWriteup(mc Machine, catalog CreatorCatalog, local WriteupStore) (WriteupEntry, bool) {
	off, hasOff := catalog.Lookup(mc.Name)
	loc, hasLoc := local[WriteupKey(mc.ID)]
	hasHTB := HasOfficialHTBWriteup(mc)
	if !hasOff && !hasLoc && !hasHTB {
		return WriteupEntry{}, false
	}
	out := WriteupEntry{
		MachineID:       mc.ID,
		MachineName:     mc.Name,
		OS:              mc.OS,
		Difficulty:      mc.Difficulty,
		Retired:         mc.Retired,
		IsStartingPoint: mc.IsStartingPoint,
		TierNum:         mc.TierNum,
	}
	if hasHTB {
		out.BlogURL = OfficialHTBWriteupPageURL(mc)
		out.OfficialHTB = true
		out.UpdatedAt = strings.TrimSpace(mc.Release)
	}
	if hasOff {
		if b := strings.TrimSpace(off.BlogURL); b != "" {
			out.BlogURL = b
			out.OfficialHTB = false
		}
		if y := strings.TrimSpace(off.YouTubeURL); y != "" {
			out.YouTubeURL = y
		}
		if len(off.Tags) > 0 {
			out.Tags = append([]string(nil), off.Tags...)
		}
		if p := strings.TrimSpace(off.Published); p != "" {
			out.UpdatedAt = p
		}
		if out.OS == "" {
			out.OS = off.OS
		}
		if out.Difficulty == "" {
			out.Difficulty = off.Difficulty
		}
	}
	if hasLoc {
		if b := strings.TrimSpace(loc.BlogURL); b != "" {
			out.BlogURL = b
			out.OfficialHTB = false
		}
		if y := strings.TrimSpace(loc.YouTubeURL); y != "" {
			out.YouTubeURL = y
		}
		if len(loc.Tags) > 0 {
			out.Tags = append([]string(nil), loc.Tags...)
		}
		if u := strings.TrimSpace(loc.UpdatedAt); u != "" {
			out.UpdatedAt = u
		}
	}
	return out, out.HasLinks()
}

// CombinedWriteupEntries returns all writeups merged in priority order:
// HTB Official Writeup fallback (Starting Point + Retired) -> Creator catalog -> Local overrides.
func CombinedWriteupEntries(catalog CreatorCatalog, local WriteupStore, machines []Machine) []WriteupEntry {
	byName := make(map[string]WriteupEntry, len(machines))
	machineByName := make(map[string]Machine, len(machines))
	for _, mc := range machines {
		key := strings.ToLower(strings.TrimSpace(mc.Name))
		if key == "" {
			continue
		}
		machineByName[key] = mc
		if HasOfficialHTBWriteup(mc) {
			var spTags []string
			if intel, ok := DefaultMachineStudyIntel(mc); ok && len(intel.Tags) > 0 {
				spTags = append([]string(nil), intel.Tags...)
			}
			byName[key] = WriteupEntry{
				MachineID:       mc.ID,
				MachineName:     mc.Name,
				OS:              mc.OS,
				Difficulty:      mc.Difficulty,
				Retired:         mc.Retired,
				IsStartingPoint: mc.IsStartingPoint,
				TierNum:         mc.TierNum,
				BlogURL:         OfficialHTBWriteupPageURL(mc),
				Tags:            spTags,
				OfficialHTB:     true,
				UpdatedAt:       strings.TrimSpace(mc.Release),
			}
		}
	}

	for _, e := range catalog.Entries {
		key := strings.ToLower(strings.TrimSpace(e.Machine))
		if key == "" {
			continue
		}
		mc := machineByName[key]
		cur, exists := byName[key]
		if !exists {
			cur = WriteupEntry{
				MachineID:       mc.ID,
				MachineName:     e.Machine,
				OS:              e.OS,
				Difficulty:      e.Difficulty,
				Retired:         mc.Retired,
				IsStartingPoint: mc.IsStartingPoint,
				TierNum:         mc.TierNum,
			}
		}
		if cur.OS == "" {
			cur.OS = mc.OS
		}
		if cur.Difficulty == "" {
			cur.Difficulty = mc.Difficulty
		}
		if e.OS != "" && cur.OS == "" {
			cur.OS = e.OS
		}
		if e.Difficulty != "" && cur.Difficulty == "" {
			cur.Difficulty = e.Difficulty
		}
		if b := strings.TrimSpace(e.BlogURL); b != "" {
			cur.BlogURL = b
			cur.OfficialHTB = false
		}
		if y := strings.TrimSpace(e.YouTubeURL); y != "" {
			cur.YouTubeURL = y
		}
		if len(e.Tags) > 0 {
			cur.Tags = append([]string(nil), e.Tags...)
		}
		if p := strings.TrimSpace(e.Published); p != "" {
			cur.UpdatedAt = p
		}
		if cur.HasLinks() {
			byName[key] = cur
		}
	}

	for _, e := range local {
		if !e.HasLinks() {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(e.MachineName))
		if key == "" {
			key = WriteupKey(e.MachineID)
		}
		if cur, ok := byName[key]; ok {
			if b := strings.TrimSpace(e.BlogURL); b != "" {
				cur.BlogURL = b
				cur.OfficialHTB = false
			}
			if y := strings.TrimSpace(e.YouTubeURL); y != "" {
				cur.YouTubeURL = y
			}
			if len(e.Tags) > 0 {
				cur.Tags = append([]string(nil), e.Tags...)
			}
			if u := strings.TrimSpace(e.UpdatedAt); u != "" {
				cur.UpdatedAt = u
			}
			byName[key] = cur
		} else {
			if mc, ok := machineByName[key]; ok {
				e.IsStartingPoint = mc.IsStartingPoint
				e.TierNum = mc.TierNum
			}
			byName[key] = e
		}
	}

	out := make([]WriteupEntry, 0, len(byName))
	for _, e := range byName {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		// 1. Custom/creator overrides before HTB official fallback
		if out[i].OfficialHTB != out[j].OfficialHTB {
			return !out[i].OfficialHTB
		}
		// 2. Starting Point grouped by Tier ascending
		if out[i].IsStartingPoint != out[j].IsStartingPoint {
			return out[i].IsStartingPoint
		}
		if out[i].IsStartingPoint && out[j].IsStartingPoint {
			if out[i].TierNum != out[j].TierNum {
				return out[i].TierNum < out[j].TierNum
			}
			return strings.ToLower(out[i].MachineName) < strings.ToLower(out[j].MachineName)
		}
		// 3. Retired newest first, then machine name
		if out[i].UpdatedAt != out[j].UpdatedAt {
			return out[i].UpdatedAt > out[j].UpdatedAt
		}
		return strings.ToLower(out[i].MachineName) < strings.ToLower(out[j].MachineName)
	})
	return out
}
