package academy

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/net/html"
)

const (
	catalogueURL      = BaseURL + "/catalogue"
	cataloguePathsURL = catalogueURL + "/paths"
	previewPrefix     = "/course/preview/"
	maxCatalogueHTML  = 4 << 20
	maxCataloguePages = 50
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

type apiPaginationMeta struct {
	CurrentPage int `json:"current_page"`
	LastPage    int `json:"last_page"`
	PerPage     int `json:"per_page"`
	Total       int `json:"total"`
}

type apiModuleListItem struct {
	ID                     int          `json:"id"`
	Name                   string       `json:"name"`
	Slug                   string       `json:"slug"`
	Description            string       `json:"description"`
	Logo                   string       `json:"logo"`
	Type                   string       `json:"type"`
	IsMiniModule           bool         `json:"is_mini_module"`
	IsFavourite            bool         `json:"is_favourite"`
	Category               FlexCategory `json:"category"`
	Difficulty             FlexLabel    `json:"difficulty"`
	State                  string       `json:"state"`
	IsUnlocked             *bool        `json:"is_unlocked"`
	CubesToUnlock          cubePrice    `json:"cubes_to_unlock"`
	Progress               FlexInt      `json:"progress"`
	CompletedSectionsCount FlexInt      `json:"completed_sections_count"`
	SectionsCount          FlexInt      `json:"sections_count"`
}

func isLetsDefendListItem(item apiModuleListItem) bool {
	if strings.Contains(strings.ToLower(item.Name), "letsdefend") ||
		strings.Contains(strings.ToLower(item.Description), "letsdefend") {
		return true
	}
	return item.ID >= 325 && strings.EqualFold(item.Type, "mini") && !item.IsMiniModule &&
		strings.HasSuffix(strings.ToLower(strings.TrimSpace(item.Logo)), ".jpg")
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

// FetchAuthenticatedCatalogue loads all modules from /api/v2/modules concurrently (per_page=50).
func FetchAuthenticatedCatalogue(client *http.Client) ([]Module, error) {
	return FetchAuthenticatedCatalogueWithBase(client, BaseURL)
}

// FetchAuthenticatedCatalogueWithBase is the base-URL-injectable variant for tests.
func FetchAuthenticatedCatalogueWithBase(client *http.Client, baseURL string) ([]Module, error) {
	base := strings.TrimRight(baseURL, "/")
	var firstResp struct {
		Data []apiModuleListItem `json:"data"`
		Meta apiPaginationMeta   `json:"meta"`
	}
	if err := getJSON(client, base+"/api/v2/modules?per_page=50&page=1", base+"/app/modules", "modules list (page 1)", &firstResp); err != nil {
		return nil, err
	}

	lastPage := firstResp.Meta.LastPage
	if lastPage > maxCataloguePages {
		lastPage = maxCataloguePages
	}
	pageItems := make([][]apiModuleListItem, max(1, lastPage))
	pageItems[0] = firstResp.Data

	if lastPage > 1 {
		var wg sync.WaitGroup
		var errMu sync.Mutex
		var firstErr error
		for page := 2; page <= lastPage; page++ {
			wg.Add(1)
			go func(p int) {
				defer wg.Done()
				var resp struct {
					Data []apiModuleListItem `json:"data"`
				}
				urlStr := fmt.Sprintf("%s/api/v2/modules?per_page=50&page=%d", base, p)
				if err := getJSON(client, urlStr, base+"/app/modules", fmt.Sprintf("modules list (page %d)", p), &resp); err != nil {
					errMu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					errMu.Unlock()
					return
				}
				pageItems[p-1] = resp.Data
			}(page)
		}
		wg.Wait()
		if firstErr != nil {
			return nil, firstErr
		}
	}

	var modules []Module
	seen := make(map[int]bool, len(firstResp.Data)*max(1, lastPage))
	for _, items := range pageItems {
		for _, item := range items {
			if item.ID <= 0 || seen[item.ID] {
				continue
			}
			seen[item.ID] = true
			state := strings.TrimSpace(item.State)
			unlocked := state != "" && !strings.EqualFold(state, "locked")
			if item.IsUnlocked != nil {
				unlocked = *item.IsUnlocked
				if !unlocked {
					state = "locked"
				}
			}
			if state == "" && item.IsUnlocked != nil {
				if unlocked {
					state = "unlocked"
				} else {
					state = "locked"
				}
			}
			slug := strings.TrimSpace(item.Slug)
			if slug == "" {
				slug = Slugify(item.Name)
			}
			if slug == "" {
				slug = fmt.Sprintf("module-%d", item.ID)
			}
			area := NormalizeArea(string(item.Category))
			if isLetsDefendListItem(item) {
				area = "LetsDefend"
			}
			modules = append(modules, Module{
				ID:                item.ID,
				Name:              item.Name,
				Slug:              slug,
				PreviewURL:        fmt.Sprintf("%s/app/module/%d", BaseURL, item.ID),
				Area:              area,
				Difficulty:        string(item.Difficulty),
				State:             state,
				Unlocked:          unlocked,
				CostCubes:         item.CubesToUnlock.value,
				Progress:          int(item.Progress),
				CompletedSections: int(item.CompletedSectionsCount),
				SectionsCount:     int(item.SectionsCount),
				IsFavourite:       item.IsFavourite,
			})
		}
	}

	if len(modules) == 0 {
		return nil, fmt.Errorf("HTB Academy API returned no modules")
	}
	SortByName(modules)
	return modules, nil
}

// FetchPublicCatalogue scrapes the public /catalogue page without authentication.
func FetchPublicCatalogue(client *http.Client) ([]Module, error) {
	doc, err := fetchHTML(context.Background(), client, catalogueURL)
	if err != nil {
		return nil, err
	}
	modules := parseCatalogueHTML(doc)
	if len(modules) == 0 {
		return nil, fmt.Errorf("no module entries found in the public HTB Academy catalogue")
	}
	return modules, nil
}

// AddPublicCosts enriches public catalogue entries with unlock costs inferred from /catalogue/paths.
func AddPublicCosts(client *http.Client, modules []Module) error {
	doc, err := fetchHTML(context.Background(), client, cataloguePathsURL)
	if err != nil {
		return err
	}
	costs := parseCatalogueCosts(doc)
	for i := range modules {
		if modules[i].CostCubes != nil {
			continue
		}
		if cost, ok := costs[modules[i].Slug]; ok {
			c := cost
			modules[i].CostCubes = &c
		}
	}
	return nil
}

// LoadCatalogue reports nonfatal fallback and missing cost data separately.
func LoadCatalogue(publicClient, authClient *http.Client, forcePublic, includePublicCosts bool) (modules []Module, usedAuth bool, warning string, err error) {
	if !forcePublic && authClient != nil {
		if mods, err := FetchAuthenticatedCatalogue(authClient); err == nil {
			return mods, true, "", nil
		} else {
			warning = fmt.Sprintf("Using public catalogue: %v", err)
		}
	}
	mods, err := FetchPublicCatalogue(publicClient)
	if err != nil {
		return nil, false, warning, err
	}
	if includePublicCosts {
		if err := AddPublicCosts(publicClient, mods); err != nil {
			warning = strings.TrimSpace(warning + " Missing public costs: " + err.Error())
		}
	}
	return mods, false, warning, nil
}

func SortByName(modules []Module) {
	sort.Slice(modules, func(i, j int) bool {
		l, r := strings.ToLower(modules[i].Name), strings.ToLower(modules[j].Name)
		if l == r {
			if modules[i].Slug != modules[j].Slug {
				return modules[i].Slug < modules[j].Slug
			}
			return modules[i].ID < modules[j].ID
		}
		return l < r
	})
}

func SortGroupedByArea(modules []Module) {
	sort.Slice(modules, func(i, j int) bool {
		ao, bo := AreaOrder(modules[i].Area), AreaOrder(modules[j].Area)
		if ao != bo {
			return ao < bo
		}
		l, r := strings.ToLower(modules[i].Name), strings.ToLower(modules[j].Name)
		if l == r {
			return modules[i].ID < modules[j].ID
		}
		return l < r
	})
}

func FindModules(modules []Module, query string) []Module {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]Module, 0, len(modules))
	for _, m := range modules {
		if q == "" ||
			strings.Contains(strings.ToLower(m.Name), q) ||
			strings.Contains(strings.ToLower(m.Slug), q) ||
			strings.Contains(strings.ToLower(m.Difficulty), q) ||
			(m.ID > 0 && strconv.Itoa(m.ID) == q) ||
			fuzzySubsequence(strings.ToLower(m.Name), q) {
			out = append(out, m)
		}
	}
	return out
}

func FilterByDifficulty(modules []Module, diff string) []Module {
	d := strings.ToLower(strings.TrimSpace(diff))
	if d == "" || d == "all" {
		return modules
	}
	out := make([]Module, 0, len(modules))
	for _, m := range modules {
		if strings.EqualFold(strings.TrimSpace(m.Difficulty), d) {
			out = append(out, m)
		}
	}
	return out
}

// fuzzySubsequence matches multi-word or fuzzy queries cleanly (all space-separated terms must match).
func fuzzySubsequence(haystack, query string) bool {
	terms := strings.Fields(query)
	if len(terms) == 0 {
		return true
	}
	for _, term := range terms {
		if !strings.Contains(haystack, term) {
			// Check ordered character subsequence as fallback
			remaining := haystack
			matched := true
			for _, tr := range term {
				var found bool
				_, remaining, found = strings.Cut(remaining, string(tr))
				if !found {
					matched = false
					break
				}
			}
			if !matched {
				return false
			}
		}
	}
	return true
}

func FilterByArea(modules []Module, area string) []Module {
	t := strings.ToLower(strings.TrimSpace(area))
	if t == "" || t == "all" || t == "todas" || t == "*" {
		return modules
	}
	norm := strings.ToLower(NormalizeArea(area))
	out := make([]Module, 0, len(modules))
	for _, m := range modules {
		if strings.ToLower(strings.TrimSpace(m.Area)) == norm {
			out = append(out, m)
		}
	}
	return out
}

func FilterAvailable(modules []Module) []Module {
	out := make([]Module, 0, len(modules))
	for _, m := range modules {
		if IsAvailable(m) {
			out = append(out, m)
		}
	}
	return out
}

func PositiveID(id string) bool {
	n, err := strconv.ParseUint(id, 10, 64)
	return err == nil && n > 0
}

func academyLink(href string) (*url.URL, bool) {
	link, err := url.Parse(href)
	if err != nil {
		return nil, false
	}
	base, _ := url.Parse(BaseURL)
	link = base.ResolveReference(link)
	return link, IsAcademyURL(link)
}

func fetchHTML(ctx context.Context, client *http.Client, pageURL string) (*html.Node, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not load %s: %w", pageURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("could not load %s: HTTP %d", pageURL, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxCatalogueHTML+1))
	if err != nil {
		return nil, fmt.Errorf("could not read %s: %w", pageURL, err)
	}
	if len(body) > maxCatalogueHTML {
		return nil, fmt.Errorf("public page exceeds size limit: %s", pageURL)
	}
	return html.Parse(bytes.NewReader(body))
}

func previewSlug(path string) string {
	slug, ok := strings.CutPrefix(strings.TrimSuffix(path, "/"), previewPrefix)
	if !ok || slug == "" {
		return ""
	}
	for _, c := range slug {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return ""
		}
	}
	return slug
}

func elementAttr(node *html.Node, key string) string {
	for _, attr := range node.Attr {
		if attr.Key == key {
			return attr.Val
		}
	}
	return ""
}

func elementText(node *html.Node) string {
	var text strings.Builder
	for child := range node.Descendants() {
		if child.Type == html.TextNode {
			text.WriteString(child.Data)
		}
	}
	return strings.Join(strings.Fields(text.String()), " ")
}

func parseCatalogueHTML(doc *html.Node) []Module {
	var modules []Module
	seen := make(map[string]bool)
	for node := range doc.Descendants() {
		if node.Type != html.ElementNode || node.Data != "a" {
			continue
		}
		link, ok := academyLink(elementAttr(node, "href"))
		if !ok {
			continue
		}
		slug := previewSlug(link.Path)
		if slug == "" || seen[slug] {
			continue
		}
		var name, area, difficulty string
		for child := range node.Descendants() {
			if child.Type != html.ElementNode {
				continue
			}
			classes := strings.Fields(elementAttr(child, "class"))
			switch {
			case name == "" && slices.Contains(classes, "module-name"):
				name = elementText(child)
			case slices.Contains(classes, "badge"):
				text := elementText(child)
				switch text {
				case "General", "Offensive", "Defensive", "Purple":
					if area == "" {
						area = text
					}
				case "Fundamental", "Easy", "Medium", "Hard":
					if difficulty == "" {
						difficulty = text
					}
				}
			}
		}
		if name != "" {
			if strings.Contains(strings.ToLower(name), "letsdefend") {
				area = "LetsDefend"
			}
			modules = append(modules, Module{
				Name:       name,
				Slug:       slug,
				PreviewURL: BaseURL + previewPrefix + slug,
				Area:       area,
				Difficulty: difficulty,
			})
			seen[slug] = true
		}
	}
	SortByName(modules)
	return modules
}

func parseCatalogueCosts(doc *html.Node) map[string]int {
	costs := make(map[string]int)
	conflicting := make(map[string]bool)
	for card := range doc.Descendants() {
		if card.Type != html.ElementNode || card.Data != "div" {
			continue
		}
		classes := strings.Fields(elementAttr(card, "class"))
		if !slices.Contains(classes, "rounded-lg") || !slices.Contains(classes, "border-gray-medium") {
			continue
		}
		slug, cost, ok := moduleCostFromCard(card)
		if !ok || conflicting[slug] {
			continue
		}
		if prev, found := costs[slug]; found && prev != cost {
			delete(costs, slug)
			conflicting[slug] = true
			continue
		}
		costs[slug] = cost
	}
	return costs
}

func moduleCostFromCard(card *html.Node) (string, int, bool) {
	var slug string
	cost := -1
	for node := range card.Descendants() {
		if node.Type != html.ElementNode {
			continue
		}
		if node.Data == "a" {
			if link, ok := academyLink(elementAttr(node, "href")); ok {
				if candidate := previewSlug(link.Path); candidate != "" {
					if slug != "" && slug != candidate {
						return "", 0, false
					}
					slug = candidate
				}
			}
		}
		if elementAttr(node, "data-title") == "Reward" {
			raw, ok := strings.CutPrefix(elementText(node), "Reward: +")
			if !ok {
				return "", 0, false
			}
			var val int
			switch raw {
			case "0":
				val = 0
			case "10":
				val = 50
			case "20":
				val = 100
			case "100":
				val = 500
			case "200":
				val = 1000
			default:
				return "", 0, false
			}
			if cost != -1 && cost != val {
				return "", 0, false
			}
			cost = val
		}
	}
	return slug, cost, slug != "" && cost >= 0
}

func moduleRefFromPath(path string) (ModuleRef, bool) {
	path = strings.TrimSuffix(path, "/")
	if id, ok := strings.CutPrefix(path, "/module/details/"); ok && PositiveID(id) {
		return ModuleRef{ID: id, RefererURL: BaseURL + "/app/module/" + id}, true
	}
	path = strings.TrimPrefix(path, "/app")
	rest, ok := strings.CutPrefix(path, "/module/")
	if !ok {
		return ModuleRef{}, false
	}
	parts := strings.Split(rest, "/")
	if (len(parts) != 1 && len(parts) != 3) || !PositiveID(parts[0]) {
		return ModuleRef{}, false
	}
	if len(parts) == 3 && (parts[1] != "section" || !PositiveID(parts[2])) {
		return ModuleRef{}, false
	}
	return ModuleRef{ID: parts[0], RefererURL: BaseURL + "/app" + path}, true
}

func resolvePreview(ctx context.Context, client *http.Client, previewURL string) (ModuleRef, error) {
	doc, err := fetchHTML(ctx, client, previewURL)
	if err != nil {
		return ModuleRef{}, err
	}
	var found ModuleRef
	for node := range doc.Descendants() {
		if node.Type != html.ElementNode || node.Data != "a" || !strings.EqualFold(elementText(node), "Start Module") {
			continue
		}
		link, ok := academyLink(elementAttr(node, "href"))
		if !ok {
			continue
		}
		if mod, ok := moduleRefFromPath(link.Path); ok {
			if found.ID != "" && found.ID != mod.ID {
				return ModuleRef{}, fmt.Errorf("conflicting module links on %s", previewURL)
			}
			found = mod
		}
	}
	if found.ID == "" {
		return ModuleRef{}, fmt.Errorf("could not find a Start Module link on %s", previewURL)
	}
	return found, nil
}

// ResolveModule resolves a numeric ID, Academy URL, preview URL, exact name, or slug.
func ResolveModule(client *http.Client, input string, preloaded []Module) (ModuleRef, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return ModuleRef{}, fmt.Errorf("-m requires a module ID, name, or URL")
	}
	if PositiveID(input) {
		return ModuleRef{ID: input, RefererURL: BaseURL + "/app/module/" + input}, nil
	}
	if strings.Contains(input, "://") || strings.HasPrefix(input, "/") {
		link, err := url.Parse(input)
		if err != nil || !IsAcademyURL(link) {
			return ModuleRef{}, fmt.Errorf("-m requires an HTTPS URL on academy.hackthebox.com")
		}
		if mod, ok := moduleRefFromPath(link.Path); ok {
			return mod, nil
		}
		if slug := previewSlug(link.Path); slug != "" {
			ref, err := resolvePreview(context.Background(), client, BaseURL+previewPrefix+slug)
			if err == nil {
				ref.Slug = slug
			}
			return ref, err
		}
		return ModuleRef{}, fmt.Errorf("unrecognized HTB Academy module URL")
	}

	modules := preloaded
	if len(modules) == 0 {
		var err error
		modules, err = FetchPublicCatalogue(client)
		if err != nil {
			return ModuleRef{}, err
		}
	}
	var match *Module
	for i := range modules {
		m := &modules[i]
		if strings.EqualFold(m.Name, input) || strings.EqualFold(m.Slug, input) {
			if match != nil {
				return ModuleRef{}, fmt.Errorf("multiple modules match %q; use module ID or URL", input)
			}
			match = m
		}
	}
	if match == nil {
		return ModuleRef{}, fmt.Errorf("no exact match for %q", input)
	}
	return RefFromModule(client, *match)
}

// RefFromModule converts a catalogue Module into a ModuleRef (resolving preview if needed).
func RefFromModule(publicClient *http.Client, m Module) (ModuleRef, error) {
	return RefFromModuleContext(context.Background(), publicClient, m)
}

func RefFromModuleContext(ctx context.Context, publicClient *http.Client, m Module) (ModuleRef, error) {
	if m.ID > 0 {
		return ModuleRef{
			ID:         strconv.Itoa(m.ID),
			RefererURL: fmt.Sprintf("%s/app/module/%d", BaseURL, m.ID),
			Area:       m.Area,
			Slug:       m.Slug,
		}, nil
	}
	ref, err := resolvePreview(ctx, publicClient, m.PreviewURL)
	if err == nil {
		ref.Area = m.Area
		ref.Slug = m.Slug
	}
	return ref, err
}
