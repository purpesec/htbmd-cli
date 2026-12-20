package markdown

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/purpesec/htbmd-cli/internal/storage"
)

const (
	AcademyBase      = "https://academy.hackthebox.com"
	CDNBase          = "https://cdn.services-k8s.prod.aws.htb.systems"
	maxImageBytes    = 25 << 20
	maxImageInflight = 10
	browserUA        = "Mozilla/5.0 (X11; Linux x86_64; rv:128.0) Gecko/20100101 Firefox/128.0"
)

var (
	imageSem = make(chan struct{}, maxImageInflight)

	imageHTTPClient = &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			MaxIdleConns:        32,
			MaxIdleConnsPerHost: 16,
			IdleConnTimeout:     60 * time.Second,
		},
	}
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
		mods, err := os.ReadDir(filepath.Join(root, area.Name()))
		if err != nil {
			continue
		}
		for _, mod := range mods {
			if !mod.IsDir() {
				continue
			}
			modDir := filepath.Join(root, area.Name(), mod.Name())
			files, err := os.ReadDir(modDir)
			if err != nil {
				continue
			}
			art := LocalArtifacts{Dir: modDir}
			for _, f := range files {
				if f.IsDir() {
					continue
				}
				info, iErr := f.Info()
				if iErr != nil || info.Size() == 0 {
					continue
				}
				low := strings.ToLower(f.Name())
				switch {
				case strings.HasSuffix(low, "-embedded.md"):
					art.Embedded = true
				case strings.HasSuffix(low, ".md"):
					art.MD = true
				case strings.HasSuffix(low, ".pdf"):
					art.PDF = true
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
	for _, match := range extractMarkdownImages(string(data)) {
		if strings.HasPrefix(match.imagePath, "images/module-") &&
			!FileNonEmpty(filepath.Join(filepath.Dir(mdPath), match.imagePath)) {
			return false
		}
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

// Clean joins module sections and normalizes code fences and HTB shell prompts.
func Clean(sections []string) string {
	var b strings.Builder
	for _, content := range sections {
		b.WriteString(content)
		b.WriteString("\n\n\n")
	}
	result := b.String()
	result = strings.ReplaceAll(result, "shell-session", "shell")
	result = strings.ReplaceAll(result, "powershell-session", "powershell")
	result = strings.ReplaceAll(result, "cmd-session", "shell")
	result = strings.ReplaceAll(result, " [!bash!]$ ", " ")
	result = strings.ReplaceAll(result, "[!bash!]$ ", "")
	return fixCodeBlockFences(result)
}

func fixCodeBlockFences(content string) string {
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			lines[i] = trimmed
		}
	}
	return strings.Join(lines, "\n")
}

type htmlImageMatch struct {
	tagStart int
	tagEnd   int
	src      string
	alt      string
}

type mdImageMatch struct {
	start     int
	altEnd    int
	pathStart int
	pathEnd   int
	imagePath string
}

func extractMarkdownImages(content string) []mdImageMatch {
	var matches []mdImageMatch
	inFence := false
	i := 0
	for i < len(content) {
		if i+2 < len(content) && content[i:i+3] == "```" {
			inFence = !inFence
			i += 3
			continue
		}
		if inFence {
			i++
			continue
		}
		if i+1 < len(content) && content[i] == '!' && content[i+1] == '[' {
			altEndRel := strings.Index(content[i:], "](")
			if altEndRel == -1 {
				i += 2
				continue
			}
			altEnd := i + altEndRel
			if strings.ContainsRune(content[i:altEnd], '\n') {
				i += 2
				continue
			}
			pathStart := altEnd + 2
			pathEndRel := strings.IndexByte(content[pathStart:], ')')
			if pathEndRel == -1 {
				i += 2
				continue
			}
			pathEnd := pathStart + pathEndRel
			if strings.ContainsRune(content[pathStart:pathEnd], '\n') {
				i += 2
				continue
			}
			matches = append(matches, mdImageMatch{
				start:     i,
				altEnd:    altEnd,
				pathStart: pathStart,
				pathEnd:   pathEnd,
				imagePath: content[pathStart:pathEnd],
			})
			i = pathEnd + 1
			continue
		}
		i++
	}
	return matches
}

func extractHTMLImageTags(content string) []htmlImageMatch {
	var matches []htmlImageMatch
	inFence := false
	i := 0
	for i < len(content) {
		if i+2 < len(content) && content[i:i+3] == "```" {
			inFence = !inFence
			i += 3
			continue
		}
		if inFence {
			i++
			continue
		}
		if !strings.HasPrefix(content[i:], "<img") {
			i++
			continue
		}
		tagStart := i
		tagEnd := findTagEnd(content, i)
		if tagEnd == -1 {
			break
		}
		tag := content[tagStart:tagEnd]
		src := extractTagAttr(tag, "src")
		alt := extractTagAttr(tag, "alt")
		if src != "" {
			matches = append(matches, htmlImageMatch{tagStart, tagEnd, src, alt})
		}
		i = tagEnd
	}
	return matches
}

func findTagEnd(content string, start int) int {
	i := start + 1
	for i < len(content) {
		ch := content[i]
		if ch == '>' {
			return i + 1
		}
		if ch == '"' || ch == '\'' {
			quote := ch
			i++
			for i < len(content) && content[i] != quote {
				i++
			}
		}
		i++
	}
	return -1
}

func extractTagAttr(tag, attr string) string {
	for _, q := range []string{`"`, `'`} {
		needle := attr + "=" + q
		if idx := strings.Index(tag, needle); idx != -1 {
			rest := tag[idx+len(needle):]
			if end := strings.Index(rest, q); end != -1 {
				return rest[:end]
			}
		}
	}
	return ""
}

// ResolveImageURL rewrites HTB Academy 2.0 relative and /storage/ image paths to CDN /content/.
func ResolveImageURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, AcademyBase+"/storage/") {
		return CDNBase + "/content/" + strings.TrimPrefix(raw, AcademyBase+"/storage/")
	}
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		return raw
	}
	if strings.HasPrefix(raw, "/storage/") {
		return CDNBase + "/content/" + strings.TrimPrefix(raw, "/storage/")
	}
	if strings.HasPrefix(raw, "/content/") {
		return CDNBase + raw
	}
	if strings.HasPrefix(raw, "/") {
		return AcademyBase + raw
	}
	return AcademyBase + "/" + raw
}

// FixImageURLs rewrites relative and inline <img> image references to absolute URLs.
func FixImageURLs(sections []string) []string {
	result := make([]string, 0, len(sections))
	for _, sec := range sections {
		updated := FixRelativeImageURLs(sec)
		updated = fixHTMLImageTags(updated)
		result = append(result, updated)
	}
	return result
}

// FixRelativeImageURLs rewrites ![alt](relative) URLs outside fenced code blocks.
func FixRelativeImageURLs(content string) string {
	matches := extractMarkdownImages(content)
	result := content
	for i := len(matches) - 1; i >= 0; i-- {
		m := matches[i]
		if !strings.HasPrefix(m.imagePath, "http://") && !strings.HasPrefix(m.imagePath, "https://") {
			newPath := ResolveImageURL(m.imagePath)
			result = result[:m.pathStart] + newPath + result[m.pathEnd:]
		}
	}
	return result
}

func fixHTMLImageTags(content string) string {
	matches := extractHTMLImageTags(content)
	for i := len(matches) - 1; i >= 0; i-- {
		m := matches[i]
		mdImage := fmt.Sprintf("![%s](%s)", m.alt, ResolveImageURL(m.src))
		content = content[:m.tagStart] + mdImage + content[m.tagEnd:]
	}
	return content
}

type downloadedImage struct {
	localRelPath string
	dataURI      string
	fallbackURL  string
}

type imageFetchJob struct {
	fullURL string
	counter int
}

// ProcessImagesForVariants downloads every unique image concurrently once and
// produces both local-image (images/module-...) and Base64-embedded Markdown variants.
func ProcessImagesForVariants(sections []string, moduleID, targetDir string, saveLocal, saveEmbedded bool) ([]string, []string, error) {
	return ProcessImagesContext(context.Background(), sections, moduleID, targetDir, saveLocal, saveEmbedded)
}

func ProcessImagesContext(ctx context.Context, sections []string, moduleID, targetDir string, saveLocal, saveEmbedded bool) ([]string, []string, error) {
	if saveLocal {
		if err := os.MkdirAll(filepath.Join(targetDir, "images"), 0755); err != nil {
			return nil, nil, fmt.Errorf("could not create images directory: %w", err)
		}
	}

	type secPlan struct {
		mdMatches   []mdImageMatch
		mdURLs      []string
		htmlMatches []htmlImageMatch
	}
	plans := make([]secPlan, len(sections))
	jobsByURL := make(map[string]imageFetchJob)
	var orderedJobs []imageFetchJob
	counter := 0

	registerURL := func(raw string) string {
		fullURL := ResolveImageURL(raw)
		if _, exists := jobsByURL[fullURL]; !exists {
			counter++
			job := imageFetchJob{fullURL: fullURL, counter: counter}
			jobsByURL[fullURL] = job
			orderedJobs = append(orderedJobs, job)
		}
		return fullURL
	}

	for i, sec := range sections {
		mdMatches := extractMarkdownImages(sec)
		mdURLs := make([]string, len(mdMatches))
		for j, m := range mdMatches {
			mdURLs[j] = registerURL(m.imagePath)
		}
		htmlMatches := extractHTMLImageTags(sec)
		for _, m := range htmlMatches {
			registerURL(m.src)
		}
		plans[i] = secPlan{mdMatches: mdMatches, mdURLs: mdURLs, htmlMatches: htmlMatches}
	}

	results := make([]downloadedImage, len(orderedJobs))
	if len(orderedJobs) > 0 {
		var wg sync.WaitGroup
		for idx, job := range orderedJobs {
			wg.Add(1)
			go func(pos int, j imageFetchJob) {
				defer wg.Done()
				select {
				case imageSem <- struct{}{}:
				case <-ctx.Done():
					return
				}
				defer func() { <-imageSem }()
				results[pos] = fetchAndStoreImage(ctx, j.fullURL, moduleID, j.counter, targetDir, saveLocal, saveEmbedded)
			}(idx, job)
		}
		wg.Wait()
	}

	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	resultByURL := make(map[string]downloadedImage, len(orderedJobs))
	missing := 0
	for idx, job := range orderedJobs {
		img := results[idx]
		if (saveLocal && img.localRelPath == "") || (saveEmbedded && img.dataURI == "") {
			missing++
		}
		resultByURL[job.fullURL] = img
	}
	if missing > 0 {
		return nil, nil, fmt.Errorf("incomplete export: could not download or save %d of %d images", missing, len(orderedJobs))
	}

	localOut := make([]string, len(sections))
	var embedOut []string
	if saveEmbedded {
		embedOut = make([]string, len(sections))
	}

	for i, sec := range sections {
		plan := plans[i]
		localRes := sec
		embedRes := sec

		for j := len(plan.mdMatches) - 1; j >= 0; j-- {
			match := plan.mdMatches[j]
			item := resultByURL[plan.mdURLs[j]]
			localPath := item.fallbackURL
			if saveLocal && item.localRelPath != "" {
				localPath = item.localRelPath
			}
			localRes = localRes[:match.pathStart] + localPath + localRes[match.pathEnd:]

			if saveEmbedded {
				embPath := item.fallbackURL
				if item.dataURI != "" {
					embPath = item.dataURI
				}
				embedRes = embedRes[:match.pathStart] + embPath + embedRes[match.pathEnd:]
			}
		}

		if len(plan.htmlMatches) > 0 {
			localHTML := extractHTMLImageTags(localRes)
			for j := len(localHTML) - 1; j >= 0; j-- {
				m := localHTML[j]
				item := resultByURL[ResolveImageURL(m.src)]
				localPath := item.fallbackURL
				if saveLocal && item.localRelPath != "" {
					localPath = item.localRelPath
				}
				mdImg := fmt.Sprintf("![%s](%s)", m.alt, localPath)
				localRes = localRes[:m.tagStart] + mdImg + localRes[m.tagEnd:]
			}
			if saveEmbedded {
				embedHTML := extractHTMLImageTags(embedRes)
				for j := len(embedHTML) - 1; j >= 0; j-- {
					m := embedHTML[j]
					item := resultByURL[ResolveImageURL(m.src)]
					embPath := item.fallbackURL
					if item.dataURI != "" {
						embPath = item.dataURI
					}
					mdImg := fmt.Sprintf("![%s](%s)", m.alt, embPath)
					embedRes = embedRes[:m.tagStart] + mdImg + embedRes[m.tagEnd:]
				}
			}
		}

		localOut[i] = localRes
		if saveEmbedded {
			embedOut[i] = embedRes
		}
	}

	return localOut, embedOut, nil
}

func fetchAndStoreImage(ctx context.Context, fileURL, moduleID string, counter int, targetDir string, saveLocal, saveEmbedded bool) downloadedImage {
	out := downloadedImage{fallbackURL: fileURL}
	content, resolvedURL, err := fetchImageBytes(ctx, fileURL)
	if err != nil || len(content) == 0 {
		return out
	}
	if resolvedURL != "" {
		out.fallbackURL = resolvedURL
	}

	ext, mimeType := detectImageExtAndMIME(fileURL, content)
	if saveLocal {
		relPath := fmt.Sprintf("images/module-%s-%03d%s", moduleID, counter, ext)
		diskPath := filepath.Join(targetDir, filepath.FromSlash(relPath))
		if err := storage.WriteFile(diskPath, content); err == nil {
			out.localRelPath = relPath
		}
	}
	if saveEmbedded {
		out.dataURI = "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(content)
	}
	return out
}

func imageCandidateURLs(fileURL string) []string {
	candidates := []string{fileURL}
	add := func(u string) {
		for _, existing := range candidates {
			if existing == u {
				return
			}
		}
		candidates = append(candidates, u)
	}
	switch {
	case strings.HasPrefix(fileURL, CDNBase+"/content/"):
		suffix := strings.TrimPrefix(fileURL, CDNBase+"/content/")
		add(AcademyBase + "/app/storage/" + suffix)
		add(AcademyBase + "/storage/" + suffix)
		add(AcademyBase + "/content/" + suffix)
	case strings.HasPrefix(fileURL, AcademyBase+"/storage/"):
		suffix := strings.TrimPrefix(fileURL, AcademyBase+"/storage/")
		add(CDNBase + "/content/" + suffix)
		add(AcademyBase + "/app/storage/" + suffix)
	case strings.HasPrefix(fileURL, AcademyBase+"/"):
		add(CDNBase + strings.TrimPrefix(fileURL, AcademyBase))
	case strings.HasPrefix(fileURL, CDNBase+"/"):
		add(AcademyBase + strings.TrimPrefix(fileURL, CDNBase))
	}
	return candidates
}

func fetchImageBytes(ctx context.Context, fileURL string) ([]byte, string, error) {
	candidates := imageCandidateURLs(fileURL)
	var lastErr error
	for _, candidate := range candidates {
		content, _, err := getImageOnce(ctx, candidate)
		if err == nil {
			return content, candidate, nil
		}
		lastErr = err
	}
	return nil, fileURL, lastErr
}

func getImageOnce(ctx context.Context, imageURL string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, imageURL, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", browserUA)

	resp, err := imageHTTPClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes+1))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if len(body) > maxImageBytes {
		return nil, resp.StatusCode, fmt.Errorf("image exceeds size limit")
	}
	return body, resp.StatusCode, nil
}

// SafeImageExtension returns a safe lowercase image extension stripped of query strings.
func SafeImageExtension(rawURL string) string {
	u, err := url.Parse(rawURL)
	var ext string
	if err == nil {
		ext = strings.ToLower(path.Ext(u.Path))
	}
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".bmp":
		return ext
	default:
		return ""
	}
}

func detectImageExtAndMIME(rawURL string, content []byte) (string, string) {
	ext := SafeImageExtension(rawURL)
	if ext == "" {
		switch {
		case len(content) >= 8 && string(content[:8]) == "\x89PNG\r\n\x1a\n":
			ext = ".png"
		case len(content) >= 2 && string(content[:2]) == "\xff\xd8":
			ext = ".jpg"
		case len(content) >= 6 && string(content[:3]) == "GIF":
			ext = ".gif"
		case len(content) >= 12 && string(content[:4]) == "RIFF" && string(content[8:12]) == "WEBP":
			ext = ".webp"
		case strings.Contains(strings.ToLower(strings.TrimSpace(string(content[:min(len(content), 256)]))), "<svg"):
			ext = ".svg"
		}
	}
	switch ext {
	case ".png":
		return ext, "image/png"
	case ".jpg", ".jpeg":
		return ext, "image/jpeg"
	case ".gif":
		return ext, "image/gif"
	case ".webp":
		return ext, "image/webp"
	case ".svg":
		return ext, "image/svg+xml"
	case ".bmp":
		return ext, "image/bmp"
	default:
		detected := http.DetectContentType(content)
		if strings.HasPrefix(detected, "image/") {
			return ext, detected
		}
		return ext, "application/octet-stream"
	}
}
