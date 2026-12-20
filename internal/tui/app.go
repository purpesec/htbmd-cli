package tui

import (
	"context"
	"strings"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/auth"
	"github.com/purpesec/htbmd-cli/internal/config"
	"github.com/purpesec/htbmd-cli/internal/labs"
	"github.com/purpesec/htbmd-cli/internal/markdown"
)

var appVersion = "dev"

// SetAppVersion injects the build version so the TUI can check npm for updates.
func SetAppVersion(v string) {
	if strings.TrimSpace(v) != "" {
		appVersion = strings.TrimSpace(v)
	}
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

	sessionID uint64
	// Loading spinner
	spin spinner.Model

	homeModel
	browserModel
	pathsModel
	dashboardModel
	settingsModel
	downloadModel
	labsModel
	writeupsModel
}

// Run starts the fullscreen interactive Bubble Tea TUI.
func Run(settings config.Settings, startConfig bool, forcePublic bool) error {
	m := newModel(settings, startConfig, forcePublic)
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
	_, err := p.Run()
	return err
}

func searchField(placeholder string) textinput.Model {
	field := textinput.New()
	field.Prompt = "/ "
	field.PromptStyle = stHTB
	field.TextStyle = stBold
	field.Placeholder = placeholder
	field.PlaceholderStyle = stDim
	return field
}

func editorField(limit int) textinput.Model {
	field := textinput.New()
	field.Prompt = "> "
	field.PromptStyle = stHTB
	field.TextStyle = stBold
	field.CharLimit = limit
	return field
}

func newModel(settings config.Settings, startConfig bool, forcePublic bool) Model {
	sp := spinner.New()
	sp.Spinner = spinner.Line
	sp.Style = stHTB

	initialScreen := viewHome
	homeCur := 1 // Default to [2] HTB Academy when already signed in
	homeNotice := ""
	if startConfig {
		initialScreen = viewConfig
	} else if settings.Cookies == "" && !forcePublic {
		homeCur = 0 // Highlight [1] Iniciar sesion HTB (SSO) on first run
		homeNotice = "Acceso: [1] navegador o [4] credenciales"
	}

	bName, _, browserErr := auth.LoginBrowser()
	if browserErr != nil && homeNotice != "" {
		homeNotice = "Pulsa [1] para configurar el acceso."
	}
	m := Model{
		writeupsModel: writeupsModel{
			writeups: labs.LoadWriteups(),
			wuSearch: searchField("buscar writeup por maquina, SO, nivel o tag..."),
			wuInput:  editorField(1024),
		},
		labsModel: labsModel{
			hostEnv:           labs.DetectHostEnv,
			needsSudo:         labs.NeedsSudoPrompt,
			hasActiveTunnel:   labs.HasMatchingActiveTunnel,
			vpnStarter:        labs.EnsureBackgroundVPN,
			vpnStopper:        labs.StopBackgroundVPN,
			ipResolver:        labs.ResolveOrSpawnMachineIP,
			enumRunner:        labs.RunEnumeration,
			exploitSearcher:   labs.SearchExploits,
			autoStartPipeline: true,
			labsSearch:        searchField("buscar maquina, SO, dificultad o tag..."),
			creatorCatalog:    labs.LoadCreatorCatalog(),
			machineIntel:      make(map[string]labs.MachineStudyIntel),
			machineIntelBusy:  make(map[string]bool),
		},
		downloadModel: downloadModel{
			dlActiveStages: make(map[string]string),
		},
		settingsModel: settingsModel{
			cfgInput:    editorField(8192),
			browserName: bName,
			browserErr:  browserErr,
		},
		dashboardModel: dashboardModel{
			statsContext: "academy",
			statsMode:    "academy",
		},
		pathsModel: pathsModel{
			pathSearch: searchField("filtrar CJCA, CDSA, CPTS, AI..."),
		},
		browserModel: browserModel{
			cacheWriter:   &catalogueWriter{},
			localSnapshot: newDownloadSnapshot(settings.OutputDir),
			selectedIDs:   make(map[string]bool),
			activeArea:    "ALL",
			grouped:       true,
			searchInput:   searchField("buscar modulo por nombre, slug o ID..."),
			lastClickIdx:  -1,
		},
		homeModel: homeModel{
			homeCursor: homeCur,
			homeNotice: homeNotice,
		},
		width:         110,
		height:        32,
		screen:        initialScreen,
		returnScreen:  viewHome,
		loadingTarget: viewBrowser,
		settings:      settings,
		forcePublic:   forcePublic,
		pdfEngine:     markdown.DetectPDFEngine(),
		spin:          sp,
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
		scanDownloads(m.scanID, m.localSnapshot),
	}
	if m.bgSyncing {
		cmds = append(cmds, m.loadCatalogueCmd())
	}
	return tea.Batch(cmds...)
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
