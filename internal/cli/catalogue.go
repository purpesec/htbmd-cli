package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/config"
	"github.com/purpesec/htbmd-cli/internal/markdown"
	"github.com/purpesec/htbmd-cli/internal/tui"
)

func runListPathsCLI(settings config.Settings, asJSON, asTSV bool) int {
	if strings.TrimSpace(settings.Cookies) == "" {
		fmt.Fprintln(os.Stderr, "Error: HTB_COOKIES required for -list_paths. Run `htbmd -config`.")
		return 1
	}
	client, err := academy.NewClient(settings.Cookies)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error initializing Academy client: %v\n", err)
		return 1
	}
	paths, err := academy.FetchPaths(client)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error fetching Academy paths: %v\n", err)
		return 1
	}

	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(paths)
		return 0
	}
	if asTSV {
		for _, p := range paths {
			status := "avail"
			if p.Enrolled {
				status = "enrolled"
			}
			fmt.Printf("%d\t%s\t%s\t%s\t%s\t%.0f%%\t%d\n", p.ID, p.Type, p.CertAcronym, p.Title, status, p.Progress, p.ModulesCount)
		}
		return 0
	}

	fmt.Printf("HTB Academy Paths (%d total)\n", len(paths))
	fmt.Println(strings.Repeat("-", 78))
	for _, p := range paths {
		cert := ""
		if p.CertAcronym != "" {
			cert = "[" + p.CertAcronym + "] "
		}
		enrolled := "    "
		if p.Enrolled {
			enrolled = "[*] "
		}
		fmt.Printf("%s#%-3d %-44s %3.0f%%  (%2d mods)  %s\n",
			enrolled, p.ID, tui.Truncate(cert+p.Title, 44), p.Progress, p.ModulesCount, p.Type)
	}
	return 0
}

func loadCatalogueCLI(pub, authClient *http.Client, forcePublic, costs bool) ([]academy.Module, bool, error) {
	mods, usedAuth, warning, err := academy.LoadCatalogue(pub, authClient, forcePublic, costs)
	if warning != "" {
		fmt.Fprintln(os.Stderr, "Warning:", warning)
	}
	return mods, usedAuth, err
}

func runListOrFindCLI(settings config.Settings, query, area string, grouped, onlyAvail, forcePublic, includeCosts, asJSON, asTSV bool) int {
	pubClient := academy.NewPublicClient()
	var authClient *http.Client
	if !forcePublic && strings.TrimSpace(settings.Cookies) != "" {
		if c, err := academy.NewClient(settings.Cookies); err == nil {
			authClient = c
		} else {
			fmt.Fprintln(os.Stderr, "Warning: using public catalogue:", err)
		}
	}
	mods, usedAuth, err := loadCatalogueCLI(pubClient, authClient, forcePublic, includeCosts)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading catalogue: %v\n", err)
		return 1
	}
	if query != "" {
		mods = academy.FindModules(mods, query)
	}
	if area != "" {
		mods = academy.FilterByArea(mods, area)
	}
	if onlyAvail {
		mods = academy.FilterAvailable(mods)
	}
	if grouped {
		academy.SortGroupedByArea(mods)
	} else {
		academy.SortByName(mods)
	}

	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(mods)
		return 0
	}

	localMap := markdown.ScanLocalDownloads(settings.OutputDir)
	if asTSV {
		for _, m := range mods {
			idStr := ""
			if m.ID > 0 {
				idStr = strconv.Itoa(m.ID)
			}
			localTag := ""
			if _, ok := localMap[strings.ToLower(m.Slug)]; ok {
				localTag = "LOCAL"
			}
			cubes := -1
			if m.CostCubes != nil {
				cubes = *m.CostCubes
			}
			fmt.Printf("%s\t%s\t%s\t%s\t%s\t%s\t%d\t%d%%\t%s\n",
				idStr, m.Area, m.Name, m.Slug, m.Difficulty, academy.AccessBadge(m), cubes, m.Progress, localTag)
		}
		return 0
	}

	mode := "public"
	if usedAuth {
		mode = "authenticated"
	}
	fmt.Printf("HTB Academy Modules (%d shown, %s catalogue)\n", len(mods), mode)
	fmt.Println(strings.Repeat("-", 78))
	lastArea := ""
	for _, m := range mods {
		if grouped && m.Area != lastArea {
			lastArea = m.Area
			fmt.Printf("\n=== %s ===\n", strings.ToUpper(lastArea))
		}
		idTxt := "  -"
		if m.ID > 0 {
			idTxt = fmt.Sprintf("#%3d", m.ID)
		}
		badge := academy.AccessBadge(m)
		if _, ok := localMap[strings.ToLower(m.Slug)]; ok {
			badge = "LOCAL"
		}
		fmt.Printf("  %-4s %-5s %-48s [%s]\n", idTxt, academy.AreaShortTag(m.Area), tui.Truncate(m.Name, 48), badge)
	}
	return 0
}
