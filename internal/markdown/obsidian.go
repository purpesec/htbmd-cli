package markdown

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/purpesec/htbmd-cli/internal/storage"
)

// FrontmatterMeta holds Obsidian-friendly YAML frontmatter metadata for an exported module.
type FrontmatterMeta struct {
	Title       string
	ModuleID    string
	Area        string
	Difficulty  string
	URL         string
	Lang        string
	Slug        string
	LocalImages bool
}

// PrependFrontmatter adds clean Obsidian-compatible YAML frontmatter at the top of a Markdown file.
func PrependFrontmatter(md string, meta FrontmatterMeta) string {
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString(fmt.Sprintf("title: %q\n", strings.TrimSpace(meta.Title)))
	if meta.ModuleID != "" {
		b.WriteString(fmt.Sprintf("module_id: %s\n", meta.ModuleID))
	}
	if meta.Slug != "" {
		fmt.Fprintf(&b, "slug: %q\nlocal_images: %t\n", meta.Slug, meta.LocalImages)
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
	_, rest, _ := strings.Cut(s, "\n")
	for i := 1; i < 40 && rest != ""; i++ {
		line, tail, _ := strings.Cut(rest, "\n")
		if strings.TrimSpace(line) == "---" {
			return strings.TrimLeft(strings.ReplaceAll(tail, "\r\n", "\n"), "\n")
		}
		rest = tail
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

// ReadExportMeta reads just the small header emitted by PrependFrontmatter.
// Do not load large embedded images or unrelated notes into memory.
func ReadExportMeta(path string) (FrontmatterMeta, error) {
	f, err := os.Open(path)
	if err != nil {
		return FrontmatterMeta{}, err
	}
	defer f.Close()
	var meta FrontmatterMeta
	sc := bufio.NewScanner(io.LimitReader(f, 16384))
	if !sc.Scan() || sc.Text() != "---" {
		return FrontmatterMeta{}, sc.Err()
	}
	for sc.Scan() {
		if sc.Text() == "---" {
			return meta, nil
		}
		k, v, _ := strings.Cut(sc.Text(), ": ")
		switch k {
		case "module_id":
			if id, err := strconv.Atoi(v); err == nil && id > 0 {
				meta.ModuleID = v
			}
		case "language":
			meta.Lang, _ = strconv.Unquote(v)
		case "slug":
			meta.Slug, _ = strconv.Unquote(v)
		case "source":
			meta.URL, _ = strconv.Unquote(v)
		case "area":
			meta.Area, _ = strconv.Unquote(v)
		case "local_images":
			meta.LocalImages = v == "true"
		}
	}
	return FrontmatterMeta{}, sc.Err()
}

func (m FrontmatterMeta) isAcademyModule() bool {
	return m.ModuleID != "" && m.URL == AcademyBase+"/app/module/"+m.ModuleID
}

type indexEntry struct {
	Area     string
	Title    string
	RelMD    string
	HasEmb   bool
	RelEmb   string
	HasPDF   bool
	RelPDF   string
	WikiLink string
}

const indexName = "HTB-Academy-INDEX.md"
const indexHeader = "---\ngenerated_by: htbmd-vault-index\n"

// RebuildVaultIndex only replaces its own signed index, never a user's INDEX.md.
func RebuildVaultIndex(outputRoot string) (string, error) {
	if strings.TrimSpace(outputRoot) == "" {
		return "", nil
	}
	indexPath := filepath.Join(outputRoot, indexName)
	if f, err := os.Open(indexPath); err == nil {
		header, err := io.ReadAll(io.LimitReader(f, int64(len(indexHeader))))
		f.Close()
		if err != nil || string(header) != indexHeader {
			return "", fmt.Errorf("refusing to replace unrelated file %s", indexPath)
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}

	var entries []indexEntry
	err := filepath.WalkDir(outputRoot, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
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
		if !d.Type().IsRegular() || !strings.HasSuffix(low, ".md") || strings.HasSuffix(low, "-embedded.md") || strings.EqualFold(name, indexName) {
			return nil
		}
		meta, err := ReadExportMeta(p)
		if err != nil {
			return err
		}
		if !meta.isAcademyModule() {
			return nil
		}
		rel, err := filepath.Rel(outputRoot, p)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		parts := strings.Split(relSlash, "/")
		area := meta.Area
		if area == "" && len(parts) >= 3 {
			area = parts[0]
		}
		if area == "" {
			area = "General"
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

	if err != nil {
		return "", err
	}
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
	b.WriteString(indexHeader)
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

	if err := storage.WriteFile(indexPath, []byte(b.String())); err != nil {
		return "", err
	}
	return indexPath, nil
}
