package cli

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/config"
	"github.com/purpesec/htbmd-cli/internal/tui"
)

// Run parses command-line arguments and returns the process exit code.
func Run(args []string, version string) int {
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
