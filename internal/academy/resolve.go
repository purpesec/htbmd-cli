package academy

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

func PositiveID(id string) bool {
	n, err := strconv.ParseUint(id, 10, 64)
	return err == nil && n > 0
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
