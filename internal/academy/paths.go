package academy

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

type PathSummary struct {
	ID           int     `json:"id"`
	Slug         string  `json:"slug"`
	Title        string  `json:"title"`
	Type         string  `json:"type"`
	CertAcronym  string  `json:"certificationAcronym,omitempty"`
	Enrolled     bool    `json:"enrolled"`
	Progress     float64 `json:"progress"`
	ModulesCount int     `json:"modulesCount"`
	ModuleIDs    []int   `json:"moduleIds"`
	Difficulty   string  `json:"difficulty,omitempty"`
}

// FetchPaths loads all HTB Academy paths (Job Role & Skill paths).
func FetchPaths(client *http.Client) ([]PathSummary, error) {
	return FetchPathsWithBase(client, BaseURL)
}

func FetchPathsWithBase(client *http.Client, baseURL string) ([]PathSummary, error) {
	base := strings.TrimRight(baseURL, "/")
	var paths []PathSummary
	seen := make(map[int]bool)

	for page := 1; page <= 10; page++ {
		var resp struct {
			Data []struct {
				ID                   int       `json:"id"`
				Slug                 string    `json:"slug"`
				Title                string    `json:"title"`
				Type                 string    `json:"type"`
				CertificationAcronym string    `json:"certification_acronym"`
				Enrolled             bool      `json:"enrolled"`
				Progress             FlexFloat `json:"progress"`
				ModulesCount         FlexInt   `json:"modules_count"`
				ModuleIDs            []int     `json:"module_ids"`
				Difficulty           FlexLabel `json:"difficulty"`
			} `json:"data"`
			Meta apiPaginationMeta `json:"meta"`
		}
		if err := getJSON(client, fmt.Sprintf("%s/api/v2/paths?per_page=100&page=%d", base, page), base+"/app/paths", fmt.Sprintf("academy paths (page %d)", page), &resp); err != nil {
			return nil, err
		}
		for _, item := range resp.Data {
			if item.ID <= 0 || seen[item.ID] {
				continue
			}
			seen[item.ID] = true
			count := int(item.ModulesCount)
			if count == 0 {
				count = len(item.ModuleIDs)
			}
			paths = append(paths, PathSummary{
				ID:           item.ID,
				Slug:         strings.TrimSpace(item.Slug),
				Title:        strings.TrimSpace(item.Title),
				Type:         strings.TrimSpace(item.Type),
				CertAcronym:  strings.TrimSpace(item.CertificationAcronym),
				Enrolled:     item.Enrolled,
				Progress:     float64(item.Progress),
				ModulesCount: count,
				ModuleIDs:    item.ModuleIDs,
				Difficulty:   string(item.Difficulty),
			})
		}
		if resp.Meta.LastPage == 0 || page >= resp.Meta.LastPage || len(resp.Data) == 0 {
			break
		}
	}

	sort.Slice(paths, func(i, j int) bool {
		if paths[i].Enrolled != paths[j].Enrolled {
			return paths[i].Enrolled
		}
		if paths[i].Progress != paths[j].Progress {
			return paths[i].Progress > paths[j].Progress
		}
		if (paths[i].Type == "job_role") != (paths[j].Type == "job_role") {
			return paths[i].Type == "job_role"
		}
		return strings.ToLower(paths[i].Title) < strings.ToLower(paths[j].Title)
	})
	return paths, nil
}

// ResolvePath finds a path by ID, slug, certification acronym (CJCA/CDSA/CPTS), or title.
func ResolvePath(paths []PathSummary, query string) (PathSummary, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return PathSummary{}, fmt.Errorf("-download_path requires a Path ID, slug, certification (e.g. CJCA), or title")
	}
	for _, p := range paths {
		if strconv.Itoa(p.ID) == q ||
			strings.EqualFold(p.Slug, q) ||
			(p.CertAcronym != "" && strings.EqualFold(p.CertAcronym, q)) ||
			strings.EqualFold(p.Title, q) {
			return p, nil
		}
	}
	qLow := strings.ToLower(q)
	var matches []PathSummary
	for _, p := range paths {
		if strings.Contains(strings.ToLower(p.Title), qLow) || strings.Contains(strings.ToLower(p.Slug), qLow) {
			matches = append(matches, p)
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) > 1 {
		names := make([]string, 0, len(matches))
		for _, m := range matches {
			names = append(names, fmt.Sprintf("#%d %s", m.ID, m.Title))
		}
		return PathSummary{}, fmt.Errorf("multiple paths match %q: %s", query, strings.Join(names, ", "))
	}
	return PathSummary{}, fmt.Errorf("no Academy path found matching %q", query)
}
