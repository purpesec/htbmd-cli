package academy

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
)

type ProgressReport struct {
	User              UserProfile    `json:"user"`
	Categories        []CategoryStat `json:"categories"`
	Paths             []PathSummary  `json:"paths"`
	ModulesInProgress []Module       `json:"modulesInProgress"`
	CompletedModules  []Module       `json:"completedModules"`
	TotalModules      int            `json:"totalModules"`
	UnlockedModules   int            `json:"unlockedModules"`
	CompletedCount    int            `json:"completedCount"`
	InProgressCount   int            `json:"inProgressCount"`
	Warnings          []string       `json:"warnings,omitempty"`
}

type UserProfile struct {
	ID               int    `json:"id"`
	Name             string `json:"name"`
	FullName         string `json:"fullName,omitempty"`
	Plan             string `json:"plan"`
	Cubes            int    `json:"cubes"`
	ExamVouchers     int    `json:"examVouchers"`
	Level            int    `json:"level"`
	LevelTitle       string `json:"levelTitle"`
	TotalXP          int    `json:"totalXP"`
	LevelXP          int    `json:"levelXP"`
	XPUntilNextLevel int    `json:"xpUntilNextLevel"`
}

type CategoryStat struct {
	Name                 string  `json:"name"`
	CompletionPercentage float64 `json:"completionPercentage"`
	Completed            int     `json:"completed"`
	Remaining            int     `json:"remaining"`
	Total                int     `json:"total"`
}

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

// FetchProgress gathers live HTB Academy telemetry in parallel.
func FetchProgress(client *http.Client) (ProgressReport, error) {
	return FetchProgressWithBase(client, BaseURL)
}

func FetchProgressWithBase(client *http.Client, baseURL string) (ProgressReport, error) {
	base := strings.TrimRight(baseURL, "/")
	var report ProgressReport
	var wg sync.WaitGroup
	var mu sync.Mutex
	var userErr error
	addWarn := func(msg string) {
		mu.Lock()
		report.Warnings = append(report.Warnings, msg)
		mu.Unlock()
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		var resp struct {
			Data struct {
				ID       int    `json:"id"`
				Name     string `json:"name"`
				FullName string `json:"full_name"`
				Cubes    int    `json:"cubes"`
				Plan     *struct {
					Name string `json:"name"`
				} `json:"plan"`
				Experience *struct {
					Level                    int    `json:"level"`
					LevelTitle               string `json:"level_title"`
					TotalExperiencePoints    int    `json:"total_experience_points"`
					LevelExperiencePoints    int    `json:"level_experience_points"`
					ExperienceUntilNextLevel int    `json:"experience_until_next_level"`
				} `json:"experience"`
			} `json:"data"`
			Meta struct {
				TotalExamVouchers int `json:"total_exam_vouchers"`
			} `json:"meta"`
		}
		if err := getJSON(client, base+"/api/v2/user", base+"/app/dashboard", "academy user profile", &resp); err != nil {
			mu.Lock()
			userErr = err
			mu.Unlock()
			return
		}
		prof := UserProfile{
			ID:           resp.Data.ID,
			Name:         resp.Data.Name,
			FullName:     resp.Data.FullName,
			Cubes:        resp.Data.Cubes,
			ExamVouchers: resp.Meta.TotalExamVouchers,
		}
		if resp.Data.Plan != nil {
			prof.Plan = resp.Data.Plan.Name
		}
		if resp.Data.Experience != nil {
			prof.Level = resp.Data.Experience.Level
			prof.LevelTitle = resp.Data.Experience.LevelTitle
			prof.TotalXP = resp.Data.Experience.TotalExperiencePoints
			prof.LevelXP = resp.Data.Experience.LevelExperiencePoints
			prof.XPUntilNextLevel = resp.Data.Experience.ExperienceUntilNextLevel
		}
		mu.Lock()
		report.User = prof
		mu.Unlock()
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		var resp struct {
			Data struct {
				CompletionStatistics struct {
					ByCategory []struct {
						Category struct {
							Title string `json:"title"`
						} `json:"category"`
						Statistics struct {
							CompletionPercentage FlexFloat `json:"completion_percentage"`
							TotalCompleted       FlexInt   `json:"total_completed"`
							TotalRemaining       FlexInt   `json:"total_remaining"`
						} `json:"statistics"`
					} `json:"by_category"`
				} `json:"completion_statistics"`
			} `json:"data"`
		}
		if err := getJSON(client, base+"/api/v2/modules/statistics", base+"/app/dashboard", "academy statistics", &resp); err != nil {
			addWarn(err.Error())
			return
		}
		var cats []CategoryStat
		for _, item := range resp.Data.CompletionStatistics.ByCategory {
			comp := int(item.Statistics.TotalCompleted)
			rem := int(item.Statistics.TotalRemaining)
			cats = append(cats, CategoryStat{
				Name:                 NormalizeArea(item.Category.Title),
				CompletionPercentage: float64(item.Statistics.CompletionPercentage),
				Completed:            comp,
				Remaining:            rem,
				Total:                comp + rem,
			})
		}
		mu.Lock()
		report.Categories = cats
		mu.Unlock()
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		paths, err := FetchPathsWithBase(client, base)
		if err != nil {
			addWarn(err.Error())
			return
		}
		mu.Lock()
		report.Paths = paths
		mu.Unlock()
	}()

	var allModules []Module
	wg.Add(1)
	go func() {
		defer wg.Done()
		mods, err := FetchAuthenticatedCatalogueWithBase(client, base)
		if err != nil {
			addWarn(err.Error())
			return
		}
		mu.Lock()
		allModules = mods
		mu.Unlock()
	}()

	wg.Wait()
	if userErr != nil {
		return report, userErr
	}

	ldTotal, ldCompleted := 0, 0
	var ldProgressSum float64
	for _, m := range allModules {
		report.TotalModules++
		if m.Unlocked {
			report.UnlockedModules++
		}
		if m.Area == "LetsDefend" {
			ldTotal++
			ldProgressSum += float64(m.Progress)
			if m.Progress >= 100 {
				ldCompleted++
			}
		}
		if m.Progress >= 100 {
			report.CompletedCount++
			report.CompletedModules = append(report.CompletedModules, m)
		} else if m.Progress > 0 {
			report.InProgressCount++
			report.ModulesInProgress = append(report.ModulesInProgress, m)
		}
	}

	if ldTotal > 0 {
		report.Categories = append(report.Categories, CategoryStat{
			Name:                 "LetsDefend",
			CompletionPercentage: ldProgressSum / float64(ldTotal),
			Completed:            ldCompleted,
			Remaining:            ldTotal - ldCompleted,
			Total:                ldTotal,
		})
	}

	sort.Slice(report.ModulesInProgress, func(i, j int) bool {
		if report.ModulesInProgress[i].Progress != report.ModulesInProgress[j].Progress {
			return report.ModulesInProgress[i].Progress > report.ModulesInProgress[j].Progress
		}
		return strings.ToLower(report.ModulesInProgress[i].Name) < strings.ToLower(report.ModulesInProgress[j].Name)
	})
	return report, nil
}

// VerifySession checks whether cookies authenticate against /api/v2/user and returns the username.
func VerifySession(cookies string) (string, error) {
	return VerifySessionWithBase(cookies, BaseURL)
}

// VerifySessionWithBase is the base-URL-injectable variant of VerifySession for tests.
func VerifySessionWithBase(cookies, baseURL string) (string, error) {
	client, err := NewClient(cookies)
	if err != nil {
		return "", err
	}
	base := strings.TrimRight(baseURL, "/")
	var resp struct {
		Data struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := getJSON(client, base+"/api/v2/user", base+"/app/dashboard", "academy user profile", &resp); err != nil {
		return "", err
	}
	if strings.TrimSpace(resp.Data.Name) == "" {
		return "", fmt.Errorf("session did not return an authenticated user")
	}
	return strings.TrimSpace(resp.Data.Name), nil
}
