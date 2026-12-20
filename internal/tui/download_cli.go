package tui

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/config"
	"github.com/purpesec/htbmd-cli/internal/export"
)

// CLIDownloadUI renders the live colorized export table + sticky progress bar for non-TUI CLI mode.
type CLIDownloadUI struct {
	w           io.Writer
	pal         ansiPalette
	total       int
	workers     int
	outputRoot  string
	startedAt   time.Time
	mu          sync.Mutex
	done        int
	active      map[string]string
	spinIdx     int
	stopped     bool
	stopCh      chan struct{}
	doneCh      chan struct{}
	interactive bool
}

var cliSpinnerFrames = []string{"|", "/", "-", "\\"}

func NewCLIDownloadUI(w io.Writer, total, workers int, outputRoot string) *CLIDownloadUI {
	return &CLIDownloadUI{
		w:           w,
		pal:         getPalette(),
		total:       total,
		workers:     workers,
		outputRoot:  config.ShortenHome(outputRoot),
		startedAt:   time.Now(),
		active:      make(map[string]string),
		stopCh:      make(chan struct{}),
		doneCh:      make(chan struct{}),
		interactive: os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb",
	}
}

func (u *CLIDownloadUI) Start() {
	p := u.pal
	sep := strings.Repeat("=", 76)
	fmt.Fprintf(u.w, "%s%s%s\n", p.dim, sep, p.rst)
	fmt.Fprintf(u.w, "  %s[+] HTB EXPORT ENGINE%s  %s|%s  TARGETS: %s%d%s  %s|%s  WORKERS: %s%d%s  %s|%s  OUT: %s%s%s\n",
		p.htb, p.rst, p.dim, p.rst, p.bld, u.total, p.rst,
		p.dim, p.rst, p.cyn, u.workers, p.rst,
		p.dim, p.rst, p.dim, u.outputRoot, p.rst)
	fmt.Fprintf(u.w, "%s%s%s\n", p.dim, sep, p.rst)

	if !u.interactive {
		close(u.doneCh)
		return
	}
	go func() {
		defer close(u.doneCh)
		ticker := time.NewTicker(180 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-u.stopCh:
				return
			case <-ticker.C:
				u.mu.Lock()
				if !u.stopped {
					u.spinIdx = (u.spinIdx + 1) % len(cliSpinnerFrames)
					u.drawStatusLineLocked()
				}
				u.mu.Unlock()
			}
		}
	}()
}

func (u *CLIDownloadUI) SetStage(moduleID, stage string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if stage == "" {
		delete(u.active, moduleID)
	} else {
		u.active[moduleID] = stage
	}
	if u.interactive && !u.stopped {
		u.drawStatusLineLocked()
	}
}

func (u *CLIDownloadUI) Handle(ev export.Event) {
	res := ev.Result
	switch ev.Kind {
	case export.Stage:
		u.SetStage(res.ModuleID, ev.Stage)
	case export.Exported:
		u.LogSuccess(res, ev.Duration)
	case export.Existing:
		u.LogExists(res)
	case export.Paid:
		u.LogPaid(res.ModuleID, res.Area, res.Title, ev.Cubes)
	case export.Failed:
		u.LogError(res.ModuleID, ev.Err)
	}
}

func (u *CLIDownloadUI) clearStatusLineLocked() {
	if u.interactive {
		fmt.Fprint(u.w, "\r\033[K")
	}
}

func (u *CLIDownloadUI) drawStatusLineLocked() {
	p := u.pal
	pct := 0.0
	if u.total > 0 {
		pct = float64(u.done) * 100.0 / float64(u.total)
	}
	ids := make([]string, 0, len(u.active))
	for id := range u.active {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, fmt.Sprintf("#%s:%s", id, u.active[id]))
	}
	activeTxt := Truncate(strings.Join(parts, " "), 28)
	fmt.Fprintf(u.w, "\r\033[K  %s[%s]%s %s%s%s %2d/%-2d (%3.0f%%) %s|%s %s %s|%s %s%s%s",
		p.htb, cliSpinnerFrames[u.spinIdx], p.rst,
		p.htb, ProgressBar(pct, 18), p.rst,
		u.done, u.total, pct,
		p.dim, p.rst, FormatDurationMMSS(time.Since(u.startedAt)),
		p.dim, p.rst, p.cyn, activeTxt, p.rst)
}

func (u *CLIDownloadUI) areaColoredTag(area string) string {
	p := u.pal
	tag := academy.AreaShortTag(area)
	switch academy.NormalizeArea(area) {
	case "Offensive":
		return p.red + tag + p.rst
	case "Defensive", "LetsDefend":
		return p.cyn + tag + p.rst
	case "General":
		return p.grn + tag + p.rst
	case "Purple":
		return p.pur + tag + p.rst
	default:
		return p.dim + tag + p.rst
	}
}

func (u *CLIDownloadUI) LogSuccess(res academy.ExportResult, dur time.Duration) {
	u.mu.Lock()
	defer u.mu.Unlock()
	delete(u.active, res.ModuleID)
	u.done++
	u.clearStatusLineLocked()

	p := u.pal
	var badges strings.Builder
	badges.WriteString(p.grn + "[MD]" + p.rst)
	if res.EmbeddedPath != "" {
		badges.WriteString(p.cyn + "[EMB]" + p.rst)
	}
	if res.PDFPath != "" {
		badges.WriteString(p.htb + "[PDF]" + p.rst)
	} else if res.PDFWarning != "" {
		badges.WriteString(p.yel + "[NO-PDF]" + p.rst)
	}
	unlockTag := ""
	if res.AutoUnlocked {
		unlockTag = " " + p.yel + "*unlock" + p.rst
	}
	fmt.Fprintf(u.w, "  %s[%2d/%-2d]%s %s[OK  ]%s %s#%3s%s %s %-34s %s%2ds%s %s %s%.1fs%s%s\n",
		p.dim, u.done, u.total, p.rst, p.htb, p.rst, p.dim, res.ModuleID, p.rst,
		u.areaColoredTag(res.Area), Truncate(res.Title, 34), p.dim, res.SectionCount, p.rst,
		badges.String(), p.dim, dur.Seconds(), p.rst, unlockTag)
	if res.PDFWarning != "" {
		fmt.Fprintf(u.w, "    PDF: %s\n", res.PDFWarning)
	}
	if u.interactive && !u.stopped && u.done < u.total {
		u.drawStatusLineLocked()
	}
}

func (u *CLIDownloadUI) LogExists(res academy.ExportResult) {
	u.mu.Lock()
	defer u.mu.Unlock()
	delete(u.active, res.ModuleID)
	u.done++
	u.clearStatusLineLocked()

	p := u.pal
	fmt.Fprintf(u.w, "  %s[%2d/%-2d]%s %s[SKIP]%s %s#%3s%s %s %-34s %salready local%s\n",
		p.dim, u.done, u.total, p.rst, p.cyn, p.rst, p.dim, res.ModuleID, p.rst,
		u.areaColoredTag(res.Area), Truncate(res.Title, 34), p.dim, p.rst)
	if u.interactive && !u.stopped && u.done < u.total {
		u.drawStatusLineLocked()
	}
}

func (u *CLIDownloadUI) LogPaid(moduleID, area, name string, cubes int) {
	u.mu.Lock()
	defer u.mu.Unlock()
	delete(u.active, moduleID)
	u.done++
	u.clearStatusLineLocked()

	p := u.pal
	fmt.Fprintf(u.w, "  %s[%2d/%-2d]%s %s[PAID]%s %s#%3s%s %s %-34s %s%d Cubes (skipped)%s\n",
		p.dim, u.done, u.total, p.rst, p.yel, p.rst, p.dim, moduleID, p.rst,
		u.areaColoredTag(area), Truncate(name, 34), p.dim, cubes, p.rst)
	if u.interactive && !u.stopped && u.done < u.total {
		u.drawStatusLineLocked()
	}
}

func (u *CLIDownloadUI) LogError(moduleID string, err error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	delete(u.active, moduleID)
	u.done++
	u.clearStatusLineLocked()

	p := u.pal
	fmt.Fprintf(u.w, "  %s[%2d/%-2d]%s %s[ERR ]%s %s#%3s%s %s%v%s\n",
		p.dim, u.done, u.total, p.rst, p.red, p.rst, p.dim, moduleID, p.rst, p.red, err, p.rst)
	if u.interactive && !u.stopped && u.done < u.total {
		u.drawStatusLineLocked()
	}
}

func (u *CLIDownloadUI) Finish(summary export.Progress, preSkippedPaid, unresolved int, runErr error) {
	u.mu.Lock()
	if !u.stopped {
		u.stopped = true
		close(u.stopCh)
	}
	u.mu.Unlock()
	<-u.doneCh

	u.mu.Lock()
	defer u.mu.Unlock()
	u.clearStatusLineLocked()

	p := u.pal
	sep := strings.Repeat("=", 76)
	dash := strings.Repeat("-", 72)
	errCol := p.grn
	summary.Failed += unresolved
	if summary.Failed > 0 {
		errCol = p.red
	}
	fmt.Fprintf(u.w, "\n%s%s%s\n", p.dim, sep, p.rst)
	title := p.htb + "[+] EXPORT COMPLETE"
	if runErr != nil || summary.Done < u.total {
		title = fmt.Sprintf("%s[!] EXPORT INTERRUPTED (%d/%d)", p.red, summary.Done, u.total)
	} else if summary.Failed > 0 {
		title = p.red + "[!] EXPORT WITH ERRORS"
	}
	fmt.Fprintf(u.w, "  %s%s  %s(elapsed: %s)%s\n", title, p.rst, p.dim, FormatDurationMMSS(time.Since(u.startedAt)), p.rst)
	fmt.Fprintf(u.w, "  %s%s%s\n", p.dim, dash, p.rst)
	fmt.Fprintf(u.w, "  Exported : %s%-3d%s (%d auto-unlocked)   %s|%s  Already local : %s%d%s\n",
		p.htb, summary.Exported, p.rst, summary.Unlocked, p.dim, p.rst, p.cyn, summary.Existing, p.rst)
	fmt.Fprintf(u.w, "  Paid/Skip: %s%-3d%s                      %s|%s  Errors        : %s%d%s\n",
		p.yel, summary.Paid+preSkippedPaid, p.rst, p.dim, p.rst, errCol, summary.Failed, p.rst)
	fmt.Fprintf(u.w, "  Saved in : %s%s%s\n", p.bld, u.outputRoot, p.rst)
	fmt.Fprintf(u.w, "%s%s%s\n", p.dim, sep, p.rst)
}
