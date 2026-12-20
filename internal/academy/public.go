package academy

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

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
