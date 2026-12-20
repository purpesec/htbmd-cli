package tui

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/purpesec/htbmd-cli/internal/config"
	"github.com/purpesec/htbmd-cli/internal/labs"
)

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = max(1, msg.Width)
		m.height = max(1, msg.Height)
		m.lastClickIdx = -1
		resize := func(field *textinput.Model, width int) {
			field.Width = max(1, width)
			field.SetCursor(field.Position())
		}
		resize(&m.searchInput, m.browserListWidth()-5)
		resize(&m.pathSearch, m.width-7)
		resize(&m.cfgInput, min(m.width, 92)-7)
		resize(&m.labsSearch, m.labsMachinesListWidth()-4)
		resize(&m.wuSearch, m.width-10)
		resize(&m.wuInput, m.width-10)
		if m.screen == viewLabsAutomation {
			m.updateAutomationContent()
		}
		if m.statsReady {
			m.resizeStats(m.width, m.height)
		}
		m.clampBrowserScroll()
		m.clampPathScroll()
		m.clampLabsScroll()
		m.wuScroll = visibleOffset(m.wuScroll, m.wuCursor, m.labsListHeight())
		m.dlScroll = min(m.dlScroll, max(0, len(m.dlRows)-downloadRows(m.height)))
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
		return m.applyPaths(msg)
	case statsLoadedMsg:
		return m.applyStats(msg)
	case loginEventMsg:
		return m.applyLogin(msg)
	case dlTickMsg:
		if m.screen == viewDownload && m.dlRunning {
			return m, dlTickCmd()
		}
		return m, nil

	case dlEventMsg:
		return m.applyDownload(msg)
	case tea.MouseMsg:
		if m.tooSmall() {
			return m, nil
		}
		return m.handleMouse(msg)

	case tea.KeyMsg:
		if m.tooSmall() && msg.Type != tea.KeyCtrlC && msg.Type != tea.KeyEsc {
			return m, nil
		}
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
