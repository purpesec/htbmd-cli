package academy

import (
	"sort"
	"strconv"
	"strings"
)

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
