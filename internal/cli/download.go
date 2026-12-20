package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"

	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/export"
	"github.com/purpesec/htbmd-cli/internal/tui"
)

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

	plan := export.PlanModules(context.Background(), pubClient, mods)
	for _, err := range plan.Errors {
		fmt.Fprintln(os.Stderr, "Error:", err)
	}
	if len(plan.Refs) == 0 {
		if len(plan.Errors) > 0 {
			return 1
		}
		fmt.Printf("No unlocked or free modules to download in %q (%d paid skipped).\n", area, plan.Skipped)
		return 0
	}
	return runResolvedTargets(authClient, plan.Refs, plan.Skipped, len(plan.Errors), opts, workers)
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
	plan := export.PlanPath(p, mods)
	fmt.Printf("[*] PATH: #%d %s (%d modules, %d paid skipped)\n", p.ID, p.Title, len(plan.Refs), plan.Skipped)
	if len(plan.Refs) == 0 {
		return 0
	}
	return runExportTargets(authClient, plan.Refs, plan.Skipped, opts, workers)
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
	if unresolved > 0 && code == 0 {
		fmt.Fprintf(os.Stderr, "Incomplete batch: %d unresolved modules.\n", unresolved)
		return 1
	}
	return code
}

func runExportTargets(authClient *http.Client, targets []academy.ModuleRef, preSkippedPaid int, opts academy.ExportOptions, workers int) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	batch := export.NewBatch(targets, workers)
	ui := tui.NewCLIDownloadUI(os.Stdout, batch.Total(), batch.Workers(), opts.OutputRoot)
	ui.Start()
	summary, err := batch.Run(ctx, authClient, opts, ui.Handle)
	ui.Finish(summary.Progress, preSkippedPaid, err)
	if summary.IndexErr != nil {
		fmt.Fprintf(os.Stderr, "Warning: could not rebuild vault index: %v\n", summary.IndexErr)
	}
	if errors.Is(err, academy.ErrUnauthorized) {
		fmt.Fprintln(os.Stderr, "[!] Session expired (HTTP 401). Run `htb2md -login` or `htb2md -config` to sign in again.")
		return 1
	}
	if errors.Is(err, context.Canceled) {
		return 130
	}
	if err != nil || summary.Failed > 0 {
		return 1
	}
	return 0
}
