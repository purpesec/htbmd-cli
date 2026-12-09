package markdown

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// FrontmatterMeta holds Obsidian-friendly YAML frontmatter metadata for an exported module.
type FrontmatterMeta struct {
	Title      string
	ModuleID   string
	Area       string
	Difficulty string
	URL        string
	Lang       string
}

// PrependFrontmatter adds clean Obsidian-compatible YAML frontmatter at the top of a Markdown file.
func PrependFrontmatter(md string, meta FrontmatterMeta) string {
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString(fmt.Sprintf("title: %q\n", strings.TrimSpace(meta.Title)))
	if meta.ModuleID != "" {
		b.WriteString(fmt.Sprintf("module_id: %s\n", meta.ModuleID))
	}
	if meta.Area != "" {
		b.WriteString(fmt.Sprintf("area: %q\n", meta.Area))
	}
	if meta.Difficulty != "" {
		b.WriteString(fmt.Sprintf("difficulty: %q\n", meta.Difficulty))
	}
	if meta.Lang != "" {
		b.WriteString(fmt.Sprintf("language: %q\n", meta.Lang))
	} else {
		b.WriteString("language: \"en\"\n")
	}
	if meta.URL != "" {
		b.WriteString(fmt.Sprintf("source: %q\n", meta.URL))
	}
	b.WriteString(fmt.Sprintf("exported_at: %q\n", time.Now().Format("2006-01-02")))

	tags := []string{"htb-academy"}
	if a := slugTag(meta.Area); a != "" {
		tags = append(tags, a)
	}
	if d := slugTag(meta.Difficulty); d != "" {
		tags = append(tags, d)
	}
	b.WriteString("tags:\n")
	for _, t := range tags {
		b.WriteString("  - " + t + "\n")
	}
	b.WriteString("---\n\n")
	b.WriteString(md)
	return b.String()
}

// StripFrontmatter removes a leading YAML frontmatter block (`---\n...\n---\n`) for PDF/HTML rendering.
func StripFrontmatter(md string) string {
	s := strings.TrimPrefix(md, "\ufeff")
	if !strings.HasPrefix(s, "---\n") && !strings.HasPrefix(s, "---\r\n") {
		return md
	}
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	for i := 1; i < len(lines) && i < 40; i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			return strings.TrimLeft(strings.Join(lines[i+1:], "\n"), "\n")
		}
	}
	return md
}

func slugTag(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, " ", "-")
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	return strings.Trim(b.String(), "-")
}

type indexEntry struct {
	Area      string
	Title     string
	RelMD     string
	HasEmb    bool
	RelEmb    string
	HasPDF    bool
	RelPDF    string
	WikiLink  string
}

// RebuildVaultIndex generates/updates <outputRoot>/INDEX.md with Obsidian wikilinks
// and Markdown links grouped by area for every exported module.
func RebuildVaultIndex(outputRoot string) (string, error) {
	if strings.TrimSpace(outputRoot) == "" {
		return "", nil
	}
	if _, err := os.Stat(outputRoot); err != nil {
		return "", err
	}

	var entries []indexEntry
	_ = filepath.WalkDir(outputRoot, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := strings.ToLower(d.Name())
			if name == "images" || name == ".obsidian" || name == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		low := strings.ToLower(name)
		if !strings.HasSuffix(low, ".md") || strings.HasSuffix(low, "-embedded.md") || low == "index.md" {
			return nil
		}
		rel, err := filepath.Rel(outputRoot, p)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		parts := strings.Split(relSlash, "/")
		area := "General"
		if len(parts) >= 3 {
			area = parts[0]
		}
		title := strings.TrimSuffix(name, filepath.Ext(name))
		dir := filepath.Dir(p)
		embPath := filepath.Join(dir, title+"-embedded.md")
		pdfPath := filepath.Join(dir, title+".pdf")

		e := indexEntry{
			Area:     area,
			Title:    title,
			RelMD:    relSlash,
			WikiLink: strings.TrimSuffix(relSlash, ".md"),
		}
		if _, err := os.Stat(embPath); err == nil {
			e.HasEmb = true
			if r, err := filepath.Rel(outputRoot, embPath); err == nil {
				e.RelEmb = filepath.ToSlash(r)
			}
		}
		if _, err := os.Stat(pdfPath); err == nil {
			e.HasPDF = true
			if r, err := filepath.Rel(outputRoot, pdfPath); err == nil {
				e.RelPDF = filepath.ToSlash(r)
			}
		}
		entries = append(entries, e)
		return nil
	})

	if len(entries) == 0 {
		return "", nil
	}

	areaRank := map[string]int{
		"Offensive": 0, "Defensive": 1, "General": 2, "Purple": 3, "LetsDefend": 4,
	}
	sort.Slice(entries, func(i, j int) bool {
		ri, okI := areaRank[entries[i].Area]
		if !okI {
			ri = 99
		}
		rj, okJ := areaRank[entries[j].Area]
		if !okJ {
			rj = 99
		}
		if ri != rj {
			return ri < rj
		}
		return strings.ToLower(entries[i].Title) < strings.ToLower(entries[j].Title)
	})

	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("title: \"HTB Academy Vault Index\"\n")
	b.WriteString(fmt.Sprintf("updated_at: %q\n", time.Now().Format("2006-01-02 15:04")))
	b.WriteString(fmt.Sprintf("total_modules: %d\n", len(entries)))
	b.WriteString("tags:\n  - htb-academy\n  - index\n---\n\n")
	b.WriteString("# HTB Academy — Local Vault Index\n\n")
	b.WriteString(fmt.Sprintf("> **%d módulos descargados** · Generado automáticamente por **htb2md** (by purpe). Abre esta carpeta en **Obsidian** para navegar con wikilinks y tags.\n\n", len(entries)))

	lastArea := ""
	for _, e := range entries {
		if e.Area != lastArea {
			lastArea = e.Area
			b.WriteString(fmt.Sprintf("## %s\n\n", e.Area))
		}
		var extras []string
		if e.HasEmb {
			extras = append(extras, fmt.Sprintf("[Base64](%s)", strings.ReplaceAll(e.RelEmb, " ", "%20")))
		}
		if e.HasPDF {
			extras = append(extras, fmt.Sprintf("[PDF](%s)", strings.ReplaceAll(e.RelPDF, " ", "%20")))
		}
		suffix := ""
		if len(extras) > 0 {
			suffix = " — " + strings.Join(extras, " · ")
		}
		b.WriteString(fmt.Sprintf("- [[%s|%s]]%s\n", e.WikiLink, e.Title, suffix))
	}

	indexPath := filepath.Join(outputRoot, "INDEX.md")
	if err := os.WriteFile(indexPath, []byte(b.String()), 0o644); err != nil {
		return "", err
	}
	return indexPath, nil
}
