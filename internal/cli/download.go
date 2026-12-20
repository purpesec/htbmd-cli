package cli

import (
	"bufio"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/markdown"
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
