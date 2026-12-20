package academy

import (
	"fmt"
	"strings"
	"unicode"
)

// Module represents an HTB Academy module entry from either the authenticated API or public HTML catalogue.
type Module struct {
	ID                int    `json:"id,omitempty"`
	Name              string `json:"name"`
	Slug              string `json:"slug"`
	PreviewURL        string `json:"previewURL"`
	Area              string `json:"area"`
	Difficulty        string `json:"difficulty,omitempty"`
	State             string `json:"state,omitempty"`
	Unlocked          bool   `json:"unlocked,omitempty"`
	CostCubes         *int   `json:"costCubes"`
	Progress          int    `json:"progress,omitempty"`
	CompletedSections int    `json:"completedSections,omitempty"`
	SectionsCount     int    `json:"sectionsCount,omitempty"`
	IsFavourite       bool   `json:"isFavourite,omitempty"`
}

// ModuleRef identifies a concrete module to export.
type ModuleRef struct {
	ID         string
	RefererURL string
	Area       string
	Slug       string
}

// UniqueRefs prevents workers writing the same module concurrently, even if
// a batch lists an ID, its URL and a zero-padded equivalent.
func UniqueRefs(refs []ModuleRef) []ModuleRef {
	seen := make(map[string]bool, len(refs))
	out := make([]ModuleRef, 0, len(refs))
	for _, ref := range refs {
		ref.ID = strings.TrimLeft(ref.ID, "0")
		if !seen[ref.ID] {
			seen[ref.ID] = true
			out = append(out, ref)
		}
	}
	return out
}

// NormalizeArea canonicalizes area names including LetsDefend aliases.
func NormalizeArea(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "general":
		return "General"
	case "offensive":
		return "Offensive"
	case "defensive":
		return "Defensive"
	case "purple":
		return "Purple"
	case "letsdefend", "letdefend", "letdefenders", "letsdefenders":
		return "LetsDefend"
	default:
		return strings.TrimSpace(raw)
	}
}

// AreaOrder returns the canonical display sort rank for an area.
func AreaOrder(area string) int {
	switch NormalizeArea(area) {
	case "Offensive":
		return 0
	case "Defensive":
		return 1
	case "General":
		return 2
	case "Purple":
		return 3
	case "LetsDefend":
		return 4
	default:
		return 5
	}
}

// AreaShortTag returns a 5-char ASCII tag for an area.
func AreaShortTag(area string) string {
	switch NormalizeArea(area) {
	case "Offensive":
		return "[OFF]"
	case "Defensive":
		return "[DEF]"
	case "General":
		return "[GEN]"
	case "Purple":
		return "[PUR]"
	case "LetsDefend":
		return "[LD ]"
	default:
		return "[OTR]"
	}
}

// Slugify turns a module title into a lowercase URL/folder-safe slug.
func Slugify(name string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if unicode.IsSpace(r) || r == '-' || r == '_' || r == '/' || r == ':' {
			if b.Len() > 0 && !prevDash {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

// IsAvailable reports whether a module is already unlocked or free (0 Cubes).
func IsAvailable(m Module) bool {
	if m.Unlocked {
		return true
	}
	if m.State != "" && !strings.EqualFold(m.State, "locked") {
		return true
	}
	return m.CostCubes != nil && *m.CostCubes == 0
}

// HasKnownAccess reports whether the catalogue entry carries unlock/cost info.
func HasKnownAccess(m Module) bool {
	return m.Unlocked || m.State != "" || m.CostCubes != nil
}

// AccessBadge returns a short ASCII status label for CLI tables (e.g. OPEN, FREE, 500c).
func AccessBadge(m Module) string {
	if m.Unlocked || (m.State != "" && !strings.EqualFold(m.State, "locked")) {
		if m.Progress >= 100 {
			return "DONE"
		}
		if m.Progress > 0 {
			return fmt.Sprintf("%d%%", m.Progress)
		}
		return "OPEN"
	}
	if m.CostCubes != nil {
		if *m.CostCubes == 0 {
			return "FREE"
		}
		return fmt.Sprintf("%dc", *m.CostCubes)
	}
	return "?"
}

func isModuleLocked(meta ModuleData) bool {
	if strings.EqualFold(strings.TrimSpace(meta.State), "locked") {
		return true
	}
	return meta.IsUnlocked != nil && !*meta.IsUnlocked
}
