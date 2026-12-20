package markdown

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/purpesec/htbmd-cli/internal/parallel"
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

type downloadedImage struct {
	localRelPath string
	dataURI      []byte
	fallbackURL  string
}

type imageEdit struct {
	start, end int
	alt        string
	job        int
}

// ProcessImagesForVariants downloads every unique image concurrently once and
// produces both local-image (images/module-...) and Base64-embedded Markdown variants.
func ProcessImagesForVariants(sections []string, moduleID, targetDir string, saveLocal, saveEmbedded bool) ([]string, []string, error) {
	return ProcessImagesContext(context.Background(), sections, moduleID, targetDir, saveLocal, saveEmbedded)
}

func ProcessImagesContext(ctx context.Context, sections []string, moduleID, targetDir string, saveLocal, saveEmbedded bool) ([]string, []string, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if saveLocal {
		if err := os.MkdirAll(filepath.Join(targetDir, "images"), 0755); err != nil {
			return nil, nil, fmt.Errorf("could not create images directory: %w", err)
		}
	}

	if !saveLocal && !saveEmbedded {
		return FixImageURLs(sections), nil, nil
	}
	plans := make([][]imageEdit, len(sections))
	jobsByURL := make(map[string]int)
	var urls []string
	registerURL := func(raw string) int {
		fullURL := ResolveImageURL(raw)
		if idx, exists := jobsByURL[fullURL]; exists {
			return idx
		}
		idx := len(urls)
		jobsByURL[fullURL] = idx
		urls = append(urls, fullURL)
		return idx
	}

	for i, sec := range sections {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		// Preserve existing filenames: Markdown images are numbered before
		// HTML ones within a section, independent of network completion order.
		md, tags := extractMarkdownImages(sec), extractHTMLImageTags(sec)
		edits := make([]imageEdit, 0, len(md)+len(tags))
		for _, m := range md {
			edits = append(edits, imageEdit{m.start, m.pathEnd + 1, sec[m.start+2 : m.altEnd], registerURL(m.imagePath)})
		}
		for _, m := range tags {
			edits = append(edits, imageEdit{m.tagStart, m.tagEnd, m.alt, registerURL(m.src)})
		}
		if len(md) > 0 && len(tags) > 0 {
			slices.SortFunc(edits, func(a, b imageEdit) int { return a.start - b.start })
		}
		plans[i] = edits
	}

	results := make([]downloadedImage, len(urls))
	err := parallel.For(ctx, len(urls), maxImageInflight, func(ctx context.Context, i int) error {
		// The semaphore also caps simultaneous downloads across modules.
		select {
		case imageSem <- struct{}{}:
		case <-ctx.Done():
			return ctx.Err()
		}
		defer func() { <-imageSem }()
		results[i] = fetchAndStoreImage(ctx, urls[i], moduleID, i+1, targetDir, saveLocal, saveEmbedded)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	missing := 0
	for _, img := range results {
		if (saveLocal && img.localRelPath == "") || (saveEmbedded && len(img.dataURI) == 0) {
			missing++
		}
	}
	if missing > 0 {
		return nil, nil, fmt.Errorf("incomplete export: could not download or save %d of %d images", missing, len(results))
	}

	localOut := make([]string, len(sections))
	var embedOut []string
	if saveEmbedded {
		embedOut = make([]string, len(sections))
	}

	for i, sec := range sections {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		localOut[i] = renderImages(sec, plans[i], results, false)
		if saveEmbedded {
			embedOut[i] = renderImages(sec, plans[i], results, true)
		}
	}

	return localOut, embedOut, nil
}

// Render from the original offsets. Never rescan encoded data or copy an
// already-rendered prefix just to replace the next image.
func renderImages(section string, edits []imageEdit, images []downloadedImage, embedded bool) string {
	if len(edits) == 0 {
		return section
	}
	var b strings.Builder
	size := len(section)
	if embedded {
		for _, edit := range edits {
			size += len(images[edit.job].dataURI)
		}
	}
	b.Grow(size)
	pos := 0
	for _, edit := range edits {
		if edit.start < pos { // A nested tag inside another image's alt text.
			continue
		}
		b.WriteString(section[pos:edit.start])
		b.WriteString("![")
		b.WriteString(edit.alt)
		b.WriteString("](")
		img := images[edit.job]
		switch {
		case embedded:
			b.Write(img.dataURI)
		case img.localRelPath != "":
			b.WriteString(img.localRelPath)
		default:
			b.WriteString(img.fallbackURL)
		}
		b.WriteByte(')')
		pos = edit.end
	}
	b.WriteString(section[pos:])
	return b.String()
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
		prefix := "data:" + mimeType + ";base64,"
		out.dataURI = make([]byte, len(prefix)+base64.StdEncoding.EncodedLen(len(content)))
		copy(out.dataURI, prefix)
		base64.StdEncoding.Encode(out.dataURI[len(prefix):], content)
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
	if resp.ContentLength > maxImageBytes {
		return nil, resp.StatusCode, fmt.Errorf("image exceeds size limit")
	}
	var body bytes.Buffer
	if resp.ContentLength > 0 {
		// Cap the initial allocation even when the server exaggerates the size.
		body.Grow(int(min(resp.ContentLength, 1<<20)) + bytes.MinRead)
	}
	if _, err := body.ReadFrom(io.LimitReader(resp.Body, maxImageBytes+1)); err != nil {
		return nil, resp.StatusCode, err
	}
	if body.Len() > maxImageBytes {
		return nil, resp.StatusCode, fmt.Errorf("image exceeds size limit")
	}
	return body.Bytes(), resp.StatusCode, nil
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
