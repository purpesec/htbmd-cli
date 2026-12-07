package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
)

const (
	catalogueURL      = academyBase + "/catalogue"
	cataloguePathsURL = catalogueURL + "/paths"
	previewPrefix     = "/course/preview/"
	maxCatalogueHTML  = 4 << 20
)

type catalogueModule struct {
	Name       string `json:"name"`
	Slug       string `json:"slug"`
	PreviewURL string `json:"previewURL"`
	Area       string `json:"area"`
	CostCubes  *int   `json:"costCubes"`
}

type moduleRef struct {
	id         string
	refererURL string
}

func newCatalogueClient() *http.Client {
	return &http.Client{
		Timeout: 20 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 || !isAcademyURL(req.URL) {
				return fmt.Errorf("refusing catalogue redirect")
			}
			return nil
		},
	}
}

func isAcademyURL(u *url.URL) bool {
	return u.Scheme == "https" && strings.EqualFold(u.Host, "academy.hackthebox.com") && u.User == nil
}

func academyLink(href string) (*url.URL, bool) {
	link, err := url.Parse(href)
	if err != nil {
		return nil, false
	}
	base, _ := url.Parse(academyBase)
	link = base.ResolveReference(link)
	return link, isAcademyURL(link)
}

func fetchAcademyHTML(client *http.Client, pageURL string) (*html.Node, error) {
	resp, err := client.Get(pageURL)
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

func parseCatalogue(doc *html.Node) []catalogueModule {
	var modules []catalogueModule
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
		var name, area string
		for child := range node.Descendants() {
			if child.Type != html.ElementNode {
				continue
			}
			classes := strings.Fields(elementAttr(child, "class"))
			switch {
			case name == "" && slices.Contains(classes, "module-name"):
				name = elementText(child)
			case area == "" && slices.Contains(classes, "badge"):
				switch text := elementText(child); text {
				case "General", "Offensive", "Defensive":
					area = text
				}
			}
		}
		if name != "" {
			modules = append(modules, catalogueModule{
				Name: name, Slug: slug, PreviewURL: academyBase + previewPrefix + slug, Area: area,
			})
			seen[slug] = true
		}
	}
	sort.Slice(modules, func(i, j int) bool {
		left, right := strings.ToLower(modules[i].Name), strings.ToLower(modules[j].Name)
		if left == right {
			return modules[i].Slug < modules[j].Slug
		}
		return left < right
	})
	return modules
}

func fetchCatalogue(client *http.Client) ([]catalogueModule, error) {
	doc, err := fetchAcademyHTML(client, catalogueURL)
	if err != nil {
		return nil, err
	}
	modules := parseCatalogue(doc)
	if len(modules) == 0 {
		return nil, fmt.Errorf("no module entries found in the public HTB Academy catalogue; its page layout may have changed")
	}
	return modules, nil
}

func addCatalogueCosts(client *http.Client, modules []catalogueModule) error {
	doc, err := fetchAcademyHTML(client, cataloguePathsURL)
	if err != nil {
		return err
	}
	costs := catalogueCosts(doc)
	for i := range modules {
		if cost, ok := costs[modules[i].Slug]; ok {
			modules[i].CostCubes = &cost
		}
	}
	return nil
}

func catalogueCosts(doc *html.Node) map[string]int {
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
		if previous, found := costs[slug]; found && previous != cost {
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
			var value int
			// Use only the module rewards in HTB's current pricing table:
			// https://academy.hackthebox.com/faq. Total path rewards are not module prices.
			switch raw {
			case "0":
				value = 0
			case "10":
				value = 50
			case "20":
				value = 100
			case "100":
				value = 500
			case "200":
				value = 1000
			default:
				return "", 0, false
			}
			if cost != -1 && cost != value {
				return "", 0, false
			}
			cost = value
		}
	}
	return slug, cost, slug != "" && cost >= 0
}

func findModules(modules []catalogueModule, query string) []catalogueModule {
	query = strings.ToLower(query)
	matches := make([]catalogueModule, 0)
	for _, module := range modules {
		if strings.Contains(strings.ToLower(module.Name), query) || strings.Contains(module.Slug, query) {
			matches = append(matches, module)
		}
	}
	return matches
}

func positiveID(id string) bool {
	n, err := strconv.ParseUint(id, 10, 64)
	return err == nil && n > 0
}

func moduleRefFromPath(path string) (moduleRef, bool) {
	path = strings.TrimSuffix(path, "/")
	if id, ok := strings.CutPrefix(path, "/module/details/"); ok && positiveID(id) {
		return moduleRef{id, academyBase + "/app/module/" + id}, true
	}
	path = strings.TrimPrefix(path, "/app")
	rest, ok := strings.CutPrefix(path, "/module/")
	if !ok {
		return moduleRef{}, false
	}
	parts := strings.Split(rest, "/")
	if (len(parts) != 1 && len(parts) != 3) || !positiveID(parts[0]) {
		return moduleRef{}, false
	}
	if len(parts) == 3 && (parts[1] != "section" || !positiveID(parts[2])) {
		return moduleRef{}, false
	}
	return moduleRef{parts[0], academyBase + "/app" + path}, true
}

func resolvePreview(client *http.Client, previewURL string) (moduleRef, error) {
	doc, err := fetchAcademyHTML(client, previewURL)
	if err != nil {
		return moduleRef{}, err
	}
	var found moduleRef
	for node := range doc.Descendants() {
		if node.Type != html.ElementNode || node.Data != "a" || !strings.EqualFold(elementText(node), "Start Module") {
			continue
		}
		link, ok := academyLink(elementAttr(node, "href"))
		if !ok {
			continue
		}
		if module, ok := moduleRefFromPath(link.Path); ok {
			if found.id != "" && found.id != module.id {
				return moduleRef{}, fmt.Errorf("conflicting module links on %s", previewURL)
			}
			found = module
		}
	}
	if found.id == "" {
		return moduleRef{}, fmt.Errorf("could not find a Start Module link on %s", previewURL)
	}
	return found, nil
}

func resolveModule(client *http.Client, input string) (moduleRef, error) {
	if input == "" {
		return moduleRef{}, fmt.Errorf("-m requires a module name or URL")
	}
	if strings.Contains(input, "://") || strings.HasPrefix(input, "/") {
		link, err := url.Parse(input)
		if err != nil || !isAcademyURL(link) {
			return moduleRef{}, fmt.Errorf("-m requires an HTTPS URL on academy.hackthebox.com")
		}
		if module, ok := moduleRefFromPath(link.Path); ok {
			return module, nil
		}
		if slug := previewSlug(link.Path); slug != "" {
			return resolvePreview(client, academyBase+previewPrefix+slug)
		}
		return moduleRef{}, fmt.Errorf("unrecognized HTB Academy module URL; use -find to list public preview URLs")
	}

	modules, err := fetchCatalogue(client)
	if err != nil {
		return moduleRef{}, err
	}
	var match *catalogueModule
	for i := range modules {
		module := &modules[i]
		if strings.EqualFold(module.Name, input) || strings.EqualFold(module.Slug, input) {
			if match != nil {
				return moduleRef{}, fmt.Errorf("multiple modules match %q; use -find and choose a preview URL", input)
			}
			match = module
		}
	}
	if match == nil {
		return moduleRef{}, fmt.Errorf("no exact match for %q; use -find to search the catalogue", input)
	}
	return resolvePreview(client, match.PreviewURL)
}
