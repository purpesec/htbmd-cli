package academy

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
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
		return "", fmt.Errorf("%w: section %d returned no content field", ErrIncomplete, sectionID)
	}
	return strings.ReplaceAll(*resp.Data.Content, "\r\n", "\n"), nil
}
