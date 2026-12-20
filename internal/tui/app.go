package tui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/auth"
	"github.com/purpesec/htbmd-cli/internal/config"
	"github.com/purpesec/htbmd-cli/internal/labs"
	"github.com/purpesec/htbmd-cli/internal/markdown"
)

type screenState int

const (
	viewHome screenState = iota
	viewLoading
	viewBrowser
	viewAreas
	viewPaths
	viewLabsMachines
	viewLabsAutomation
	viewLabsWriteups
	viewStats
	viewConfig
	viewDownload
)

var appVersion = "dev"

// SetAppVersion injects the build version so the TUI can check npm for updates.
func SetAppVersion(v string) {
	if strings.TrimSpace(v) != "" {
		appVersion = strings.TrimSpace(v)
	}
}

type homeMenuItem struct {
	key   string
	title string
	desc  string
}

var homeMenuItems = []homeMenuItem{
	{"1", "Iniciar sesion HTB (SSO)", "Login en navegador -> Academy + Labs"},
	{"2", "HTB Academy", "Modulos, Paths, Areas y Progreso"},
	{"3", "HTB Labs", "Starting Point, Maquinas, VPN y Writeups"},
	{"4", "Configuracion (.env)", "Cookie manual, idioma, PDF, workers"},
	{"0", "Salir", "Cerrar htb2md"},
}

var bulkAreaOrder = []string{"Offensive", "Defensive", "General", "Purple", "LetsDefend", "ALL"}

type browserRow struct {
	isHeader  bool
	area      string
	areaTot   int
	areaAvail int
	areaLocal int
	mod       academy.Module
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

// Bubble Tea messages
type catalogueLoadedMsg struct {
	requestID uint64
	modules   []academy.Module
	usedAuth  bool
	warning   string
	err       error
}

type pathsLoadedMsg struct {
	sessionID uint64
	paths     []academy.PathSummary
	err       error
}

type statsLoadedMsg struct {
	requestID uint64
	mode      string
	content   string
	err       error
}

type dlEventMsg struct {
	stageID   string
	stageName string
	doneRow   *dlLogRow
	authErr   error
	finished  bool
}

type dlTickMsg time.Time

type loginEventMsg struct {
	status string
	done   bool
	result auth.LoginResult
	err    error
}

type updateAvailableMsg struct {
	latest string
}

type Model struct {
	width  int
	height int

	screen        screenState
	returnScreen  screenState
	loadingTarget screenState
	settings      config.Settings
	forcePublic   bool
	pdfEngine     string
	usedAuth      bool
	statusMsg     string
	errMsg        string

	// Home & Areas menu state
	homeCursor    int
	homeNotice    string
	areaCursor    int
	latestVersion string
	bgSyncing     bool
	syncedOnce    bool
	catalogueID   uint64
	sessionID     uint64
	scanID        uint64
	cacheWriter   *catalogueWriter

	// Loading spinner
	spin spinner.Model

	// Browser state
	allModules   []academy.Module
	localMap     map[string]markdown.LocalArtifacts
	rows         []browserRow
	cursor       int
	scrollOffset int
	selectedIDs  map[string]bool
	activeArea   string // "ALL", "Offensive", "Defensive", "General", "Purple", "LetsDefend"
	activeDiff   string // "", "Fundamental", "Easy", "Medium", "Hard"
	statusFilter string // "", "avail", "pending", "in_progress", "fav", "local"
	grouped      bool
	searchActive bool
	searchInput  textinput.Model
	lastClickIdx int
	lastClickAt  time.Time

	// Paths screen
	pathsLoading     bool
	allPaths         []academy.PathSummary
	filteredPath     []academy.PathSummary
	pathCursor       int
	pathScroll       int
	pathFilterType   string // "", "job_role", "skill"
	pathDiff         string // "", "Easy", "Medium", "Hard"
	pathSearchActive bool
	pathSearch       textinput.Model

	// Stats screen
	statsContext string // "academy" or "labs"
	statsMode    string // "academy", "labs", "all"
	statsLoading bool
	statsID      uint64
	labsSession  uint64
	statsView    viewport.Model
	statsReady   bool

	// HTB Labs Machines & Writeups screens
	labsLoading     bool
	labsBgSyncing   bool
	labsSyncedOnce  bool
	labsWorking     bool
	automation      labsAutomation
	automationBusy  map[string]bool
	enumSeq         uint64
	hostEnv         func() labs.HostEnv
	needsSudo       func() bool
	hasActiveTunnel func(labs.Machine) bool
	vpnStarter      func(ctx context.Context, wsDir string, mc labs.Machine, token string, onPhase func(string)) (labs.VPNStatus, error)
	vpnStopper      func() error
	ipResolver      func(ctx context.Context, token string, mc labs.Machine, onPhase func(string)) (string, error)
	enumRunner      func(ctx context.Context, opts labs.EnumRunOptions) labs.EnumRunResult
	exploitSearcher func(ctx context.Context, services []labs.ObservedService) ([]labs.ServiceExploits, error)
	// autoStartPipeline runs VPN + IP + enumeration as soon as the machine card opens.
	autoStartPipeline bool
	labsMachines      []labs.Machine
	labsFiltered      []labs.Machine
	labsCursor        int
	labsScroll        int
	labsScope         string // "", "sp", "active", "retired"
	labsDiff          string // "", "Very Easy", "Easy", "Medium", "Hard", "Insane"
	labsOS            string // "", "Linux", "Windows", "Other"
	labsFilter        string // "", "pwned", "pending", "writeup"
	labsSearchActive  bool
	labsSearch        textinput.Model
	labsNotice        string
	creatorCatalog    labs.CreatorCatalog
	machineIntel      map[string]labs.MachineStudyIntel
	machineIntelBusy  map[string]bool
	writeups          labs.WriteupStore
	wuList            []labs.WriteupEntry
	wuCursor          int
	wuScroll          int
	wuSearchActive    bool
	wuSearch          textinput.Model
	wuEditingStep     int // 0=off, 1=BlogURL, 2=YouTubeURL, 3=Tags
	wuDraft           labs.WriteupEntry
	wuInput           textinput.Model

	// Config screen
	cfgEditingField int // 0 = menu, 2 = cookie, 7 = output, 9 = labs token
	cfgInput        textinput.Model
	cfgNotice       string
	cfgLoginRunning bool
	cfgLoginStatus  string
	cfgLoginCh      chan loginEventMsg
	cfgLoginCancel  context.CancelFunc
	browserName     string

	// Live Download screen
	dlCh           chan dlEventMsg
	dlTitle        string
	dlTotal        int
	dlWorkers      int
	dlPreSkipped   int
	dlStartedAt    time.Time
	dlFinishedAt   time.Time
	dlDone         int
	dlExported     int
	dlUnlocked     int
	dlExisted      int
	dlPaid         int
	dlFailed       int
	dlActiveStages map[string]string
	dlRows         []dlLogRow
	dlRunning      bool
	dlAuthFailed   bool
	dlScroll       int
	dlOpenNotice   string
}

// Run starts the fullscreen interactive Bubble Tea TUI.
func Run(settings config.Settings, startConfig bool, forcePublic bool) error {
	m := newModel(settings, startConfig, forcePublic)
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
	_, err := p.Run()
	return err
}

func newModel(settings config.Settings, startConfig bool, forcePublic bool) Model {
	sp := spinner.New()
	sp.Spinner = spinner.Line
	sp.Style = stHTB

	si := textinput.New()
	si.Prompt = "/ "
	si.PromptStyle = stHTB
	si.TextStyle = stBold
	si.Placeholder = "buscar modulo por nombre, slug o ID..."
	si.PlaceholderStyle = stDim

	pi := textinput.New()
	pi.Prompt = "/ "
	pi.PromptStyle = stHTB
	pi.TextStyle = stBold
	pi.Placeholder = "filtrar CJCA, CDSA, CPTS, AI..."
	pi.PlaceholderStyle = stDim

	ci := textinput.New()
	ci.Prompt = "> "
	ci.PromptStyle = stHTB
	ci.TextStyle = stBold
	ci.CharLimit = 8192

	li := textinput.New()
	li.Prompt = "/ "
	li.PromptStyle = stHTB
	li.TextStyle = stBold
	li.Placeholder = "buscar maquina, SO, dificultad o tag..."
	li.PlaceholderStyle = stDim

	wsi := textinput.New()
	wsi.Prompt = "/ "
	wsi.PromptStyle = stHTB
	wsi.TextStyle = stBold
	wsi.Placeholder = "buscar writeup por maquina, SO, nivel o tag..."
	wsi.PlaceholderStyle = stDim

	wi := textinput.New()
	wi.Prompt = "> "
	wi.PromptStyle = stHTB
	wi.TextStyle = stBold
	wi.CharLimit = 1024

	initialScreen := viewHome
	homeCur := 1 // Default to [2] HTB Academy when already signed in
	homeNotice := ""
	if startConfig {
		initialScreen = viewConfig
	} else if settings.Cookies == "" && !forcePublic {
		homeCur = 0 // Highlight [1] Iniciar sesion HTB (SSO) on first run
		homeNotice = "[*] Primera vez: elige [1] Iniciar sesion HTB (SSO) o [4] Configuracion (.env)"
	}

	bName, _ := markdown.FindChromiumBrowser()
	m := Model{
		width:             110,
		height:            32,
		screen:            initialScreen,
		returnScreen:      viewHome,
		loadingTarget:     viewBrowser,
		homeCursor:        homeCur,
		homeNotice:        homeNotice,
		settings:          settings,
		forcePublic:       forcePublic,
		pdfEngine:         markdown.DetectPDFEngine(),
		browserName:       bName,
		spin:              sp,
		cacheWriter:       &catalogueWriter{},
		selectedIDs:       make(map[string]bool),
		activeArea:        "ALL",
		grouped:           true,
		searchInput:       si,
		pathSearch:        pi,
		labsSearch:        li,
		wuSearch:          wsi,
		wuInput:           wi,
		cfgInput:          ci,
		statsContext:      "academy",
		statsMode:         "academy",
		creatorCatalog:    labs.LoadCreatorCatalog(),
		machineIntel:      make(map[string]labs.MachineStudyIntel),
		machineIntelBusy:  make(map[string]bool),
		writeups:          labs.LoadWriteups(),
		dlActiveStages:    make(map[string]string),
		lastClickIdx:      -1,
		hostEnv:           labs.DetectHostEnv,
		needsSudo:         labs.NeedsSudoPrompt,
		hasActiveTunnel:   labs.HasMatchingActiveTunnel,
		vpnStarter:        labs.EnsureBackgroundVPN,
		vpnStopper:        labs.StopBackgroundVPN,
		ipResolver:        labs.ResolveOrSpawnMachineIP,
		enumRunner:        labs.RunEnumeration,
		exploitSearcher:   labs.SearchExploits,
		autoStartPipeline: true,
	}
	// Preload local caches for instant (<50ms) opening.
	if cachedMods, cachedAuth, _, err := academy.LoadCatalogueCache(m.catalogueSessionKey()); err == nil && len(cachedMods) > 0 {
		m.allModules = cachedMods
		m.usedAuth = cachedAuth
		m.rebuildRows()
	} else if m.screen == viewHome {
		m.catalogueID = 1
		m.bgSyncing = true
	}
	if cachedMachines, err := labs.LoadMachinesCache(settings.LabsToken); err == nil && len(cachedMachines) > 0 {
		m.labsMachines = cachedMachines
		m.rebuildLabsMachines()
	}
	m.rebuildWriteupsList()
	return m
}

func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{
		m.spin.Tick,
		textinput.Blink,
		checkUpdateCmd(),
		fetchCreatorCatalogCmd(),
		scanDownloads(m.scanID, m.settings.OutputDir),
	}
	if m.bgSyncing {
		cmds = append(cmds, m.loadCatalogueCmd())
	}
	return tea.Batch(cmds...)
}

type creatorCatalogLoadedMsg struct {
	catalog labs.CreatorCatalog
}

func fetchCreatorCatalogCmd() tea.Cmd {
	return func() tea.Msg {
		cat, err := labs.FetchCreatorCatalog(context.Background())
		if err != nil {
			return nil
		}
		return creatorCatalogLoadedMsg{catalog: cat}
	}
}

func checkUpdateCmd() tea.Cmd {
	cur := appVersion
	return func() tea.Msg {
		return updateAvailableMsg{latest: config.CheckLatestVersion(cur)}
	}
}

func (m Model) loadCatalogueCmd() tea.Cmd {
	id := m.catalogueID
	settings := m.settings
	forcePublic := m.forcePublic
	return func() tea.Msg {
		pubClient := academy.NewPublicClient()
		var authClient *http.Client
		if !forcePublic && settings.Cookies != "" {
			if c, err := academy.NewClient(settings.Cookies); err == nil {
				authClient = c
			}
		}
		mods, usedAuth, warning, err := academy.LoadCatalogue(pubClient, authClient, forcePublic, true)
		if !forcePublic && settings.Cookies != "" && authClient == nil {
			warning = "Cookie inválida. Mostrando el catálogo público."
		}
		return catalogueLoadedMsg{requestID: id, modules: mods, usedAuth: usedAuth, warning: warning, err: err}
	}
}

func (m Model) loadPathsCmd() tea.Cmd {
	cookies := m.settings.Cookies
	sessionID := m.sessionID
	return func() tea.Msg {
		client, err := academy.NewClient(cookies)
		if err != nil {
			return pathsLoadedMsg{sessionID: sessionID, err: err}
		}
		paths, err := academy.FetchPaths(client)
		return pathsLoadedMsg{sessionID: sessionID, paths: paths, err: err}
	}
}

func (m Model) startStats(mode string) (tea.Model, tea.Cmd) {
	m.statsID++
	m.statsMode, m.statsContext = mode, mode
	m.screen, m.statsLoading = viewStats, true
	return m, m.loadStatsCmd(mode)
}

func (m Model) loadStatsCmd(mode string) tea.Cmd {
	settings := m.settings
	id := m.statsID
	return func() tea.Msg {
		var buf bytes.Buffer
		wantAcad := mode == "academy" || mode == "all"
		wantLabs := mode == "labs" || mode == "all"
		gotAny := false

		if wantAcad {
			if settings.Cookies == "" {
				fmt.Fprintln(&buf, "\n  [!] HTB Academy requires HTB_COOKIES. Press Ctrl-E -> [1] to configure.")
			} else if client, err := academy.NewClient(settings.Cookies); err != nil {
				fmt.Fprintf(&buf, "\n  [!] HTB Academy cookie error: %v\n", err)
			} else if rep, err := academy.FetchProgress(client); err != nil {
				fmt.Fprintf(&buf, "\n  [!] HTB Academy error: %v\n", err)
			} else {
				RenderAcademyDashboard(&buf, rep, settings.OutputDir)
				gotAny = true
			}
		}
		if wantLabs {
			if settings.LabsToken == "" {
				fmt.Fprintln(&buf, "\n  [!] HTB Labs requires HTB_LABS_TOKEN.")
				fmt.Fprintln(&buf, "      1) Generate an App Token at: https://app.hackthebox.com/profile/settings")
				fmt.Fprintln(&buf, "      2) Press [c] (or Ctrl-E -> [9]) to save your token in .env.")
			} else if client, err := labs.NewClient(settings.LabsToken); err != nil {
				fmt.Fprintf(&buf, "\n  [!] HTB Labs token error: %v\n", err)
			} else if rep, err := labs.FetchProgress(client); err != nil {
				fmt.Fprintf(&buf, "\n  [!] HTB Labs error: %v\n", err)
			} else {
				RenderLabsDashboard(&buf, rep)
				gotAny = true
			}
		}
		if !gotAny && buf.Len() == 0 {
			return statsLoadedMsg{requestID: id, mode: mode, err: fmt.Errorf("no progress data available")}
		}
		return statsLoadedMsg{requestID: id, mode: mode, content: buf.String()}
	}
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

func (m *Model) startExport(title string, refs []academy.ModuleRef, preSkippedPaid int) tea.Cmd {
	refs = academy.UniqueRefs(refs)
	if len(refs) == 0 {
		m.statusMsg = "No unlocked/free modules to download."
		return nil
	}
	if m.settings.Cookies == "" {
		m.screen = viewConfig
		m.cfgNotice = "Configure your HTB Academy cookie [1] first to download modules."
		return nil
	}
	workers := m.settings.Workers
	if workers < 1 {
		workers = 1
	}
	if workers > 8 {
		workers = 8
	}
	if workers > len(refs) {
		workers = len(refs)
	}

	ch := make(chan dlEventMsg, 64)
	m.screen = viewDownload
	m.dlCh = ch
	m.dlTitle = title
	m.dlTotal = len(refs)
	m.dlWorkers = workers
	m.dlPreSkipped = preSkippedPaid
	m.dlStartedAt = time.Now()
	m.dlFinishedAt = time.Time{}
	m.dlOpenNotice = ""
	m.dlDone = 0
	m.dlExported = 0
	m.dlUnlocked = 0
	m.dlExisted = 0
	m.dlPaid = 0
	m.dlFailed = 0
	m.dlActiveStages = make(map[string]string)
	m.dlRows = nil
	m.dlRunning = true
	m.dlAuthFailed = false
	m.dlScroll = 0

	settings := m.settings
	go func() {
		defer close(ch)
		client, err := academy.NewClient(settings.Cookies)
		if err != nil {
			ch <- dlEventMsg{authErr: err, doneRow: &dlLogRow{kind: "ERR", idx: 1, moduleID: "-", errMsg: err.Error()}}
			return
		}

		expOpts := academy.ExportOptions{
			Lang:           settings.Lang,
			LocalImages:    settings.LocalImages,
			EmbedImages:    settings.EmbedImages,
			GeneratePDF:    settings.GeneratePDF,
			AutoUnlock:     settings.AutoUnlock,
			SkipExisting:   len(refs) > 1,
			OutputRoot:     settings.OutputDir,
			OrganizeByArea: true,
			OnStage: func(modID, stage string) {
				select {
				case ch <- dlEventMsg{stageID: modID, stageName: stage}:
				default:
				}
			},
		}

		jobs := make(chan academy.ModuleRef, len(refs))
		for _, r := range refs {
			jobs <- r
		}
		close(jobs)

		var doneCount atomic.Int32
		var authFail atomic.Bool
		var wg sync.WaitGroup

		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for target := range jobs {
					if authFail.Load() {
						return
					}
					start := time.Now()
					res, err := academy.ExportModule(client, target, expOpts)
					idx := int(doneCount.Add(1))
					if err != nil {
						var paidErr *academy.ErrModuleLockedPaid
						if errors.As(err, &paidErr) {
							ch <- dlEventMsg{doneRow: &dlLogRow{
								kind: "PAID", idx: idx, moduleID: target.ID, area: target.Area,
								title: paidErr.ModuleName, cubes: paidErr.Cubes,
							}}
							continue
						}
						if errors.Is(err, academy.ErrUnauthorized) {
							authFail.Store(true)
							ch <- dlEventMsg{
								authErr: err,
								doneRow: &dlLogRow{kind: "ERR", idx: idx, moduleID: target.ID, errMsg: err.Error()},
							}
							return
						}
						ch <- dlEventMsg{doneRow: &dlLogRow{kind: "ERR", idx: idx, moduleID: target.ID, errMsg: err.Error()}}
						continue
					}
					if res.SkippedExists {
						outDir := ""
						if res.OutputPath != "" {
							outDir = filepath.Dir(res.OutputPath)
						}
						ch <- dlEventMsg{doneRow: &dlLogRow{
							kind: "SKIP", idx: idx, moduleID: res.ModuleID, area: res.Area, title: res.Title, outputDir: outDir,
						}}
						continue
					}
					outDir := ""
					if res.OutputPath != "" {
						outDir = filepath.Dir(res.OutputPath)
					}
					ch <- dlEventMsg{doneRow: &dlLogRow{
						kind: "OK", idx: idx, moduleID: res.ModuleID, area: res.Area, title: res.Title,
						sections: res.SectionCount, hasEmb: res.EmbeddedPath != "", hasPDF: res.PDFPath != "",
						pdfWarn: res.PDFWarning, unlocked: res.AutoUnlocked, outputDir: outDir, durSeconds: time.Since(start).Seconds(),
					}}
				}
			}()
		}
		wg.Wait()
	}()

	return tea.Batch(waitDLEventCmd(ch), dlTickCmd())
}

func (m Model) matchesStatusFilter(mod academy.Module) bool {
	switch m.statusFilter {
	case "avail":
		return academy.IsAvailable(mod)
	case "pending":
		return academy.IsAvailable(mod) && !m.localMap[mod.Slug].Any()
	case "in_progress":
		return mod.Progress > 0 && mod.Progress < 100
	case "fav":
		return mod.IsFavourite
	case "local":
		return m.localMap[mod.Slug].Any()
	default:
		return true
	}
}

func (m *Model) rebuildRows() {
	query := strings.TrimSpace(m.searchInput.Value())
	mods := academy.FindModules(m.allModules, query)
	if m.statusFilter != "" {
		filtered := make([]academy.Module, 0, len(mods))
		for _, mod := range mods {
			if m.matchesStatusFilter(mod) {
				filtered = append(filtered, mod)
			}
		}
		mods = filtered
	}
	if m.activeDiff != "" {
		mods = academy.FilterByDifficulty(mods, m.activeDiff)
	}
	if m.activeArea != "ALL" {
		mods = academy.FilterByArea(mods, m.activeArea)
	}
	if m.grouped {
		academy.SortGroupedByArea(mods)
	} else {
		academy.SortByName(mods)
	}

	// Count per-area stats for headers
	areaTot := map[string]int{}
	areaAvail := map[string]int{}
	areaLoc := map[string]int{}
	for _, mod := range mods {
		a := mod.Area
		if a == "" {
			a = "Other"
		}
		areaTot[a]++
		if academy.IsAvailable(mod) {
			areaAvail[a]++
		}
		if m.localMap[mod.Slug].Any() {
			areaLoc[a]++
		}
	}

	rows := make([]browserRow, 0, len(mods)+6)
	lastArea := ""
	for _, mod := range mods {
		a := mod.Area
		if a == "" {
			a = "Other"
		}
		if m.grouped && a != lastArea {
			rows = append(rows, browserRow{
				isHeader:  true,
				area:      a,
				areaTot:   areaTot[a],
				areaAvail: areaAvail[a],
				areaLocal: areaLoc[a],
			})
			lastArea = a
		}
		rows = append(rows, browserRow{mod: mod})
	}
	m.rows = rows
	if m.cursor >= len(m.rows) {
		m.cursor = max(0, len(m.rows)-1)
	}
	m.clampBrowserScroll()
}

func (m *Model) rebuildPathFilter() {
	q := strings.ToLower(strings.TrimSpace(m.pathSearch.Value()))
	out := make([]academy.PathSummary, 0, len(m.allPaths))
	for _, p := range m.allPaths {
		if m.pathFilterType != "" && p.Type != m.pathFilterType {
			continue
		}
		if m.pathDiff != "" && !strings.EqualFold(strings.TrimSpace(p.Difficulty), m.pathDiff) {
			continue
		}
		if q == "" ||
			strings.Contains(strings.ToLower(p.Title), q) ||
			strings.Contains(strings.ToLower(p.Slug), q) ||
			strings.Contains(strings.ToLower(p.CertAcronym), q) ||
			strings.Contains(strings.ToLower(p.Difficulty), q) ||
			strconv.Itoa(p.ID) == q {
			out = append(out, p)
		}
	}
	m.filteredPath = out
	if m.pathCursor >= len(m.filteredPath) {
		m.pathCursor = max(0, len(m.filteredPath)-1)
	}
	m.clampPathScroll()
}

func (m Model) listViewportHeight() int {
	h := m.height - 9
	if h < 6 {
		return 6
	}
	return h
}

func (m *Model) clampBrowserScroll() {
	vh := m.listViewportHeight()
	if m.cursor < m.scrollOffset {
		m.scrollOffset = m.cursor
	}
	if m.cursor >= m.scrollOffset+vh {
		m.scrollOffset = m.cursor - vh + 1
	}
	if m.scrollOffset < 0 {
		m.scrollOffset = 0
	}
}

func (m *Model) clampPathScroll() {
	vh := m.height - 9
	if vh < 6 {
		vh = 6
	}
	if m.pathCursor < m.pathScroll {
		m.pathScroll = m.pathCursor
	}
	if m.pathCursor >= m.pathScroll+vh {
		m.pathScroll = m.pathCursor - vh + 1
	}
	if m.pathScroll < 0 {
		m.pathScroll = 0
	}
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		if m.screen == viewLabsAutomation {
			m.updateAutomationContent()
		}
		if m.statsReady {
			m.statsView.Width = max(40, msg.Width-4)
			m.statsView.Height = max(10, msg.Height-7)
		}
		m.clampBrowserScroll()
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd

	case updateAvailableMsg:
		if msg.latest != "" {
			m.latestVersion = msg.latest
		}
		return m, nil

	case creatorCatalogLoadedMsg:
		m.creatorCatalog = msg.catalog
		m.rebuildLabsMachines()
		m.rebuildWriteupsList()
		return m, nil

	case machineIntelLoadedMsg:
		m.applyMachineIntel(msg)
		return m, nil

	case officialWriteupOpenedMsg:
		notice := ""
		switch {
		case msg.openedPDF:
			notice = "[+] Abriendo Writeup oficial HTB (PDF) de " + msg.machineName
		case msg.fallback:
			notice = "[*] Writeup oficial (PDF requiere VIP en HTB) — abriendo ficha web: " + msg.url
		case msg.err != nil:
			notice = "[!] No se pudo abrir writeup de " + msg.machineName + ": " + msg.err.Error()
		default:
			notice = "[+] Abriendo Writeup: " + msg.url
		}
		m.labsNotice = notice
		if m.screen == viewLabsAutomation {
			m.automation.enumNotice = notice
			m.updateAutomationContent()
		}
		return m, nil

	case catalogueLoadedMsg:
		cmd := m.applyCatalogue(msg)
		return m, cmd
	case localDownloadsMsg:
		if msg.id == m.scanID {
			m.localMap = msg.artifacts
			m.rebuildCatalogueRows()
		}
		return m, nil
	case catalogueSaveError:
		if msg.requestID == m.catalogueID {
			m.statusMsg = "No se pudo guardar la cache: " + msg.err.Error()
		}
		return m, nil

	case automationLoadedMsg:
		cmd := m.applyLabsAutomation(msg)
		return m, cmd

	case prepLoadedMsg:
		m.applyAutomationPrep(msg)
		return m, nil

	case sudoAuthDoneMsg:
		return m.applySudoAuthDone(msg)

	case autoPipelineEventMsg:
		cmd := m.applyAutoPipelineEvent(msg)
		return m, cmd

	case vpnToggleDoneMsg:
		cmd := m.applyVPNToggleDone(msg)
		return m, cmd

	case enumEventMsg:
		cmd := m.applyEnumEvent(msg)
		return m, cmd

	case searchsploitDoneMsg:
		m.applySearchSploitDone(msg)
		return m, nil

	case labsWorkspaceMsg:
		m.labsWorking = false
		if msg.err != nil {
			m.labsNotice = "[!] Error creando workspace: " + msg.err.Error()
			return m, nil
		}
		shortDir := config.ShortenHome(msg.res.Dir)
		if msg.res.VPNFile != "" {
			m.labsNotice = fmt.Sprintf("[+] Listo: %s + %s  ([o] Abrir)",
				shortDir, filepath.Base(msg.res.VPNFile))
		} else if msg.res.VPNWarning != "" {
			m.labsNotice = fmt.Sprintf("[+] Carpeta lista: %s  (VPN: %s)", shortDir, Truncate(msg.res.VPNWarning, 42))
		} else {
			m.labsNotice = fmt.Sprintf("[+] Listo: %s  ([o] Abrir)", shortDir)
		}
		return m, nil

	case labsMachinesLoadedMsg:
		if msg.session != m.labsSession {
			return m, nil
		}
		if msg.activeOnly {
			m.labsLoading = false
			if msg.err == nil && len(m.labsMachines) == 0 && len(msg.machines) > 0 {
				m.labsMachines = msg.machines
				m.rebuildLabsMachines()
				m.rebuildWriteupsList()
			}
			return m, nil
		}
		m.labsLoading = false
		m.labsBgSyncing = false
		if msg.err != nil {
			m.labsNotice = "[!] " + msg.err.Error()
			return m, nil
		}
		m.labsMachines = msg.machines
		m.labsSyncedOnce = true
		if err := labs.SaveMachinesCache(msg.machines, m.settings.LabsToken); err != nil {
			m.labsNotice = "[!] " + err.Error()
		}
		m.rebuildLabsMachines()
		m.rebuildWriteupsList()
		return m, nil

	case pathsLoadedMsg:
		if msg.sessionID != m.sessionID {
			return m, nil
		}
		m.pathsLoading = false
		if msg.err != nil {
			m.errMsg = msg.err.Error()
			return m, nil
		}
		m.allPaths = msg.paths
		m.rebuildPathFilter()
		return m, nil

	case statsLoadedMsg:
		if m.screen != viewStats || msg.requestID != m.statsID || msg.mode != m.statsMode {
			return m, nil
		}
		m.statsLoading = false
		if !m.statsReady {
			m.statsView = viewport.New(max(40, m.width-4), max(10, m.height-7))
			m.statsReady = true
		}
		if msg.err != nil {
			m.statsView.SetContent("\n  " + stRed.Render("[!] "+msg.err.Error()))
		} else {
			m.statsView.SetContent(msg.content)
		}
		m.statsView.GotoTop()
		return m, nil

	case loginEventMsg:
		if !msg.done {
			if msg.status != "" {
				m.cfgLoginStatus = msg.status
			}
			if m.cfgLoginRunning && m.cfgLoginCh != nil {
				return m, waitLoginEventCmd(m.cfgLoginCh)
			}
			return m, nil
		}
		m.cfgLoginRunning = false
		m.cfgLoginStatus = ""
		if m.cfgLoginCancel != nil {
			m.cfgLoginCancel()
			m.cfgLoginCancel = nil
		}
		if msg.err != nil {
			notice := "[!] " + msg.err.Error()
			if errors.Is(msg.err, context.Canceled) {
				notice = "[*] Browser login cancelled."
			}
			m.cfgNotice = notice
			m.homeNotice = notice
			return m, nil
		}
		next := m.settings
		next.Cookies, next.LabsToken = msg.result.AcademyCookies, msg.result.LabsToken
		if !m.persistSettings(next) {
			m.homeNotice = m.cfgNotice
			return m, nil
		}
		var notice string
		if msg.result.LabsToken != "" {
			notice = fmt.Sprintf("[+] SSO OK (%s): Academy @%s + HTB Labs @%s guardados!",
				msg.result.BrowserName, msg.result.AcademyUser, msg.result.LabsUser)
		} else {
			notice = fmt.Sprintf("[+] Academy OK (@%s) guardado! (%s)",
				msg.result.AcademyUser, msg.result.LabsNote)
		}
		m.cfgNotice = notice
		m.homeNotice = notice
		if len(m.allModules) == 0 {
			switch m.screen {
			case viewBrowser, viewAreas:
				return m.openCatalogue(m.screen, false)
			case viewLoading:
				return m.openCatalogue(m.loadingTarget, false)
			}
		}
		if m.screen == viewHome {
			m.homeCursor = 1 // Move focus to [2] Descargas after login
			if len(m.allModules) == 0 {
				cmd := m.startCatalogueLoad()
				return m, cmd
			}
		}
		return m, nil

	case dlTickMsg:
		if m.screen == viewDownload && m.dlRunning {
			return m, dlTickCmd()
		}
		return m, nil

	case dlEventMsg:
		if msg.stageID != "" {
			if msg.stageName == "" {
				delete(m.dlActiveStages, msg.stageID)
			} else {
				m.dlActiveStages[msg.stageID] = msg.stageName
			}
			if m.dlRunning {
				return m, waitDLEventCmd(m.dlCh)
			}
			return m, nil
		}
		if msg.doneRow != nil {
			row := *msg.doneRow
			delete(m.dlActiveStages, row.moduleID)
			m.dlDone++
			switch row.kind {
			case "OK":
				m.dlExported++
				if row.unlocked {
					m.dlUnlocked++
				}
			case "SKIP":
				m.dlExisted++
			case "PAID":
				m.dlPaid++
			case "ERR":
				m.dlFailed++
			}
			m.dlRows = append(m.dlRows, row)
			if msg.authErr != nil {
				m.dlAuthFailed = true
			}
			// Auto-scroll to latest row
			vis := max(5, m.height-14)
			if len(m.dlRows) > vis {
				m.dlScroll = len(m.dlRows) - vis
			}
			if m.dlRunning {
				return m, waitDLEventCmd(m.dlCh)
			}
			return m, nil
		}
		if msg.finished {
			m.dlRunning = false
			m.dlFinishedAt = time.Now()
			m.dlActiveStages = make(map[string]string)
			if m.dlExported > 0 {
				if path, err := markdown.RebuildVaultIndex(m.settings.OutputDir); err != nil {
					m.dlOpenNotice = "[!] Error actualizando el índice: " + err.Error()
				} else if path != "" {
					m.dlOpenNotice = "[+] " + filepath.Base(path) + " actualizado (listo para Obsidian)"
				}
			}
			cmd := m.scanDownloadsCmd()
			return m, cmd
		}
		return m, nil

	case tea.MouseMsg:
		return m.handleMouse(msg)

	case tea.KeyMsg:
		switch m.screen {
		case viewHome:
			return m.updateHomeKey(msg)
		case viewAreas:
			return m.updateAreasKey(msg)
		case viewLoading:
			switch strings.ToLower(msg.String()) {
			case "ctrl+c":
				return m, tea.Quit
			case "esc", "q":
				m.exitAcademyToReturnScreen()
				return m, nil
			}
		case viewBrowser:
			return m.updateBrowserKey(msg)
		case viewPaths:
			return m.updatePathsKey(msg)
		case viewLabsMachines:
			return m.updateLabsMachinesKey(msg)
		case viewLabsAutomation:
			return m.updateLabsAutomationKey(msg)
		case viewLabsWriteups:
			return m.updateLabsWriteupsKey(msg)
		case viewStats:
			return m.updateStatsKey(msg)
		case viewConfig:
			return m.updateConfigKey(msg)
		case viewDownload:
			return m.updateDownloadKey(msg)
		}
	}
	return m, nil
}

func (m Model) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	switch m.screen {
	case viewHome:
		if m.cfgLoginRunning {
			return m, nil
		}
		if msg.Button == tea.MouseButtonWheelUp && m.homeCursor > 0 {
			m.homeCursor--
			return m, nil
		}
		if msg.Button == tea.MouseButtonWheelDown && m.homeCursor < len(homeMenuItems)-1 {
			m.homeCursor++
			return m, nil
		}
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
			// Home menu items start at Y=13 (banner 6 + subtitle 2 + status 2 + box border 1 + header 2)
			rowY := msg.Y - 13
			if rowY >= 0 && rowY < len(homeMenuItems) {
				m.homeCursor = rowY
				return m.executeHomeChoice(rowY)
			}
		}
	case viewAreas:
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft && msg.Y == 0 {
			if tab := detectDownloadNavClick(msg.X); tab > 0 {
				return m.switchDownloadTab(tab)
			}
		}
		if msg.Button == tea.MouseButtonWheelUp && m.areaCursor > 0 {
			m.areaCursor--
			return m, nil
		}
		if msg.Button == tea.MouseButtonWheelDown && m.areaCursor < len(bulkAreaOrder)-1 {
			m.areaCursor++
			return m, nil
		}
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
			rowY := msg.Y - 5
			if rowY >= 0 && rowY < len(bulkAreaOrder) {
				m.areaCursor = rowY
				return m.startAreaBulkExport(bulkAreaOrder[rowY])
			}
		}
	case viewPaths:
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft && msg.Y == 0 {
			m.pathSearchActive = false
			m.pathSearch.Blur()
			if tab := detectDownloadNavClick(msg.X); tab > 0 {
				return m.switchDownloadTab(tab)
			}
		}
		if msg.Button == tea.MouseButtonWheelUp && m.pathCursor > 0 {
			m.pathCursor--
			m.clampPathScroll()
			return m, nil
		}
		if msg.Button == tea.MouseButtonWheelDown && m.pathCursor < len(m.filteredPath)-1 {
			m.pathCursor++
			m.clampPathScroll()
			return m, nil
		}
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
			rowY := msg.Y - 5
			if rowY >= 0 {
				idx := m.pathScroll + rowY
				if idx >= 0 && idx < len(m.filteredPath) {
					m.pathSearchActive = false
					m.pathSearch.Blur()
					now := time.Now()
					if idx == m.lastClickIdx && now.Sub(m.lastClickAt) < 450*time.Millisecond {
						m.pathCursor = idx
						m.lastClickIdx = -1
						return m.triggerPathEnter()
					}
					m.pathCursor = idx
					m.lastClickIdx = idx
					m.lastClickAt = now
					m.clampPathScroll()
				}
			}
		}
	case viewBrowser:
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft && msg.Y == 0 {
			m.searchActive = false
			m.searchInput.Blur()
			if tab := detectDownloadNavClick(msg.X); tab > 0 {
				return m.switchDownloadTab(tab)
			}
		}
		if msg.Button == tea.MouseButtonWheelUp {
			if m.cursor > 0 {
				m.cursor--
				m.clampBrowserScroll()
			}
			return m, nil
		}
		if msg.Button == tea.MouseButtonWheelDown {
			if m.cursor < len(m.rows)-1 {
				m.cursor++
				m.clampBrowserScroll()
			}
			return m, nil
		}
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
			// Rows start at Y=5 (top border + title + tabs + search + separator)
			rowY := msg.Y - 5
			if rowY >= 0 && rowY < m.listViewportHeight() {
				idx := m.scrollOffset + rowY
				if idx >= 0 && idx < len(m.rows) {
					m.searchActive = false
					m.searchInput.Blur()
					now := time.Now()
					if idx == m.lastClickIdx && now.Sub(m.lastClickAt) < 450*time.Millisecond {
						m.cursor = idx
						m.lastClickIdx = -1
						return m.triggerBrowserEnter()
					}
					m.cursor = idx
					m.lastClickIdx = idx
					m.lastClickAt = now
					m.clampBrowserScroll()
				}
			}
		}
	case viewLabsAutomation:
		if m.automation.sudoIntent != "" {
			return m, nil
		}
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
			if msg.Y == 0 {
				if tab := detectLabsNavClick(msg.X); tab > 0 {
					return m.switchLabsTab(tab)
				}
			}
			// Clicking the "[a] Auto 1-clic: ..." banner at Y=3 (when scrolled to top) launches [a].
			if msg.Y == 3 && m.automation.view.YOffset == 0 && !m.automation.enumInputActive {
				return m.triggerAutomationAuto()
			}
		}
		var cmd tea.Cmd
		m.automation.view, cmd = m.automation.view.Update(msg)
		return m, cmd
	case viewLabsMachines:
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft && msg.Y == 0 {
			m.labsSearchActive = false
			m.labsSearch.Blur()
			if tab := detectLabsNavClick(msg.X); tab > 0 {
				return m.switchLabsTab(tab)
			}
		}
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft && msg.Y == 1 {
			m.labsSearchActive = false
			m.labsSearch.Blur()
			if scope, ok := m.detectLabsCatClick(msg.X); ok {
				m.labsScope = scope
				m.labsCursor = 0
				m.rebuildLabsMachines()
				return m, nil
			}
		}
		if msg.Button == tea.MouseButtonWheelUp && m.labsCursor > 0 {
			m.labsCursor--
			m.clampLabsScroll()
			return m, nil
		}
		if msg.Button == tea.MouseButtonWheelDown && m.labsCursor < len(m.labsFiltered)-1 {
			m.labsCursor++
			m.clampLabsScroll()
			return m, nil
		}
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft &&
			m.wuEditingStep == 0 && !m.labsLoading && msg.X > 0 && msg.X <= m.labsMachinesListWidth() {
			// Rows start at Y=5 (subnav + cat tabs + box border + search + separator)
			rowY := msg.Y - 5
			vh := max(6, m.height-11)
			if rowY >= 0 && rowY < vh {
				idx := m.labsScroll + rowY
				if idx >= 0 && idx < len(m.labsFiltered) {
					m.labsCursor = idx
					m.clampLabsScroll()
					return m.openLabsAutomation(m.labsFiltered[idx])
				}
			}
		}
	case viewLabsWriteups:
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft && msg.Y == 0 {
			m.wuSearchActive = false
			m.wuSearch.Blur()
			if tab := detectLabsNavClick(msg.X); tab > 0 {
				return m.switchLabsTab(tab)
			}
		}
		if msg.Button == tea.MouseButtonWheelUp && m.wuCursor > 0 {
			m.wuCursor--
			m.rebuildWriteupsList()
			return m, nil
		}
		if msg.Button == tea.MouseButtonWheelDown && m.wuCursor < len(m.wuList)-1 {
			m.wuCursor++
			m.rebuildWriteupsList()
			return m, nil
		}
	case viewStats:
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft && msg.Y == 0 {
			if m.statsContext == "labs" {
				if tab := detectLabsNavClick(msg.X); tab > 0 {
					return m.switchLabsTab(tab)
				}
			} else {
				if tab := detectDownloadNavClick(msg.X); tab > 0 {
					return m.switchDownloadTab(tab)
				}
			}
		}
		if m.statsReady {
			var cmd tea.Cmd
			m.statsView, cmd = m.statsView.Update(msg)
			return m, cmd
		}
	}
	return m, nil
}

func (m Model) updateHomeKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.cfgLoginRunning {
		switch strings.ToLower(msg.String()) {
		case "ctrl+c":
			if m.cfgLoginCancel != nil {
				m.cfgLoginCancel()
			}
			return m, tea.Quit
		case "esc":
			if m.cfgLoginCancel != nil {
				m.cfgLoginCancel()
			}
			m.cfgLoginStatus = "Cancelando login en navegador..."
			return m, nil
		}
		return m, nil
	}

	switch strings.ToLower(msg.String()) {
	case "ctrl+c", "q", "esc":
		return m, tea.Quit
	case "up", "k":
		if m.homeCursor > 0 {
			m.homeCursor--
		} else {
			m.homeCursor = len(homeMenuItems) - 1
		}
		return m, nil
	case "down", "j":
		m.homeCursor = (m.homeCursor + 1) % len(homeMenuItems)
		return m, nil
	case "enter", " ":
		return m.executeHomeChoice(m.homeCursor)
	case "1":
		m.homeCursor = 0
		return m.executeHomeChoice(0)
	case "2":
		m.homeCursor = 1
		return m.executeHomeChoice(1)
	case "3":
		m.homeCursor = 2
		return m.executeHomeChoice(2)
	case "4":
		m.homeCursor = 3
		return m.executeHomeChoice(3)
	case "0":
		return m, tea.Quit
	}
	return m, nil
}

func (m Model) executeHomeChoice(idx int) (tea.Model, tea.Cmd) {
	m.homeNotice = ""
	switch idx {
	case 0: // [1] Iniciar sesion HTB (SSO)
		cmd := m.startBrowserLogin()
		return m, cmd

	case 1: // [2] HTB Academy
		m.returnScreen = viewHome
		return m.switchDownloadTab(1)

	case 2: // [3] HTB Labs
		m.returnScreen = viewHome
		return m.switchLabsTab(1)

	case 3: // [4] Configuracion (.env)
		m.returnScreen = viewHome
		m.screen = viewConfig
		m.cfgEditingField = 0
		m.cfgNotice = ""
		return m, nil

	case 4: // [0] Salir
		return m, tea.Quit
	}
	return m, nil
}

// detectDownloadNavClick maps X coordinates on Y=0 ("[ HTB ACADEMY ] [1] Modulos [2] Paths [3] Areas [4] Progreso") to tab 1..4.
func detectDownloadNavClick(x int) int {
	switch {
	case x >= 16 && x <= 30:
		return 1
	case x >= 31 && x <= 44:
		return 2
	case x >= 45 && x <= 57:
		return 3
	case x >= 58 && x <= 74:
		return 4
	default:
		return 0
	}
}

// switchDownloadTab switches cleanly between [1] Modulos, [2] Paths, [3] Areas, and [4] Progreso Academy.
func (m Model) switchDownloadTab(tab int) (tea.Model, tea.Cmd) {
	m.searchActive = false
	m.searchInput.Blur()
	m.pathSearchActive = false
	m.pathSearch.Blur()

	switch tab {
	case 1: // Modulos
		return m.openCatalogue(viewBrowser, false)

	case 2: // Paths
		if strings.TrimSpace(m.settings.Cookies) == "" {
			m.statusMsg = "Inicia sesion primero (Menu -> [1] Login SSO) para ver Paths."
			m.homeNotice = "[!] Inicia sesion primero ([1] Login SSO) para ver Paths."
			return m, nil
		}
		m.screen = viewPaths
		m.pathCursor = 0
		m.pathScroll = 0
		if len(m.allPaths) == 0 {
			m.pathsLoading = true
			return m, m.loadPathsCmd()
		}
		m.rebuildPathFilter()
		return m, nil

	case 3: // Areas
		return m.openCatalogue(viewAreas, false)

	case 4: // Progreso Academy
		if strings.TrimSpace(m.settings.Cookies) == "" {
			m.statusMsg = "Inicia sesion primero (Menu -> [1] Login SSO) para ver tu progreso Academy."
			return m, nil
		}
		return m.startStats("academy")
	}
	return m, nil
}

// exitAcademyToReturnScreen returns to the Labs screen if the user jumped into Academy via [m],
// or falls back to the main home menu.
func (m *Model) exitAcademyToReturnScreen() {
	if m.returnScreen == viewLabsAutomation || m.returnScreen == viewLabsMachines {
		m.screen = m.returnScreen
		m.returnScreen = viewHome
		if m.screen == viewLabsAutomation {
			m.updateAutomationContent()
		}
		return
	}
	m.screen = viewHome
}

func (m Model) updateAreasKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch strings.ToLower(msg.String()) {
	case "ctrl+c":
		return m, tea.Quit
	case "esc", "q":
		m.exitAcademyToReturnScreen()
		return m, nil
	case "1":
		return m.switchDownloadTab(1)
	case "2":
		return m.switchDownloadTab(2)
	case "3":
		return m.switchDownloadTab(3)
	case "4":
		return m.switchDownloadTab(4)
	case "up", "k":
		if m.areaCursor > 0 {
			m.areaCursor--
		} else {
			m.areaCursor = len(bulkAreaOrder) - 1
		}
		return m, nil
	case "down", "j":
		m.areaCursor = (m.areaCursor + 1) % len(bulkAreaOrder)
		return m, nil
	case "enter", " ":
		return m.startAreaBulkExport(bulkAreaOrder[m.areaCursor])
	}
	return m, nil
}

func (m Model) startAreaBulkExport(area string) (tea.Model, tea.Cmd) {
	pubClient := academy.NewPublicClient()
	mods := m.allModules
	title := "ALL AREAS"
	if area != "ALL" {
		mods = academy.FilterByArea(m.allModules, area)
		title = "AREA: " + strings.ToUpper(area)
	}
	var refs []academy.ModuleRef
	preSkipped := 0
	for _, mod := range mods {
		if m.usedAuth && !academy.IsAvailable(mod) {
			preSkipped++
			continue
		}
		if ref, err := academy.RefFromModule(pubClient, mod); err == nil {
			refs = append(refs, ref)
		}
	}
	m.returnScreen = viewHome
	return m, m.startExport(title, refs, preSkipped)
}

func (m Model) updateBrowserKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.searchActive {
		switch strings.ToLower(msg.String()) {
		case "ctrl+c":
			return m, tea.Quit
		case "esc":
			if m.searchInput.Value() != "" {
				m.searchInput.SetValue("")
				m.cursor = 0
				m.rebuildRows()
			}
			m.searchActive = false
			m.searchInput.Blur()
			return m, nil
		case "enter":
			m.searchActive = false
			m.searchInput.Blur()
			return m, nil
		case "up":
			if m.cursor > 0 {
				m.cursor--
				m.clampBrowserScroll()
			}
			return m, nil
		case "down":
			if m.cursor < len(m.rows)-1 {
				m.cursor++
				m.clampBrowserScroll()
			}
			return m, nil
		}
		prev := m.searchInput.Value()
		var cmd tea.Cmd
		m.searchInput, cmd = m.searchInput.Update(msg)
		if m.searchInput.Value() != prev {
			m.cursor = 0
			m.rebuildRows()
		}
		return m, cmd
	}

	switch strings.ToLower(msg.String()) {
	case "ctrl+c":
		return m, tea.Quit
	case "esc", "q":
		if m.searchInput.Value() != "" {
			m.searchInput.SetValue("")
			m.cursor = 0
			m.rebuildRows()
			return m, nil
		}
		m.exitAcademyToReturnScreen()
		return m, nil
	case "/":
		m.searchActive = true
		m.searchInput.Focus()
		return m, nil
	case "1":
		return m.switchDownloadTab(1)
	case "2":
		return m.switchDownloadTab(2)
	case "3":
		return m.switchDownloadTab(3)
	case "4":
		return m.switchDownloadTab(4)
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
			m.clampBrowserScroll()
		}
		return m, nil
	case "down", "j":
		if m.cursor < len(m.rows)-1 {
			m.cursor++
			m.clampBrowserScroll()
		}
		return m, nil
	case "pgup":
		m.cursor = max(0, m.cursor-m.listViewportHeight())
		m.clampBrowserScroll()
		return m, nil
	case "pgdown":
		m.cursor = min(max(0, len(m.rows)-1), m.cursor+m.listViewportHeight())
		m.clampBrowserScroll()
		return m, nil
	case "f1", "alt+0":
		m.activeArea = "ALL"
		m.cursor = 0
		m.rebuildRows()
		return m, nil
	case "f2", "alt+1":
		m.activeArea = "Offensive"
		m.cursor = 0
		m.rebuildRows()
		return m, nil
	case "f3", "alt+2":
		m.activeArea = "Defensive"
		m.cursor = 0
		m.rebuildRows()
		return m, nil
	case "f4", "alt+3":
		m.activeArea = "General"
		m.cursor = 0
		m.rebuildRows()
		return m, nil
	case "f5", "alt+4":
		m.activeArea = "Purple"
		m.cursor = 0
		m.rebuildRows()
		return m, nil
	case "f6", "alt+5":
		m.activeArea = "LetsDefend"
		m.cursor = 0
		m.rebuildRows()
		return m, nil
	case "ctrl+g", "g":
		m.grouped = !m.grouped
		m.rebuildRows()
		return m, nil
	case "ctrl+f", "f":
		switch m.statusFilter {
		case "":
			m.statusFilter = "avail"
		case "avail":
			m.statusFilter = "pending"
		case "pending":
			m.statusFilter = "in_progress"
		case "in_progress":
			m.statusFilter = "fav"
		case "fav":
			m.statusFilter = "local"
		default:
			m.statusFilter = ""
		}
		m.cursor = 0
		m.rebuildRows()
		return m, nil
	case "o":
		if m.cursor >= 0 && m.cursor < len(m.rows) && !m.rows[m.cursor].isHeader {
			mod := m.rows[m.cursor].mod
			art := m.localMap[mod.Slug]
			if art.Any() && art.Dir != "" {
				if err := openFolder(art.Dir); err != nil {
					m.statusMsg = "Error abriendo carpeta: " + err.Error()
				} else {
					m.statusMsg = "Carpeta abierta: " + config.ShortenHome(art.Dir)
				}
			} else {
				m.statusMsg = "Este modulo aun no esta descargado en local (pulsa Enter para bajarlo)."
			}
		}
		return m, nil
	case "w":
		if m.cursor >= 0 && m.cursor < len(m.rows) && !m.rows[m.cursor].isHeader {
			mod := m.rows[m.cursor].mod
			targetURL := mod.PreviewURL
			if mod.ID > 0 {
				targetURL = fmt.Sprintf("%s/app/module/%d", academy.BaseURL, mod.ID)
			}
			if targetURL != "" {
				if err := openTarget(targetURL); err != nil {
					m.statusMsg = "Error abriendo web: " + err.Error()
				} else {
					m.statusMsg = "Abierto en navegador: " + targetURL
				}
			}
		}
		return m, nil
	case "d":
		switch m.activeDiff {
		case "":
			m.activeDiff = "Fundamental"
		case "Fundamental":
			m.activeDiff = "Easy"
		case "Easy":
			m.activeDiff = "Medium"
		case "Medium":
			m.activeDiff = "Hard"
		default:
			m.activeDiff = ""
		}
		m.cursor = 0
		m.rebuildRows()
		return m, nil
	case "ctrl+l":
		idx := 0
		for i, l := range config.SupportedLanguages {
			if l.Code == m.settings.Lang {
				idx = (i + 1) % len(config.SupportedLanguages)
				break
			}
		}
		next := m.settings
		next.Lang = config.SupportedLanguages[idx].Code
		if !m.persistSettings(next) {
			m.statusMsg = m.cfgNotice
		}
		return m, nil
	case "ctrl+p":
		next := m.settings
		next.GeneratePDF = !next.GeneratePDF
		if !m.persistSettings(next) {
			m.statusMsg = m.cfgNotice
		}
		return m, nil
	case "tab", " ":
		if m.cursor >= 0 && m.cursor < len(m.rows) && !m.rows[m.cursor].isHeader {
			key := moduleKey(m.rows[m.cursor].mod)
			if m.selectedIDs[key] {
				delete(m.selectedIDs, key)
			} else {
				m.selectedIDs[key] = true
			}
			if m.cursor < len(m.rows)-1 {
				m.cursor++
				m.clampBrowserScroll()
			}
		}
		return m, nil
	case "ctrl+a":
		for _, r := range m.rows {
			if !r.isHeader {
				m.selectedIDs[moduleKey(r.mod)] = true
			}
		}
		return m, nil
	case "ctrl+d":
		m.selectedIDs = make(map[string]bool)
		return m, nil
	case "ctrl+r", "r":
		return m.openCatalogue(viewBrowser, true)
	case "ctrl+e":
		m.returnScreen = viewBrowser
		m.screen = viewConfig
		m.cfgEditingField = 0
		m.cfgNotice = ""
		return m, nil
	case "ctrl+t":
		m.returnScreen = viewBrowser
		return m.switchDownloadTab(4)
	case "ctrl+b":
		return m.switchDownloadTab(2)
	case "enter":
		return m.triggerBrowserEnter()
	}
	return m, nil
}

func moduleKey(mod academy.Module) string {
	if mod.ID > 0 {
		return strconv.Itoa(mod.ID)
	}
	return mod.Slug
}

func (m Model) triggerBrowserEnter() (tea.Model, tea.Cmd) {
	pubClient := academy.NewPublicClient()
	// 1. If user multi-selected modules with Tab / Ctrl-A, export all selected modules.
	if len(m.selectedIDs) > 0 {
		var refs []academy.ModuleRef
		preSkipped := 0
		for _, mod := range m.allModules {
			if !m.selectedIDs[moduleKey(mod)] {
				continue
			}
			if m.usedAuth && !academy.IsAvailable(mod) {
				preSkipped++
				continue
			}
			if ref, err := academy.RefFromModule(pubClient, mod); err == nil {
				refs = append(refs, ref)
			}
		}
		m.selectedIDs = make(map[string]bool)
		return m, m.startExport(fmt.Sprintf("SELECTED (%d modules)", len(refs)), refs, preSkipped)
	}

	if m.cursor < 0 || m.cursor >= len(m.rows) {
		return m, nil
	}
	row := m.rows[m.cursor]

	// 2. Clicked/Enter on an Area Header -> Bulk dump all available/free modules in that area!
	if row.isHeader {
		areaMods := academy.FilterByArea(m.allModules, row.area)
		var refs []academy.ModuleRef
		preSkipped := 0
		for _, mod := range areaMods {
			if m.usedAuth && !academy.IsAvailable(mod) {
				preSkipped++
				continue
			}
			if ref, err := academy.RefFromModule(pubClient, mod); err == nil {
				refs = append(refs, ref)
			}
		}
		return m, m.startExport("AREA: "+strings.ToUpper(row.area), refs, preSkipped)
	}

	// 3. Single module download
	ref, err := academy.RefFromModule(pubClient, row.mod)
	if err != nil {
		m.statusMsg = "Could not resolve module: " + err.Error()
		return m, nil
	}
	return m, m.startExport(row.mod.Name, []academy.ModuleRef{ref}, 0)
}

func (m Model) triggerPathEnter() (tea.Model, tea.Cmd) {
	if m.pathCursor < 0 || m.pathCursor >= len(m.filteredPath) {
		return m, nil
	}
	chosen := m.filteredPath[m.pathCursor]
	modByID := make(map[int]academy.Module, len(m.allModules))
	for _, mod := range m.allModules {
		modByID[mod.ID] = mod
	}
	var refs []academy.ModuleRef
	preSkipped := 0
	for _, mid := range chosen.ModuleIDs {
		if mod, ok := modByID[mid]; ok {
			if m.usedAuth && !academy.IsAvailable(mod) {
				preSkipped++
				continue
			}
			refs = append(refs, academy.ModuleRef{
				ID:         strconv.Itoa(mod.ID),
				RefererURL: fmt.Sprintf("%s/app/module/%d", academy.BaseURL, mod.ID),
				Area:       mod.Area,
				Slug:       mod.Slug,
			})
		} else {
			idStr := strconv.Itoa(mid)
			refs = append(refs, academy.ModuleRef{
				ID:         idStr,
				RefererURL: academy.BaseURL + "/app/module/" + idStr,
			})
		}
	}
	m.returnScreen = viewPaths
	return m, m.startExport("PATH: "+chosen.Title, refs, preSkipped)
}

func (m Model) updatePathsKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.pathSearchActive {
		switch strings.ToLower(msg.String()) {
		case "ctrl+c":
			return m, tea.Quit
		case "esc":
			if m.pathSearch.Value() != "" {
				m.pathSearch.SetValue("")
				m.pathCursor = 0
				m.rebuildPathFilter()
			}
			m.pathSearchActive = false
			m.pathSearch.Blur()
			return m, nil
		case "enter":
			m.pathSearchActive = false
			m.pathSearch.Blur()
			return m, nil
		case "up":
			if m.pathCursor > 0 {
				m.pathCursor--
				m.clampPathScroll()
			}
			return m, nil
		case "down":
			if m.pathCursor < len(m.filteredPath)-1 {
				m.pathCursor++
				m.clampPathScroll()
			}
			return m, nil
		}
		prev := m.pathSearch.Value()
		var cmd tea.Cmd
		m.pathSearch, cmd = m.pathSearch.Update(msg)
		if m.pathSearch.Value() != prev {
			m.pathCursor = 0
			m.rebuildPathFilter()
		}
		return m, cmd
	}

	switch strings.ToLower(msg.String()) {
	case "ctrl+c":
		return m, tea.Quit
	case "esc", "q":
		if m.pathSearch.Value() != "" {
			m.pathSearch.SetValue("")
			m.pathCursor = 0
			m.rebuildPathFilter()
			return m, nil
		}
		m.exitAcademyToReturnScreen()
		return m, nil
	case "/":
		m.pathSearchActive = true
		m.pathSearch.Focus()
		return m, nil
	case "1":
		return m.switchDownloadTab(1)
	case "2":
		return m.switchDownloadTab(2)
	case "3":
		return m.switchDownloadTab(3)
	case "4":
		return m.switchDownloadTab(4)
	case "f":
		switch m.pathFilterType {
		case "":
			m.pathFilterType = "job_role"
		case "job_role":
			m.pathFilterType = "skill"
		default:
			m.pathFilterType = ""
		}
		m.pathCursor = 0
		m.pathScroll = 0
		m.rebuildPathFilter()
		return m, nil
	case "d":
		switch m.pathDiff {
		case "":
			m.pathDiff = "Easy"
		case "Easy":
			m.pathDiff = "Medium"
		case "Medium":
			m.pathDiff = "Hard"
		default:
			m.pathDiff = ""
		}
		m.pathCursor = 0
		m.pathScroll = 0
		m.rebuildPathFilter()
		return m, nil
	case "up", "k":
		if m.pathCursor > 0 {
			m.pathCursor--
			m.clampPathScroll()
		}
		return m, nil
	case "down", "j":
		if m.pathCursor < len(m.filteredPath)-1 {
			m.pathCursor++
			m.clampPathScroll()
		}
		return m, nil
	case "w":
		if m.pathCursor >= 0 && m.pathCursor < len(m.filteredPath) {
			pt := m.filteredPath[m.pathCursor]
			targetURL := fmt.Sprintf("%s/app/paths/%d", academy.BaseURL, pt.ID)
			_ = openTarget(targetURL)
		}
		return m, nil
	case "enter":
		return m.triggerPathEnter()
	}
	return m, nil
}

func (m Model) updateStatsKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch strings.ToLower(msg.String()) {
	case "ctrl+c":
		return m, tea.Quit
	case "esc", "q":
		if m.statsContext != "labs" {
			m.exitAcademyToReturnScreen()
		} else {
			m.screen = viewHome
		}
		return m, nil
	case "1":
		if m.statsContext == "labs" {
			return m.switchLabsTab(1)
		}
		return m.switchDownloadTab(1)
	case "2":
		if m.statsContext == "labs" {
			return m.switchLabsTab(2)
		}
		return m.switchDownloadTab(2)
	case "3":
		if m.statsContext == "labs" {
			return m.switchLabsTab(3)
		}
		return m.switchDownloadTab(3)
	case "4":
		if m.statsContext != "labs" {
			return m.switchDownloadTab(4)
		}
		return m, nil
	case "r":
		return m.startStats(m.statsMode)
	case "c", "ctrl+e":
		m.returnScreen = viewHome
		m.screen = viewConfig
		m.cfgEditingField = 0
		return m, nil
	}
	if m.statsReady {
		var cmd tea.Cmd
		m.statsView, cmd = m.statsView.Update(msg)
		return m, cmd
	}
	return m, nil
}

func waitLoginEventCmd(ch <-chan loginEventMsg) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			return loginEventMsg{done: true, err: errors.New("login channel closed")}
		}
		return ev
	}
}

func (m *Model) startBrowserLogin() tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan loginEventMsg, 16)
	m.cfgLoginRunning = true
	m.cfgLoginStatus = "Starting browser for HTB unified SSO login..."
	m.cfgLoginCh = ch
	m.cfgLoginCancel = cancel
	m.cfgNotice = ""

	go func() {
		defer close(ch)
		res, err := auth.BrowserLogin(ctx, auth.Options{
			OnStatus: func(s string) {
				select {
				case ch <- loginEventMsg{status: s}:
				default:
				}
			},
		})
		ch <- loginEventMsg{done: true, result: res, err: err}
	}()

	return waitLoginEventCmd(ch)
}

func (m *Model) persistSettings(next config.Settings) bool {
	path, err := config.Save(next)
	if err != nil {
		m.cfgNotice = "[!] No se pudo guardar: " + err.Error()
		return false
	}
	if next.Cookies != m.settings.Cookies || next.LabsToken != m.settings.LabsToken {
		m.statsID++
		m.statsReady, m.statsLoading = false, false
		m.statsView = viewport.Model{}
	}
	if next.LabsToken != m.settings.LabsToken {
		m.labsSession++
		m.labsMachines, m.labsFiltered = nil, nil
		m.machineIntel, m.machineIntelBusy = nil, nil
		m.labsLoading, m.labsBgSyncing, m.labsSyncedOnce = false, false, false
		m.labsCursor, m.labsScroll = 0, 0
		m.rebuildWriteupsList()
	}
	m.changeAcademySession(next.Cookies)
	next.EnvPath = path
	m.settings = next
	m.cfgNotice = "[+] Configuración guardada."
	return true
}

func (m *Model) closeConfigInput() {
	m.cfgEditingField = 0
	m.cfgInput.Reset()
	m.cfgInput.Blur()
	m.cfgInput.EchoMode = textinput.EchoNormal
}

func (m Model) updateConfigKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.cfgLoginRunning {
		switch strings.ToLower(msg.String()) {
		case "ctrl+c":
			if m.cfgLoginCancel != nil {
				m.cfgLoginCancel()
			}
			return m, tea.Quit
		case "esc":
			if m.cfgLoginCancel != nil {
				m.cfgLoginCancel()
			}
			m.cfgLoginStatus = "Cancelling browser login..."
			return m, nil
		}
		return m, nil
	}

	if m.cfgEditingField != 0 {
		switch strings.ToLower(msg.String()) {
		case "ctrl+c":
			return m, tea.Quit
		case "esc":
			m.closeConfigInput()
			return m, nil
		case "enter":
			val := strings.TrimSpace(m.cfgInput.Value())
			if val == "" {
				m.closeConfigInput()
				return m, nil
			}
			next := m.settings
			switch m.cfgEditingField {
			case 2:
				ck, _, err := config.NormalizeCookieInput(val)
				if err != nil {
					m.cfgNotice = "[!] " + err.Error()
					return m, nil
				}
				next.Cookies = ck
			case 7:
				next.OutputDir = config.ExpandHome(config.TrimQuotes(val))
			case 9:
				if strings.EqualFold(val, "clear") {
					next.LabsToken = ""
				} else {
					next.LabsToken = config.NormalizeLabsToken(val)
				}
			}
			changedDir := next.OutputDir != m.settings.OutputDir
			if !m.persistSettings(next) {
				return m, nil
			}
			m.closeConfigInput()
			if changedDir {
				m.localMap = nil
				cmd := m.scanDownloadsCmd()
				return m, cmd
			}
			return m, nil
		}
		var cmd tea.Cmd
		m.cfgInput, cmd = m.cfgInput.Update(msg)
		return m, cmd
	}

	switch strings.ToLower(msg.String()) {
	case "ctrl+c":
		return m, tea.Quit
	case "enter", "esc":
		if m.returnScreen == viewBrowser {
			m.searchActive = false
			m.searchInput.Blur()
			return m.openCatalogue(viewBrowser, false)
		}
		m.screen = viewHome
		if len(m.allModules) == 0 {
			cmd := m.startCatalogueLoad()
			return m, cmd
		}
		return m, nil
	case "1":
		cmd := m.startBrowserLogin()
		return m, cmd
	case "2":
		m.cfgEditingField = 2
		m.cfgInput.EchoMode = textinput.EchoPassword
		m.cfgInput.SetValue("")
		m.cfgInput.Placeholder = "Paste htb_academy_session, Cookie-Editor JSON, or .env path..."
		m.cfgInput.Focus()
		return m, nil
	case "3":
		idx := 0
		for i, l := range config.SupportedLanguages {
			if l.Code == m.settings.Lang {
				idx = (i + 1) % len(config.SupportedLanguages)
				break
			}
		}
		next := m.settings
		next.Lang = config.SupportedLanguages[idx].Code
		if m.persistSettings(next) {
			m.cfgNotice = "[+] Language: " + config.LangLabel(m.settings.Lang)
		}
		return m, nil
	case "4", "5", "6", "8":
		next := m.settings
		switch msg.String() {
		case "4":
			next.LocalImages = !next.LocalImages
		case "5":
			next.EmbedImages = !next.EmbedImages
		case "6":
			next.GeneratePDF = !next.GeneratePDF
		case "8":
			next.Workers = (next.Workers % 8) + 1
		}
		m.persistSettings(next)
		return m, nil
	case "7":
		m.cfgEditingField = 7
		m.cfgInput.SetValue(m.settings.OutputDir)
		m.cfgInput.Placeholder = "~/HTB-Academy"
		m.cfgInput.Focus()
		return m, nil
	case "9":
		m.cfgEditingField = 9
		m.cfgInput.EchoMode = textinput.EchoPassword
		m.cfgInput.SetValue("")
		m.cfgInput.Placeholder = "Paste HTB Labs App Token (or type 'clear')..."
		m.cfgInput.Focus()
		return m, nil
	}
	return m, nil
}

func (m Model) updateDownloadKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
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
			cmd := m.scanDownloadsCmd()
			if m.returnScreen == viewBrowser {
				m.screen = viewBrowser
				m.searchActive = false
				m.searchInput.Blur()
			} else {
				m.screen = viewHome
			}
			return m, cmd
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

func openFolder(dir string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("explorer.exe", filepath.Clean(dir)).Start()
	case "darwin":
		return exec.Command("open", dir).Start()
	default:
		if _, err := exec.LookPath("termux-open"); err == nil {
			return exec.Command("termux-open", dir).Start()
		}
		return exec.Command("xdg-open", dir).Start()
	}
}

func openTarget(target string) error {
	isURL := strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://")
	switch runtime.GOOS {
	case "windows":
		if isURL {
			if err := exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", target).Start(); err == nil {
				return nil
			}
		}
		return exec.Command("cmd", "/c", "start", "", target).Start()
	case "darwin":
		return exec.Command("open", target).Start()
	default:
		if isURL {
			if _, err := exec.LookPath("termux-open-url"); err == nil {
				return exec.Command("termux-open-url", target).Start()
			}
			if _, err := exec.LookPath("wslview"); err == nil {
				return exec.Command("wslview", target).Start()
			}
			if _, err := exec.LookPath("rundll32.exe"); err == nil {
				return exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", target).Start()
			}
		}
		if _, err := exec.LookPath("termux-open"); err == nil {
			return exec.Command("termux-open", target).Start()
		}
		return exec.Command("xdg-open", target).Start()
	}
}

func friendlyStageLabel(stage string) string {
	switch strings.ToLower(strings.TrimSpace(stage)) {
	case "meta":
		return "Leyendo info..."
	case "unlock":
		return "Desbloqueando (0c)..."
	case "sections":
		return "Bajando secciones..."
	case "img", "images":
		return "Procesando imagenes..."
	case "pdf":
		return "Generando PDF..."
	default:
		return stage
	}
}

func (m Model) sortedActiveStages() string {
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
