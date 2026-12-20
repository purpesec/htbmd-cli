package academy

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
)

const (
	catalogueURL      = BaseURL + "/catalogue"
	cataloguePathsURL = catalogueURL + "/paths"
	previewPrefix     = "/course/preview/"
	maxCatalogueHTML  = 4 << 20
	maxCataloguePages = 50
)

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
