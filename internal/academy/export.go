package academy

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/purpesec/htbmd-cli/internal/markdown"
	"github.com/purpesec/htbmd-cli/internal/storage"
)

type ModuleAuthor struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type SectionRef struct {
	ID int `json:"id"`
}

type ModuleData struct {
	ID               int           `json:"id"`
	Name             string        `json:"name"`
	Slug             string        `json:"slug"`
	State            string        `json:"state"`
	IsUnlocked       *bool         `json:"is_unlocked"`
	CubesToUnlock    cubePrice     `json:"cubes_to_unlock"`
	Progress         FlexInt       `json:"progress"`
	Category         FlexCategory  `json:"category"`
	Difficulty       FlexLabel     `json:"difficulty"`
	Author           *ModuleAuthor `json:"author"`
	CurrentSectionID int           `json:"current_section_id"`
	CurrentSection   *SectionRef   `json:"current_section"`
}

type Section struct {
	ID    int     `json:"id"`
	Title string  `json:"title"`
	Page  FlexInt `json:"page"`
}

type ExportOptions struct {
	Lang           string
	LocalImages    bool
	EmbedImages    bool
	GeneratePDF    bool
	RequirePDF     bool
	AutoUnlock     bool
	SkipExisting   bool
	OutputRoot     string
	OrganizeByArea bool
	OnStage        func(moduleID, stage string)
}

type ExportResult struct {
	ModuleID      string
	Title         string
	Area          string
	Slug          string
	OutputPath    string
	EmbeddedPath  string
	PDFPath       string
	PDFEngine     string
	PDFWarning    string
	SectionCount  int
	AutoUnlocked  bool
	SkippedExists bool
}

func isModuleLocked(meta ModuleData) bool {
	if strings.EqualFold(strings.TrimSpace(meta.State), "locked") {
		return true
	}
	return meta.IsUnlocked != nil && !*meta.IsUnlocked
}

func withLanguage(apiURL, lang string) string {
	if lang == "" {
		return apiURL
	}
	return apiURL + "?language=" + url.QueryEscape(lang)
}

func fetchModuleMetadata(ctx context.Context, client *http.Client, baseURL, moduleID, refererURL string) (ModuleData, error) {
	var resp struct {
		Data ModuleData `json:"data"`
	}
	err := getJSONContext(ctx, client, fmt.Sprintf("%s/api/v2/modules/%s", strings.TrimRight(baseURL, "/"), moduleID), refererURL, "module metadata", &resp)
	return resp.Data, err
}

func fetchModuleSections(ctx context.Context, client *http.Client, baseURL, moduleID, refererURL string) ([]Section, error) {
	var resp struct {
		Data []struct {
			Group    string    `json:"group"`
			Sections []Section `json:"sections"`
		} `json:"data"`
	}
	if err := getJSONContext(ctx, client, fmt.Sprintf("%s/api/v3/modules/%s/sections", strings.TrimRight(baseURL, "/"), moduleID), refererURL, "module sections", &resp); err != nil {
		return nil, err
	}
	var all []Section
	for _, g := range resp.Data {
		all = append(all, g.Sections...)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].Page < all[j].Page })
	return all, nil
}

func fetchSectionContent(ctx context.Context, client *http.Client, baseURL, moduleID string, sectionID int, lang string) (string, error) {
	base := strings.TrimRight(baseURL, "/")
	apiURL := withLanguage(fmt.Sprintf("%s/api/v2/modules/%s/sections/%d", base, moduleID, sectionID), lang)
	sectionReferer := fmt.Sprintf("%s/app/module/%s/section/%d", base, moduleID, sectionID)
	var resp struct {
		Data struct {
			Content *string `json:"content"`
		} `json:"data"`
	}
	if err := getJSONContext(ctx, client, apiURL, sectionReferer, fmt.Sprintf("section %d", sectionID), &resp); err != nil {
		return "", err
	}
	if resp.Data.Content == nil {
		return "", fmt.Errorf("section %d returned no content field", sectionID)
	}
	return strings.ReplaceAll(*resp.Data.Content, "\r\n", "\n"), nil
}

// ExportModule exports a single module outside a cancellable batch.
func ExportModule(client *http.Client, module ModuleRef, opts ExportOptions) (ExportResult, error) {
	return ExportModuleContext(context.Background(), client, module, opts)
}

// ExportModuleContext downloads a module (auto-unlocking free ones if enabled) and writes
// local Markdown (+ images/), Base64-embedded Markdown, and PDF.
func ExportModuleContext(ctx context.Context, client *http.Client, module ModuleRef, opts ExportOptions) (ExportResult, error) {
	return exportModule(ctx, client, BaseURL, module, opts)
}

// ExportModuleWithBase is the base-URL-injectable variant for tests.
func ExportModuleWithBase(client *http.Client, baseURL string, module ModuleRef, opts ExportOptions) (ExportResult, error) {
	return exportModule(context.Background(), client, baseURL, module, opts)
}

func exportModule(ctx context.Context, client *http.Client, baseURL string, module ModuleRef, opts ExportOptions) (ExportResult, error) {
	res := ExportResult{ModuleID: module.ID, Area: module.Area, Slug: module.Slug}
	setStage := func(stage string) {
		if opts.OnStage != nil {
			opts.OnStage(module.ID, stage)
		}
	}
	setStage("meta")

	meta, err := fetchModuleMetadata(ctx, client, baseURL, module.ID, module.RefererURL)
	if err != nil {
		return res, err
	}

	title := markdown.SanitizeFilename(meta.Name)
	res.Title = title
	if (meta.Author != nil && strings.EqualFold(meta.Author.Name, "letsdefendio")) ||
		strings.Contains(strings.ToLower(meta.Name), "letsdefend") {
		res.Area = "LetsDefend"
	} else if area := NormalizeArea(string(meta.Category)); area != "" {
		res.Area = area
	}

	slug := module.Slug
	if slug == "" {
		slug = strings.TrimSpace(meta.Slug)
	}
	if slug == "" {
		slug = Slugify(meta.Name)
	}
	if slug == "" {
		slug = "module-" + module.ID
	}
	res.Slug = slug

	targetDir := opts.OutputRoot
	if targetDir == "" {
		targetDir = "."
	}
	if opts.OrganizeByArea {
		areaDir := res.Area
		if areaDir == "" {
			areaDir = "Other"
		}
		targetDir = filepath.Join(targetDir, markdown.SanitizeFilename(areaDir), slug)
	}

	lang := strings.ToLower(strings.TrimSpace(opts.Lang))
	if lang == "" {
		lang = "en"
	}
	if Slugify(lang) != lang {
		return res, fmt.Errorf("invalid language code %q", opts.Lang)
	}
	source := fmt.Sprintf("%s/app/module/%s", strings.TrimRight(baseURL, "/"), module.ID)
	// Preserve the first export's conventional name and keep other languages
	// (including their local images) separate from it.
	imageID := module.ID
	metaFor := func(name string) (markdown.FrontmatterMeta, error) {
		return markdown.ReadExportMeta(filepath.Join(targetDir, name+".md"))
	}
	matches := func(m markdown.FrontmatterMeta) bool {
		return m.ModuleID == module.ID && m.Lang == lang && m.URL == source
	}
	existing, readErr := metaFor(title)
	if readErr == nil && !matches(existing) {
		imageID += "-" + lang
		title += "-" + imageID
		existing, readErr = metaFor(title)
		if readErr == nil && !matches(existing) {
			return res, fmt.Errorf("refusing to replace unrelated document %q", title)
		}
	}
	if readErr != nil && !os.IsNotExist(readErr) {
		return res, readErr
	}
	res.Title = title
	outFile := filepath.Join(targetDir, title+".md")
	embeddedFile := filepath.Join(targetDir, title+"-embedded.md")
	pdfFile := filepath.Join(targetDir, title+".pdf")
	res.OutputPath = outFile
	if opts.EmbedImages {
		res.EmbeddedPath = embeddedFile
	}
	if opts.GeneratePDF {
		res.PDFPath = pdfFile
	}

	reusable := opts.SkipExisting && matches(existing) && existing.Slug == slug &&
		existing.LocalImages == opts.LocalImages
	if reusable && opts.LocalImages {
		reusable = markdown.HasLocalImages(outFile)
	}
	if reusable && opts.EmbedImages {
		embedded, err := markdown.ReadExportMeta(embeddedFile)
		reusable = err == nil && matches(embedded) && embedded.Slug == slug
	}
	if reusable {
		if !opts.GeneratePDF || artifactCurrent(outFile, pdfFile) {
			res.SkippedExists = true
			return res, nil
		}
		srcMD := outFile
		if opts.EmbedImages && markdown.FileNonEmpty(embeddedFile) {
			srcMD = embeddedFile
		}
		if rawMD, readErr := os.ReadFile(srcMD); readErr == nil {
			setStage("pdf")
			engine, pdfErr := markdown.ConvertToPDFContext(ctx, title, string(rawMD), targetDir, pdfFile)
			if pdfErr != nil {
				if err := ctx.Err(); err != nil {
					return res, err
				}
				res.PDFPath = ""
				res.PDFWarning = pdfErr.Error()
				if opts.RequirePDF {
					return res, pdfErr
				}
			} else {
				res.PDFEngine = engine
			}
			return res, nil
		}
	}

	if isModuleLocked(meta) {
		if !meta.CubesToUnlock.free() {
			if meta.CubesToUnlock.value == nil {
				return res, fmt.Errorf("module %s has no confirmed price; unlock it manually", module.ID)
			}
			return res, &ErrModuleLockedPaid{ModuleID: module.ID, ModuleName: meta.Name, Cubes: *meta.CubesToUnlock.value}
		}
		if !opts.AutoUnlock {
			return res, fmt.Errorf("module %q (ID %s) is locked (Free / 0 Cubes); unlock it or enable -auto_unlock", meta.Name, module.ID)
		}
		setStage("unlock")
		if err := unlockModule(ctx, client, baseURL, module.ID); err != nil {
			return res, err
		}
		res.AutoUnlocked = true
		if refreshed, rErr := fetchModuleMetadata(ctx, client, baseURL, module.ID, module.RefererURL); rErr == nil {
			meta = refreshed
		}
	}

	sectionsReferer := module.RefererURL
	if meta.CurrentSectionID > 0 {
		sectionsReferer = fmt.Sprintf("%s/app/module/%s/section/%d", strings.TrimRight(baseURL, "/"), module.ID, meta.CurrentSectionID)
	} else if meta.CurrentSection != nil && meta.CurrentSection.ID > 0 {
		sectionsReferer = fmt.Sprintf("%s/app/module/%s/section/%d", strings.TrimRight(baseURL, "/"), module.ID, meta.CurrentSection.ID)
	}

	setStage("sec")
	sections, err := fetchModuleSections(ctx, client, baseURL, module.ID, sectionsReferer)
	if err != nil {
		return res, err
	}
	if len(sections) == 0 {
		return res, fmt.Errorf("module %q (ID %s) returned no sections", meta.Name, module.ID)
	}
	res.SectionCount = len(sections)

	pagesContent := make([]string, len(sections))
	firstContent, err := fetchSectionContent(ctx, client, baseURL, module.ID, sections[0].ID, opts.Lang)
	if err != nil {
		var statusErr *HTTPStatusError
		if !res.AutoUnlocked && opts.AutoUnlock && meta.CubesToUnlock.free() &&
			errors.As(err, &statusErr) && statusErr.StatusCode == http.StatusForbidden {
			setStage("unlock")
			if unlockErr := unlockModule(ctx, client, baseURL, module.ID); unlockErr != nil {
				return res, unlockErr
			}
			res.AutoUnlocked = true
			setStage("sec")
			firstContent, err = fetchSectionContent(ctx, client, baseURL, module.ID, sections[0].ID, opts.Lang)
		}
		if err != nil {
			return res, err
		}
	}
	pagesContent[0] = firstContent

	if len(sections) > 1 {
		var wg sync.WaitGroup
		var errMu sync.Mutex
		var firstErr error
		sectionWorkers := make(chan struct{}, 4)

		for i := 1; i < len(sections); i++ {
			wg.Add(1)
			go func(idx int, sec Section) {
				defer wg.Done()
				sectionWorkers <- struct{}{}
				defer func() { <-sectionWorkers }()

				errMu.Lock()
				failed := firstErr != nil
				errMu.Unlock()
				if failed {
					return
				}
				content, sErr := fetchSectionContent(ctx, client, baseURL, module.ID, sec.ID, opts.Lang)
				if sErr != nil {
					errMu.Lock()
					if firstErr == nil {
						firstErr = sErr
					}
					errMu.Unlock()
					return
				}
				pagesContent[idx] = content
			}(i, sections[i])
		}
		wg.Wait()
		if firstErr != nil {
			return res, firstErr
		}
	}

	hasContent := false
	for _, page := range pagesContent {
		if strings.TrimSpace(page) != "" {
			hasContent = true
			break
		}
	}
	if !hasContent {
		return res, fmt.Errorf("module %s returned only empty sections", module.ID)
	}
	if err := os.MkdirAll(targetDir, 0755); err != nil {
		return res, fmt.Errorf("could not create output directory %s: %w", targetDir, err)
	}

	var localSections, embeddedSections []string
	if opts.LocalImages || opts.EmbedImages {
		setStage("img")
		localSections, embeddedSections, err = markdown.ProcessImagesContext(ctx, pagesContent, imageID, targetDir, opts.LocalImages, opts.EmbedImages)
		if err != nil {
			return res, err
		}
	} else {
		localSections = markdown.FixImageURLs(pagesContent)
	}

	if err := ctx.Err(); err != nil {
		return res, err
	}
	fmMeta := markdown.FrontmatterMeta{
		Title:       title,
		ModuleID:    module.ID,
		Area:        res.Area,
		Difficulty:  string(meta.Difficulty),
		URL:         source,
		Lang:        lang,
		Slug:        slug,
		LocalImages: opts.LocalImages,
	}

	localBody := markdown.Clean(localSections)
	localMD := markdown.PrependFrontmatter(localBody, fmMeta)
	pdfSourceMD := localBody
	if opts.EmbedImages {
		embeddedBody := markdown.Clean(embeddedSections)
		embeddedMD := markdown.PrependFrontmatter(embeddedBody, fmMeta)
		if err := storage.WriteFile(embeddedFile, []byte(embeddedMD)); err != nil {
			return res, fmt.Errorf("could not write %s: %w", embeddedFile, err)
		}
		pdfSourceMD = embeddedBody
	}
	// Publish the main document last; it identifies the export to the index.
	if err := storage.WriteFile(outFile, []byte(localMD)); err != nil {
		return res, fmt.Errorf("could not write %s: %w", outFile, err)
	}

	if opts.GeneratePDF {
		setStage("pdf")
		engine, pdfErr := markdown.ConvertToPDFContext(ctx, title, pdfSourceMD, targetDir, pdfFile)
		if pdfErr != nil {
			if err := ctx.Err(); err != nil {
				return res, err
			}
			res.PDFPath = ""
			res.PDFWarning = pdfErr.Error()
			if opts.RequirePDF {
				return res, pdfErr
			}
		} else {
			res.PDFEngine = engine
		}
	}

	return res, nil
}

func artifactCurrent(source, output string) bool {
	src, err := os.Stat(source)
	if err != nil {
		return false
	}
	out, err := os.Stat(output)
	return err == nil && out.Mode().IsRegular() && out.Size() > 0 && !out.ModTime().Before(src.ModTime())
}
