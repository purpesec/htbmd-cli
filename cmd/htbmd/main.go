package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/auth"
	"github.com/purpesec/htbmd-cli/internal/config"
	"github.com/purpesec/htbmd-cli/internal/labs"
	"github.com/purpesec/htbmd-cli/internal/markdown"
	"github.com/purpesec/htbmd-cli/internal/tui"
)

// version is injected at build time via -ldflags "-X main.version=v1.0.0".
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	fs := flag.NewFlagSet("htbmd", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)

	// Modes / actions
	moduleFlag := fs.String("m", "", "Module ID, name, slug, or Academy URL to export")
	listFlag := fs.Bool("list", false, "List HTB Academy modules")
	findFlag := fs.String("find", "", "Search HTB Academy modules by name, slug, or ID")
	listPathsFlag := fs.Bool("list_paths", false, "List HTB Academy Job Role & Skill paths")
	progressFlag := fs.String("progress", "", "Show terminal progress telemetry: academy, labs, or all")
	downloadAreaFlag := fs.String("download_area", "", "Bulk download all available modules in area (Offensive, Defensive, General, Purple, LetsDefend, all)")
	downloadPathFlag := fs.String("download_path", "", "Bulk download all available modules in a Path (ID, slug, cert e.g. CJCA, or title)")
	batchFlag := fs.String("batch", "", "Comma-separated list of module IDs, names, or URLs to export")
	batchFileFlag := fs.String("batch_file", "", "File with one module ID, name, or URL per line")
	configFlag := fs.Bool("config", false, "Open interactive configuration editor in TUI")
	loginFlag := fs.Bool("login", false, "Sign in via browser (HTB unified SSO) to capture Academy + Labs credentials")
	versionFlag := fs.Bool("version", false, "Print htbmd version and exit")
	versionShort := fs.Bool("v", false, "Print htbmd version and exit")

	// Filtering / output formatting
	areaFlag := fs.String("area", "", "Filter list/find by area (Offensive, Defensive, General, Purple, LetsDefend)")
	groupFlag := fs.Bool("group", false, "Group -list/-find output by area")
	onlyAvailFlag := fs.Bool("only_available", false, "Show only unlocked or free (0-Cube) modules")
	publicFlag := fs.Bool("public", false, "Use public HTB Academy catalogue without session cookie")
	jsonFlag := fs.Bool("json", false, "Output JSON for -list, -find, -list_paths, or -progress")
	tsvFlag := fs.Bool("tsv", false, "Output TSV for -list, -find, or -list_paths")
	costsFlag := fs.Bool("costs", false, "Fetch Cube costs when using public catalogue")

	// Export & auth overrides
	cookieFlag := fs.String("c", "", "HTB Academy session cookie (overrides .env)")
	labsTokenFlag := fs.String("labs_token", "", "HTB Labs API v4 App Token (overrides .env)")
	langFlag := fs.String("lang", "", "Content language code: es, en, fr, ja, hi, ar, zh, el (overrides .env)")
	localImagesFlag := fs.Bool("local_images", true, "Download local images alongside Markdown")
	embedImagesFlag := fs.Bool("embed_images", true, "Generate standalone -embedded.md with Base64 images")
	pdfFlag := fs.Bool("pdf", true, "Generate PDF alongside Markdown")
	autoUnlockFlag := fs.Bool("auto_unlock", false, "Allow automatic unlock only for modules reported as exactly 0 Cubes")
	skipExistingFlag := fs.Bool("skip_existing", true, "Skip modules that are already exported locally")
	organizeFlag := fs.Bool("organize_by_area", true, "Save modules under <output>/<Area>/<slug>/")
	workersFlag := fs.Int("workers", 3, "Parallel module download workers (1-8)")
	envFlag := fs.String("env", "", "Path to .env config file")
	outputFlag := fs.String("output", "", "Output directory for exported modules (overrides .env)")

	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "htbmd %s — Hack The Box Academy & Labs CLI / TUI\n\n", version)
		fmt.Fprintf(os.Stderr, "Usage:\n")
		fmt.Fprintf(os.Stderr, "  htb2md                       Launch fullscreen interactive TUI\n")
		fmt.Fprintf(os.Stderr, "  htb2md -login                Browser SSO login (auto Academy + HTB Labs)\n")
		fmt.Fprintf(os.Stderr, "  htb2md -config               Open interactive config & cookie editor\n")
		fmt.Fprintf(os.Stderr, "  htbmd -m <id|name|url>       Export a single module (.md + -embedded.md + .pdf)\n")
		fmt.Fprintf(os.Stderr, "  htbmd -download_area <area>  Bulk export area (Offensive, Defensive, General, Purple, LetsDefend, all)\n")
		fmt.Fprintf(os.Stderr, "  htbmd -download_path <path>  Bulk export an Academy Path (ID, slug, CJCA, CDSA, CPTS...)\n")
		fmt.Fprintf(os.Stderr, "  htbmd -progress <scope>      Show progress telemetry (academy, labs, all)\n")
		fmt.Fprintf(os.Stderr, "  htbmd -list | -find <q>      List or search Academy modules\n")
		fmt.Fprintf(os.Stderr, "  htbmd -list_paths            List Academy Job Role & Skill paths\n\n")
		fmt.Fprintf(os.Stderr, "Flags:\n")
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	if *versionFlag || *versionShort {
		fmt.Printf("htbmd %s\n", version)
		return 0
	}

	// Track which flags were explicitly set on the CLI.
	setFlags := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) {
		setFlags[f.Name] = true
	})

	settings, err := config.Load(*envFlag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading config: %v\n", err)
		return 1
	}

	// Apply explicit CLI overrides over .env settings.
	settings.AutoUnlock = *autoUnlockFlag
	if setFlags["c"] {
		if norm, _, err := config.NormalizeCookieInput(*cookieFlag); err == nil {
			settings.Cookies = norm
		} else {
			settings.Cookies = strings.TrimSpace(*cookieFlag)
		}
	}
	if setFlags["labs_token"] {
		settings.LabsToken = config.NormalizeLabsToken(*labsTokenFlag)
	}
	if setFlags["lang"] {
		l := strings.ToLower(strings.TrimSpace(*langFlag))
		if l == "en" {
			l = ""
		}
		settings.Lang = l
	}
	if setFlags["local_images"] {
		settings.LocalImages = *localImagesFlag
	}
	if setFlags["embed_images"] {
		settings.EmbedImages = *embedImagesFlag
	}
	if setFlags["pdf"] {
		settings.GeneratePDF = *pdfFlag
	}
	if setFlags["output"] {
		settings.OutputDir = config.ExpandHome(*outputFlag)
	}
	if setFlags["workers"] {
		w := *workersFlag
		if w < 1 {
			w = 1
		}
		if w > 8 {
			w = 8
		}
		settings.Workers = w
	}

	// Decide whether to launch interactive TUI or direct CLI mode.
	hasCLIAction := *loginFlag ||
		*moduleFlag != "" ||
		*listFlag ||
		*findFlag != "" ||
		*listPathsFlag ||
		*progressFlag != "" ||
		*downloadAreaFlag != "" ||
		*downloadPathFlag != "" ||
		*batchFlag != "" ||
		*batchFileFlag != ""

	if *configFlag || !hasCLIAction {
		tui.SetAppVersion(version)
		if err := tui.Run(settings, *configFlag, *publicFlag); err != nil {
			fmt.Fprintf(os.Stderr, "TUI error: %v\n", err)
			return 1
		}
		return 0
	}

	// --- Direct CLI modes ---
	if *loginFlag {
		return runBrowserLoginCLI(settings)
	}
	if *progressFlag != "" {
		return runProgressCLI(settings, *progressFlag, *jsonFlag)
	}
	if *listPathsFlag {
		return runListPathsCLI(settings, *jsonFlag, *tsvFlag)
	}
	if *listFlag || *findFlag != "" {
		return runListOrFindCLI(settings, *findFlag, *areaFlag, *groupFlag, *onlyAvailFlag, *publicFlag, *costsFlag, *jsonFlag, *tsvFlag)
	}

	// Export modes require an authenticated Academy session cookie.
	if strings.TrimSpace(settings.Cookies) == "" {
		fmt.Fprintln(os.Stderr, "Error: HTB_COOKIES not configured. Run `htbmd -config` or pass `-c <cookie>`.")
		return 1
	}
	authClient, err := academy.NewClient(settings.Cookies)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error parsing HTB session cookie: %v\n", err)
		return 1
	}
	pubClient := academy.NewPublicClient()

	opts := academy.ExportOptions{
		Lang:           settings.Lang,
		LocalImages:    settings.LocalImages,
		EmbedImages:    settings.EmbedImages,
		GeneratePDF:    settings.GeneratePDF,
		RequirePDF:     setFlags["pdf"] && settings.GeneratePDF,
		AutoUnlock:     *autoUnlockFlag,
		SkipExisting:   *skipExistingFlag,
		OutputRoot:     settings.OutputDir,
		OrganizeByArea: *organizeFlag,
	}

	if *downloadAreaFlag != "" {
		return runDownloadAreaCLI(pubClient, authClient, *downloadAreaFlag, *publicFlag, opts, settings.Workers)
	}
	if *downloadPathFlag != "" {
		return runDownloadPathCLI(pubClient, authClient, *downloadPathFlag, opts, settings.Workers)
	}
	if *batchFlag != "" || *batchFileFlag != "" {
		return runBatchCLI(pubClient, authClient, *batchFlag, *batchFileFlag, opts, settings.Workers)
	}
	return runSingleModuleCLI(pubClient, authClient, *moduleFlag, opts)
}

func runProgressCLI(settings config.Settings, scope string, asJSON bool) int {
	mode := strings.ToLower(strings.TrimSpace(scope))
	if mode != "academy" && mode != "labs" && mode != "all" {
		fmt.Fprintf(os.Stderr, "Error: -progress must be 'academy', 'labs', or 'all' (got %q)\n", scope)
		return 2
	}

	type combinedReport struct {
		Academy *academy.ProgressReport `json:"academy,omitempty"`
		Labs    *labs.ProgressReport    `json:"labs,omitempty"`
	}
	var out combinedReport
	exitCode := 0

	if mode == "academy" || mode == "all" {
		if strings.TrimSpace(settings.Cookies) == "" {
			fmt.Fprintln(os.Stderr, "Error: HTB_COOKIES required for Academy progress. Run `htbmd -config`.")
			exitCode = 1
		} else {
			client, err := academy.NewClient(settings.Cookies)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error initializing Academy client: %v\n", err)
				exitCode = 1
			} else {
				rep, err := academy.FetchProgress(client)
				if err != nil {
					fmt.Fprintf(os.Stderr, "Error fetching Academy progress: %v\n", err)
					exitCode = 1
				} else {
					out.Academy = &rep
					if !asJSON {
						tui.RenderAcademyDashboard(os.Stdout, rep, settings.OutputDir)
					}
				}
			}
		}
	}

	if mode == "labs" || mode == "all" {
		if strings.TrimSpace(settings.LabsToken) == "" {
			if mode == "labs" {
				fmt.Fprintln(os.Stderr, "Error: HTB_LABS_TOKEN not configured. Generate an App Token at https://app.hackthebox.com/profile/settings and run `htbmd -config`.")
				exitCode = 1
			} else if !asJSON {
				fmt.Fprintln(os.Stdout, "\n[i] HTB Labs token not configured (run `htbmd -config` option [9] to enable Labs telemetry).")
			}
		} else {
			lClient, err := labs.NewClient(settings.LabsToken)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error initializing HTB Labs client: %v\n", err)
				exitCode = 1
			} else {
				rep, err := labs.FetchProgress(lClient)
				if err != nil {
					fmt.Fprintf(os.Stderr, "Error fetching HTB Labs progress: %v\n", err)
					exitCode = 1
				} else {
					out.Labs = &rep
					if !asJSON {
						tui.RenderLabsDashboard(os.Stdout, rep)
					}
				}
			}
		}
	}

	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(out)
	}
	return exitCode
}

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

func runSingleModuleCLI(pubClient, authClient *http.Client, target string, opts academy.ExportOptions) int {
	var preloaded []academy.Module
	if !academy.PositiveID(strings.TrimSpace(target)) && !strings.Contains(target, "://") {
		if mods, _, err := loadCatalogueCLI(pubClient, authClient, false, false); err == nil {
			preloaded = mods
		} else {
			fmt.Fprintln(os.Stderr, "Error loading catalogue:", err)
			return 1
		}
	}
	ref, err := academy.ResolveModule(pubClient, target, preloaded)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error resolving module %q: %v\n", target, err)
		return 1
	}
	return runExportTargets(authClient, []academy.ModuleRef{ref}, 0, opts, 1)
}

func runDownloadAreaCLI(pubClient, authClient *http.Client, area string, forcePublic bool, opts academy.ExportOptions, workers int) int {
	mods, _, err := loadCatalogueCLI(pubClient, authClient, forcePublic, false)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading catalogue: %v\n", err)
		return 1
	}
	mods = academy.FilterByArea(mods, area)
	if len(mods) == 0 {
		fmt.Fprintf(os.Stderr, "No modules found for area %q.\n", area)
		return 1
	}
	academy.SortGroupedByArea(mods)

	var targets []academy.ModuleRef
	preSkippedPaid := 0
	unresolved := 0
	for _, m := range mods {
		if academy.HasKnownAccess(m) && !academy.IsAvailable(m) {
			preSkippedPaid++
			continue
		}
		ref, err := academy.RefFromModule(pubClient, m)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error resolving %q: %v\n", m.Name, err)
			unresolved++
			continue
		}
		targets = append(targets, ref)
	}
	if len(targets) == 0 {
		if unresolved > 0 {
			return 1
		}
		fmt.Printf("No unlocked or free modules to download in %q (%d paid skipped).\n", area, preSkippedPaid)
		return 0
	}
	return runResolvedTargets(authClient, targets, preSkippedPaid, unresolved, opts, workers)
}

func runDownloadPathCLI(pubClient, authClient *http.Client, query string, opts academy.ExportOptions, workers int) int {
	paths, err := academy.FetchPaths(authClient)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading Academy paths: %v\n", err)
		return 1
	}
	p, err := academy.ResolvePath(paths, query)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	mods, _, err := loadCatalogueCLI(pubClient, authClient, false, false)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading catalogue: %v\n", err)
		return 1
	}
	byID := make(map[int]academy.Module, len(mods))
	for _, m := range mods {
		if m.ID > 0 {
			byID[m.ID] = m
		}
	}

	var targets []academy.ModuleRef
	preSkippedPaid := 0
	for _, id := range p.ModuleIDs {
		if m, ok := byID[id]; ok {
			if academy.HasKnownAccess(m) && !academy.IsAvailable(m) {
				preSkippedPaid++
				continue
			}
			targets = append(targets, academy.ModuleRef{
				ID:         strconv.Itoa(m.ID),
				RefererURL: fmt.Sprintf("%s/app/module/%d", academy.BaseURL, m.ID),
				Area:       m.Area,
				Slug:       m.Slug,
			})
		} else {
			targets = append(targets, academy.ModuleRef{
				ID:         strconv.Itoa(id),
				RefererURL: fmt.Sprintf("%s/app/module/%d", academy.BaseURL, id),
			})
		}
	}
	fmt.Printf("[*] PATH: #%d %s (%d modules, %d paid skipped)\n", p.ID, p.Title, len(targets), preSkippedPaid)
	if len(targets) == 0 {
		return 0
	}
	return runExportTargets(authClient, targets, preSkippedPaid, opts, workers)
}

func runBatchCLI(pubClient, authClient *http.Client, batchCSV, batchFile string, opts academy.ExportOptions, workers int) int {
	var rawTargets []string
	if batchCSV != "" {
		for _, part := range strings.Split(batchCSV, ",") {
			if s := strings.TrimSpace(part); s != "" {
				rawTargets = append(rawTargets, s)
			}
		}
	}
	if batchFile != "" {
		f, err := os.Open(batchFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error opening batch file: %v\n", err)
			return 1
		}
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			rawTargets = append(rawTargets, line)
		}
		f.Close()
		if err := scanner.Err(); err != nil {
			fmt.Fprintf(os.Stderr, "Error reading batch file: %v\n", err)
			return 1
		}
	}
	if len(rawTargets) == 0 {
		fmt.Fprintln(os.Stderr, "Error: no modules specified in -batch / -batch_file.")
		return 1
	}

	var preloaded []academy.Module
	needCat := false
	for _, t := range rawTargets {
		if !academy.PositiveID(t) && !strings.Contains(t, "://") {
			needCat = true
			break
		}
	}
	if needCat {
		if mods, _, err := loadCatalogueCLI(pubClient, authClient, false, false); err == nil {
			preloaded = mods
		} else {
			fmt.Fprintln(os.Stderr, "Error loading catalogue:", err)
			return 1
		}
	}

	var targets []academy.ModuleRef
	unresolved := 0
	for _, raw := range rawTargets {
		ref, err := academy.ResolveModule(pubClient, raw, preloaded)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Warning: skipping %q (%v)\n", raw, err)
			unresolved++
			continue
		}
		targets = append(targets, ref)
	}
	if len(targets) == 0 {
		return 1
	}
	return runResolvedTargets(authClient, targets, 0, unresolved, opts, workers)
}

func runResolvedTargets(client *http.Client, targets []academy.ModuleRef, skipped, unresolved int, opts academy.ExportOptions, workers int) int {
	code := runExportTargets(client, targets, skipped, opts, workers)
	if unresolved > 0 {
		fmt.Fprintf(os.Stderr, "Incomplete batch: %d unresolved modules.\n", unresolved)
		return 1
	}
	return code
}

func runExportTargets(authClient *http.Client, targets []academy.ModuleRef, preSkippedPaid int, opts academy.ExportOptions, workers int) int {
	targets = academy.UniqueRefs(targets)
	if workers < 1 {
		workers = 1
	}
	if workers > len(targets) {
		workers = len(targets)
	}

	ui := tui.NewCLIDownloadUI(os.Stdout, len(targets), workers, opts.OutputRoot)
	ui.Start()

	opts.OnStage = func(moduleID, stage string) {
		ui.SetStage(moduleID, stage)
	}

	jobs := make(chan academy.ModuleRef, len(targets))
	for _, t := range targets {
		jobs <- t
	}
	close(jobs)

	var authFailed atomic.Bool
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for target := range jobs {
				if authFailed.Load() {
					return
				}
				start := time.Now()
				res, err := academy.ExportModule(authClient, target, opts)
				dur := time.Since(start)
				if err != nil {
					var paidErr *academy.ErrModuleLockedPaid
					if errors.As(err, &paidErr) {
						ui.LogPaid(paidErr.ModuleID, target.Area, paidErr.ModuleName, paidErr.Cubes)
						continue
					}
					ui.LogError(target.ID, err)
					if errors.Is(err, academy.ErrUnauthorized) {
						authFailed.Store(true)
						return
					}
					continue
				}
				if res.SkippedExists {
					ui.LogExists(res)
				} else {
					ui.LogSuccess(res, dur)
				}
			}
		}()
	}
	wg.Wait()
	if ui.Exported > 0 {
		if _, err := markdown.RebuildVaultIndex(opts.OutputRoot); err != nil {
			fmt.Fprintf(os.Stderr, "Warning: could not rebuild vault index: %v\n", err)
		}
	}
	ui.Finish(preSkippedPaid)

	if authFailed.Load() {
		fmt.Fprintln(os.Stderr, "[!] Session expired (HTTP 401). Run `htb2md -login` or `htb2md -config` to sign in again.")
		return 1
	}
	if ui.Failed > 0 {
		return 1
	}
	return 0
}

func runBrowserLoginCLI(settings config.Settings) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	res, err := auth.BrowserLogin(ctx, auth.Options{
		OnStatus: func(s string) {
			fmt.Printf("[*] %s\n", s)
		},
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "[!] Login failed: %v\n", err)
		return 1
	}

	settings.Cookies = res.AcademyCookies
	settings.LabsToken = res.LabsToken
	savedPath, err := config.Save(settings)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[!] Could not save config: %v\n", err)
		return 1
	}

	fmt.Printf("[+] Academy session saved for @%s\n", res.AcademyUser)
	if res.LabsToken != "" {
		fmt.Printf("[+] HTB Labs SSO token saved for @%s\n", res.LabsUser)
	} else if res.LabsNote != "" {
		fmt.Printf("[i] %s\n", res.LabsNote)
	}
	fmt.Printf("[+] Config saved to: %s\n", savedPath)
	return 0
}
