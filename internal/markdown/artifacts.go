package markdown

import (
	"os"
	"path/filepath"
	"strings"
)

// LocalArtifacts tracks which of the 3 export formats exist locally for a module.
type LocalArtifacts struct {
	MD       bool
	Embedded bool
	PDF      bool
	Dir      string
}

// Any reports whether at least one artifact exists on disk.
func (a LocalArtifacts) Any() bool {
	return a.MD || a.Embedded || a.PDF
}

// ScanLocalDownloads walks <root>/<Area>/<slug>/ and returns local artifact status by slug.
func ScanLocalDownloads(root string) map[string]LocalArtifacts {
	res := make(map[string]LocalArtifacts)
	if root == "" {
		return res
	}
	areas, err := os.ReadDir(root)
	if err != nil {
		return res
	}
	for _, area := range areas {
		if !area.IsDir() {
			name := area.Name()
			if area.Type().IsRegular() && strings.HasSuffix(name, ".md") && !strings.HasSuffix(name, "-embedded.md") {
				meta, err := ReadExportMeta(filepath.Join(root, name))
				if err == nil && meta.isAcademyModule() && meta.Slug != "" {
					base := filepath.Join(root, strings.TrimSuffix(name, ".md"))
					res[meta.Slug] = LocalArtifacts{MD: true, Dir: root,
						Embedded: FileNonEmpty(base + "-embedded.md"), PDF: FileNonEmpty(base + ".pdf")}
				}
			}
			continue
		}
		switch strings.ToLower(area.Name()) {
		case "images", ".git", ".obsidian":
			continue
		}
		areaDir := filepath.Join(root, area.Name())
		mods, err := os.ReadDir(areaDir)
		if err != nil {
			continue
		}
		for _, mod := range mods {
			if !mod.IsDir() {
				continue
			}
			modDir := filepath.Join(areaDir, mod.Name())
			files, err := os.ReadDir(modDir)
			if err != nil {
				continue
			}
			art := LocalArtifacts{Dir: modDir}
			for _, f := range files {
				if !f.Type().IsRegular() {
					continue
				}
				// Avoid a stat for unrelated files and already confirmed formats.
				low := strings.ToLower(f.Name())
				var found *bool
				switch {
				case strings.HasSuffix(low, "-embedded.md"):
					found = &art.Embedded
				case strings.HasSuffix(low, ".md"):
					found = &art.MD
				case strings.HasSuffix(low, ".pdf"):
					found = &art.PDF
				default:
					continue
				}
				if !*found {
					info, err := f.Info()
					*found = err == nil && info.Size() > 0
				}
				if art.MD && art.Embedded && art.PDF {
					break
				}
			}
			if art.Any() {
				res[mod.Name()] = art
			}
		}
	}
	return res
}

// HasLocalImages checks the generated references when resuming an export.
func HasLocalImages(mdPath string) bool {
	data, err := os.ReadFile(mdPath)
	if err != nil {
		return false
	}
	dir := filepath.Dir(mdPath)
	checked := make(map[string]bool)
	for _, match := range extractMarkdownImages(string(data)) {
		if !strings.HasPrefix(match.imagePath, "images/module-") || checked[match.imagePath] {
			continue
		}
		if !FileNonEmpty(filepath.Join(dir, match.imagePath)) {
			return false
		}
		checked[match.imagePath] = true
	}
	return true
}

// SanitizeFilename cleans a module or area title into a cross-platform safe name.
func SanitizeFilename(name string) string {
	title := strings.TrimSpace(name)
	for _, badChar := range []string{"/", "\\", "?", "%", "*", ":", "|", "\"", "<", ">"} {
		title = strings.ReplaceAll(title, badChar, "-")
	}
	title = strings.TrimRight(title, ". ")
	if title == "" {
		return "module"
	}
	return title
}

// FileNonEmpty reports whether p exists as a non-empty regular file.
func FileNonEmpty(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir() && info.Size() > 0
}
