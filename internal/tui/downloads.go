package tui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/config"
	"github.com/purpesec/htbmd-cli/internal/export"
)

type downloadModel struct {
	cancelDownload    context.CancelFunc
	quitAfterDownload bool
	dlCancelled       bool
	dlOrigin          screenState
	dlCh              chan dlEventMsg
	dlTitle           string
	dlTotal           int
	dlWorkers         int
	dlPreSkipped      int
	dlStartedAt       time.Time
	dlFinishedAt      time.Time
	dlDone            int
	dlExported        int
	dlUnlocked        int
	dlExisted         int
	dlPaid            int
	dlFailed          int
	dlActiveStages    map[string]string
	dlRows            []dlLogRow
	dlRunning         bool
	dlAuthFailed      bool
	dlScroll          int
	dlOpenNotice      string
}

type dlEventMsg struct {
	event          export.Event
	plan           *export.Plan
	total, workers int
	summary        export.Summary
	finished       bool
	err            error
}

func (m Model) startAreaBulkExport(area string) (tea.Model, tea.Cmd) {
	title := "AREA: " + strings.ToUpper(area)
	if area == "ALL" {
		title = "ALL AREAS"
	}
	return m.downloadModules(title, academy.FilterByArea(m.allModules, area))
}

func (m Model) triggerBrowserEnter() (tea.Model, tea.Cmd) {
	if len(m.selectedIDs) > 0 {
		var modules []academy.Module
		for _, mod := range m.allModules {
			if m.selectedIDs[moduleKey(mod)] {
				modules = append(modules, mod)
			}
		}
		m.selectedIDs = make(map[string]bool)
		return m.downloadModules(fmt.Sprintf("SELECTED (%d modules)", len(modules)), modules)
	}
	if m.cursor < 0 || m.cursor >= len(m.rows) {
		return m, nil
	}
	row := m.rows[m.cursor]
	if row.isHeader {
		return m.downloadModules("AREA: "+strings.ToUpper(row.area), academy.FilterByArea(m.allModules, row.area))
	}
	return m.downloadModules(row.mod.Name, []academy.Module{row.mod})
}

func (m Model) triggerPathEnter() (tea.Model, tea.Cmd) {
	if m.pathCursor < 0 || m.pathCursor >= len(m.filteredPath) {
		return m, nil
	}
	path := m.filteredPath[m.pathCursor]
	return m.startExport("PATH: "+path.Title, func(context.Context) export.Plan {
		return export.PlanPath(path, m.allModules)
	})
}

func (m Model) downloadModules(title string, modules []academy.Module) (tea.Model, tea.Cmd) {
	return m.startExport(title, func(ctx context.Context) export.Plan {
		return export.PlanModules(ctx, academy.NewPublicClient(), modules)
	})
}

// Resolution may require fetching public previews. Keep it off Bubble Tea's event loop.
func (m Model) startExport(title string, resolve func(context.Context) export.Plan) (tea.Model, tea.Cmd) {
	client, err := academy.NewClient(m.settings.Cookies)
	if err != nil {
		m.screen = viewConfig
		m.cfgNotice = "[!] " + err.Error()
		return m, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan dlEventMsg, 64)
	m.downloadModel = downloadModel{
		dlOrigin: m.screen,
		dlCh:     ch, dlTitle: title, dlStartedAt: time.Now(), dlRunning: true,
		dlActiveStages: make(map[string]string), cancelDownload: cancel,
	}
	m.screen = viewDownload
	settings := m.settings
	go func() {
		defer close(ch)
		defer cancel()
		plan := resolve(ctx)
		batch := export.NewBatch(plan.Refs, settings.Workers)
		ch <- dlEventMsg{plan: &plan, total: batch.Total(), workers: batch.Workers()}
		summary, err := batch.Run(ctx, client, export.Options(settings), func(ev export.Event) {
			ch <- dlEventMsg{event: ev}
		})
		ch <- dlEventMsg{finished: true, summary: summary, err: err}
	}()
	return m, tea.Batch(waitDLEventCmd(ch), dlTickCmd())
}

func (m Model) applyDownload(msg dlEventMsg) (tea.Model, tea.Cmd) {
	if msg.finished {
		m.dlRunning, m.dlFinishedAt = false, time.Now()
		m.cancelDownload = nil
		if m.quitAfterDownload {
			return m, tea.Quit
		}
		m.dlAuthFailed = errors.Is(msg.err, academy.ErrUnauthorized)
		m.dlCancelled = errors.Is(msg.err, context.Canceled)
		clear(m.dlActiveStages)
		switch {
		case m.dlCancelled:
			m.dlOpenNotice = "Se han conservado los archivos ya guardados."
		case m.dlAuthFailed:
			m.dlOpenNotice = "[!] Sesión caducada. Pulsa Enter para iniciar sesión."
		case msg.summary.IndexErr != nil:
			m.dlOpenNotice = "[!] Error actualizando el índice: " + msg.summary.IndexErr.Error()
		case msg.summary.IndexPath != "":
			m.dlOpenNotice = "[+] " + filepath.Base(msg.summary.IndexPath) + " actualizado (listo para Obsidian)"
		case m.dlTotal == 0:
			m.dlOpenNotice = "No hay módulos disponibles para descargar."
		}
		cmd := m.scanDownloadsCmd()
		return m, cmd
	}
	if msg.plan != nil {
		m.dlTotal, m.dlWorkers = msg.total+len(msg.plan.Errors), msg.workers
		m.dlPreSkipped = msg.plan.Skipped
		for _, err := range msg.plan.Errors {
			m.dlFailed++
			m.dlDone++
			m.dlRows = append(m.dlRows, dlLogRow{idx: m.dlDone, kind: "ERR", errMsg: err.Error()})
		}
	} else {
		m.addDownloadEvent(msg.event, m.height)
	}
	return m, waitDLEventCmd(m.dlCh)
}

func (m *downloadModel) addDownloadEvent(ev export.Event, height int) {
	res := ev.Result
	if ev.Kind == export.Stage {
		m.dlActiveStages[res.ModuleID] = ev.Stage
		return
	}
	delete(m.dlActiveStages, res.ModuleID)
	m.dlDone++
	m.dlExported, m.dlUnlocked = ev.Progress.Exported, ev.Progress.Unlocked
	m.dlPaid, m.dlExisted = ev.Progress.Paid, ev.Progress.Existing
	row := dlLogRow{
		idx: m.dlDone, moduleID: res.ModuleID, area: res.Area, title: res.Title,
		sections: res.SectionCount, hasEmb: res.EmbeddedPath != "", hasPDF: res.PDFPath != "",
		pdfWarn: res.PDFWarning, unlocked: res.AutoUnlocked, durSeconds: ev.Duration.Seconds(),
	}
	if res.OutputPath != "" {
		row.outputDir = filepath.Dir(res.OutputPath)
	}
	switch ev.Kind {
	case export.Exported:
		row.kind = "OK"
	case export.Existing:
		row.kind = "SKIP"
	case export.Paid:
		row.kind, row.cubes = "PAID", ev.Cubes
	case export.Failed:
		m.dlFailed++
		row.kind, row.errMsg = "ERR", ev.Err.Error()
	}
	m.dlRows = append(m.dlRows, row)
	m.dlScroll = max(0, len(m.dlRows)-max(5, height-14))
}

type dlLogRow struct {
	kind       string // "OK", "SKIP", "PAID", "ERR"
	idx        int
	moduleID   string
	area       string
	title      string
	sections   int
	hasEmb     bool
	hasPDF     bool
	pdfWarn    string
	unlocked   bool
	cubes      int
	errMsg     string
	outputDir  string
	durSeconds float64
}

func waitDLEventCmd(ch chan dlEventMsg) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			return dlEventMsg{finished: true}
		}
		return ev
	}
}

func dlTickCmd() tea.Cmd {
	return tea.Tick(200*time.Millisecond, func(t time.Time) tea.Msg {
		return dlTickMsg(t)
	})
}

func (m Model) updateDownloadKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// Drain the event stream before quitting, so workers can close their files.
	if m.dlRunning && (msg.Type == tea.KeyCtrlC || msg.Type == tea.KeyEsc) {
		m.quitAfterDownload = m.quitAfterDownload || msg.Type == tea.KeyCtrlC
		if m.cancelDownload != nil {
			m.cancelDownload()
		}
		return m, nil
	}
	switch strings.ToLower(msg.String()) {
	case "ctrl+c":
		return m, tea.Quit
	case "up", "k":
		if m.dlScroll > 0 {
			m.dlScroll--
		}
		return m, nil
	case "down", "j":
		vis := max(5, m.height-14)
		if m.dlScroll < max(0, len(m.dlRows)-vis) {
			m.dlScroll++
		}
		return m, nil
	case "o":
		if !m.dlRunning {
			dir := m.dlTargetDir()
			if err := openFolder(dir); err != nil {
				m.dlOpenNotice = "[!] No se pudo abrir carpeta: " + err.Error()
			} else {
				m.dlOpenNotice = "[+] Carpeta abierta: " + config.ShortenHome(dir)
			}
		}
		return m, nil
	case "enter", "esc", "q":
		if !m.dlRunning {
			if m.dlAuthFailed {
				m.screen = viewConfig
				m.cfgNotice = "[!] Session expired (HTTP 401). Press [1] for Browser Login or [2] to paste a cookie."
				return m, nil
			}
			m.screen = m.dlOrigin
			return m, nil
		}
	}
	return m, nil
}

func (m Model) dlTargetDir() string {
	if len(m.dlRows) == 1 && m.dlRows[0].outputDir != "" {
		return m.dlRows[0].outputDir
	}
	return m.settings.OutputDir
}

func friendlyStageLabel(stage string) string {
	switch strings.ToLower(strings.TrimSpace(stage)) {
	case "meta":
		return "Leyendo info..."
	case "unlock":
		return "Desbloqueando (0c)..."
	case "sec", "sections":
		return "Bajando secciones..."
	case "img", "images":
		return "Procesando imagenes..."
	case "pdf":
		return "Generando PDF..."
	default:
		return stage
	}
}

func (m downloadModel) sortedActiveStages() string {
	ids := make([]string, 0, len(m.dlActiveStages))
	for id := range m.dlActiveStages {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, fmt.Sprintf("#%s -> %s", id, friendlyStageLabel(m.dlActiveStages[id])))
	}
	return strings.Join(parts, "  |  ")
}
