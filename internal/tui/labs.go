package tui

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/labs"
)

type labsModel struct {
	labsSession     uint64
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
}

type labsMachinesLoadedMsg struct {
	session    uint64
	machines   []labs.Machine
	activeOnly bool
	err        error
}

type machineIntelLoadedMsg struct {
	session uint64
	key     string
	intel   labs.MachineStudyIntel
}

func machineIntelKey(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

func (m Model) intelForMachine(mc labs.Machine) (labs.MachineStudyIntel, bool) {
	if intel, ok := m.machineIntel[machineIntelKey(mc.Name)]; ok {
		return intel, true
	}
	return labs.DefaultMachineStudyIntel(mc)
}

func (m *Model) ensureMachineIntelCmd(mc labs.Machine) tea.Cmd {
	key := machineIntelKey(mc.Name)
	if key == "" || mc.IsStartingPoint {
		return nil
	}
	if _, ok := m.machineIntel[key]; ok {
		return nil
	}
	if m.machineIntelBusy[key] || strings.TrimSpace(m.settings.LabsToken) == "" {
		return nil
	}
	if m.machineIntelBusy == nil {
		m.machineIntelBusy = make(map[string]bool)
	}
	m.machineIntelBusy[key] = true
	token := m.settings.LabsToken
	session := m.labsSession
	return func() tea.Msg {
		client, err := labs.NewClient(token)
		if err != nil {
			return machineIntelLoadedMsg{session: session, key: key, intel: labs.MachineStudyIntel{MachineName: mc.Name, Source: "none"}}
		}
		intel, _ := labs.FetchMachineStudyIntel(client, mc)
		return machineIntelLoadedMsg{session: session, key: key, intel: intel}
	}
}

func (m *Model) ensureCurrentMachineIntelCmd() tea.Cmd {
	if m.labsCursor < 0 || m.labsCursor >= len(m.labsFiltered) {
		return nil
	}
	return m.ensureMachineIntelCmd(m.labsFiltered[m.labsCursor])
}

func (m *Model) applyMachineIntel(msg machineIntelLoadedMsg) {
	if msg.session != m.labsSession {
		return
	}
	delete(m.machineIntelBusy, msg.key)
	if m.machineIntel == nil {
		m.machineIntel = make(map[string]labs.MachineStudyIntel)
	}
	m.machineIntel[msg.key] = msg.intel
	if m.screen == viewLabsAutomation && machineIntelKey(m.automation.machine.Name) == msg.key {
		m.updateAutomationContent()
	}
}

func (m Model) academyModuleStatusBadgePair(modID int) (plain, styled string) {
	for _, mod := range m.allModules {
		if mod.ID == modID {
			if m.localMap[mod.Slug].Any() {
				return "[LOCAL]", stGreen.Render("[LOCAL]")
			}
			if mod.Progress > 0 {
				lbl := fmt.Sprintf("[%d%%]", mod.Progress)
				return lbl, stCyan.Render(lbl)
			}
			if academy.IsAvailable(mod) {
				return "[FREE]", stYellow.Render("[FREE]")
			}
			if mod.CostCubes != nil && *mod.CostCubes > 0 {
				lbl := fmt.Sprintf("[%dc]", *mod.CostCubes)
				return lbl, stDim.Render(lbl)
			}
			return "", ""
		}
	}
	return "", ""
}

func (m Model) academyModuleStatusBadge(modID int) string {
	_, styled := m.academyModuleStatusBadgePair(modID)
	return styled
}

func (m Model) jumpToAcademyModules(mc labs.Machine) (tea.Model, tea.Cmd) {
	intel, ok := m.intelForMachine(mc)
	if !ok || len(intel.Modules) == 0 {
		msg := fmt.Sprintf("[!] Sin módulos de Academy listados para %s (las máquinas activas ocultan spoilers).", mc.Name)
		m.labsNotice = msg
		if m.screen == viewLabsAutomation {
			m.automation.enumNotice = msg
			m.updateAutomationContent()
		}
		return m, nil
	}

	wantIDs := make(map[int]bool, len(intel.Modules))
	var idLabels []string
	for _, ref := range intel.Modules {
		wantIDs[ref.ID] = true
		idLabels = append(idLabels, "#"+strconv.Itoa(ref.ID))
	}

	// Clear Academy filters so every recommended module is visible and pre-selected.
	m.activeArea = "ALL"
	m.activeDiff = ""
	m.statusFilter = ""
	m.searchActive = false
	m.searchInput.Blur()
	m.searchInput.SetValue("")
	m.selectedIDs = make(map[string]bool)

	firstID := intel.Modules[0].ID
	for _, mod := range m.allModules {
		if wantIDs[mod.ID] && (!m.usedAuth || academy.IsAvailable(mod)) {
			m.selectedIDs[moduleKey(mod)] = true
		}
	}
	m.rebuildRows()
	for i, row := range m.rows {
		if !row.isHeader && (row.mod.ID == firstID || wantIDs[row.mod.ID]) {
			m.cursor = i
			m.clampBrowserScroll()
			break
		}
	}
	if m.screen == viewLabsAutomation || m.screen == viewLabsMachines {
		m.returnScreen = m.screen
	}
	m.statusMsg = fmt.Sprintf("[+] Módulos recomendados para %s (%s) — [Enter] descargar · [Esc] volver a %s", mc.Name, strings.Join(idLabels, ", "), mc.Name)
	return m.openCatalogue(viewBrowser, false)
}

type labsWorkspaceMsg struct {
	machineName string
	res         labs.WorkspaceResult
	err         error
}

func (m Model) labsRootDir() string {
	return labs.DefaultLabsRoot(m.settings.OutputDir)
}

func (m Model) createWorkspaceCmd(mc labs.Machine) tea.Cmd {
	token := m.settings.LabsToken
	labsRoot := m.labsRootDir()
	return func() tea.Msg {
		var client *http.Client
		if strings.TrimSpace(token) != "" {
			if c, err := labs.NewClient(token); err == nil {
				client = c
			}
		}
		res, err := labs.CreateMachineWorkspace(client, labsRoot, mc)
		return labsWorkspaceMsg{machineName: mc.Name, res: res, err: err}
	}
}

func (m Model) triggerLabsWorkspace(mc labs.Machine) (tea.Model, tea.Cmd) {
	if m.labsWorking {
		return m, nil
	}
	m.labsWorking = true
	vpnKind := labs.MachineVPNProduct(mc)
	m.labsNotice = fmt.Sprintf("[*] Preparando workspace + descargando VPN (%s) para %s...", vpnKind, mc.Name)
	return m, m.createWorkspaceCmd(mc)
}

func (m Model) loadLabsActiveCmd() tea.Cmd {
	token := m.settings.LabsToken
	session := m.labsSession
	return func() tea.Msg {
		client, err := labs.NewClient(token)
		if err != nil {
			return labsMachinesLoadedMsg{session: session, activeOnly: true, err: err}
		}
		list, err := labs.FetchActiveMachines(client)
		return labsMachinesLoadedMsg{session: session, machines: list, activeOnly: true, err: err}
	}
}

func (m Model) loadLabsMachinesCmd() tea.Cmd {
	token := m.settings.LabsToken
	session := m.labsSession
	return func() tea.Msg {
		client, err := labs.NewClient(token)
		if err != nil {
			return labsMachinesLoadedMsg{session: session, err: err}
		}
		list, err := labs.FetchMachines(client)
		return labsMachinesLoadedMsg{session: session, machines: list, err: err}
	}
}

// switchLabsTab switches cleanly between [1] Maquinas, [2] Writeups, and [3] Progreso Labs.
func (m Model) switchLabsTab(tab int) (tea.Model, tea.Cmd) {
	m.cancelAutomationWork()
	m.labsSearchActive = false
	m.labsSearch.Blur()
	m.wuSearchActive = false
	m.wuSearch.Blur()
	m.wuEditingStep = 0
	m.wuInput.Blur()
	m.labsNotice = ""

	switch tab {
	case 1: // Maquinas
		if strings.TrimSpace(m.settings.LabsToken) == "" {
			m.homeNotice = "[!] Inicia sesion primero ([1] Login HTB SSO) o configura tu HTB Labs Token en [4] Config."
			m.screen = viewHome
			return m, nil
		}
		m.screen = viewLabsMachines
		m.rebuildLabsMachines()
		if len(m.labsMachines) == 0 {
			m.labsLoading = true
			m.labsBgSyncing = true
			return m, tea.Batch(m.loadLabsActiveCmd(), m.loadLabsMachinesCmd())
		}
		if !m.labsSyncedOnce && !m.labsBgSyncing {
			m.labsBgSyncing = true
			return m, m.loadLabsMachinesCmd()
		}
		return m, nil

	case 2: // Writeups
		m.screen = viewLabsWriteups
		m.writeups = labs.LoadWriteups()
		m.rebuildWriteupsList()
		if len(m.labsMachines) == 0 && strings.TrimSpace(m.settings.LabsToken) != "" && !m.labsBgSyncing {
			m.labsBgSyncing = true
			return m, tea.Batch(m.loadLabsActiveCmd(), m.loadLabsMachinesCmd())
		}
		if !m.labsSyncedOnce && strings.TrimSpace(m.settings.LabsToken) != "" && !m.labsBgSyncing {
			m.labsBgSyncing = true
			return m, m.loadLabsMachinesCmd()
		}
		return m, nil

	case 3: // Progreso Labs
		if strings.TrimSpace(m.settings.LabsToken) == "" {
			m.homeNotice = "[!] Inicia sesion primero ([1] Login HTB SSO) para ver tu progreso de HTB Labs."
			m.screen = viewHome
			return m, nil
		}
		m.returnScreen = viewHome
		return m.startStats("labs")
	}
	return m, nil
}

// detectLabsNavClick maps X coordinates on Y=0 ("[ HTB LABS ] [1] Maquinas [2] Writeups [3] Progreso") to tab 1..3.
func detectLabsNavClick(x int) int {
	switch {
	case x >= 13 && x <= 26:
		return 1
	case x >= 28 && x <= 41:
		return 2
	case x >= 43 && x <= 57:
		return 3
	default:
		return 0
	}
}

func (m Model) matchesLabsNonScopeFilters(mc labs.Machine, q string) bool {
	if m.labsDiff != "" && !strings.EqualFold(mc.Difficulty, m.labsDiff) {
		return false
	}
	if m.labsOS != "" {
		osLow := strings.ToLower(mc.OS)
		if m.labsOS == "Other" {
			if osLow == "linux" || osLow == "windows" {
				return false
			}
		} else if !strings.EqualFold(mc.OS, m.labsOS) {
			return false
		}
	}
	wu, hasWU := labs.ResolveMachineWriteup(mc, m.creatorCatalog, m.writeups)
	switch m.labsFilter {
	case "pwned":
		if !mc.UserOwned && !mc.RootOwned {
			return false
		}
	case "pending":
		if mc.RootOwned {
			return false
		}
	case "writeup":
		if !hasWU || !wu.HasLinks() {
			return false
		}
	}
	if q != "" {
		tagsJoin := ""
		if hasWU {
			tagsJoin = strings.ToLower(strings.Join(wu.Tags, " "))
		}
		spLabel := ""
		if mc.IsStartingPoint {
			spLabel = "starting point " + strings.ToLower(mc.Tier)
		}
		if !strings.Contains(strings.ToLower(mc.Name), q) &&
			!strings.Contains(strings.ToLower(mc.OS), q) &&
			!strings.Contains(strings.ToLower(mc.Difficulty), q) &&
			!strings.Contains(spLabel, q) &&
			!strings.Contains(tagsJoin, q) {
			return false
		}
	}
	return true
}

func (m *Model) rebuildLabsMachines() {
	q := strings.ToLower(strings.TrimSpace(m.labsSearch.Value()))
	out := make([]labs.Machine, 0, len(m.labsMachines))
	for _, mc := range m.labsMachines {
		switch m.labsScope {
		case "sp":
			if !mc.IsStartingPoint {
				continue
			}
		case "active":
			if mc.IsStartingPoint || mc.Retired {
				continue
			}
		case "retired":
			if mc.IsStartingPoint || !mc.Retired {
				continue
			}
		}
		if !m.matchesLabsNonScopeFilters(mc, q) {
			continue
		}
		out = append(out, mc)
	}
	m.labsFiltered = out
	if m.labsCursor >= len(m.labsFiltered) {
		m.labsCursor = max(0, len(m.labsFiltered)-1)
	}
	m.clampLabsScroll()
}

func (m *Model) clampLabsScroll() {
	vh := max(6, m.height-11)
	if m.labsCursor < m.labsScroll {
		m.labsScroll = m.labsCursor
	}
	if m.labsCursor >= m.labsScroll+vh {
		m.labsScroll = m.labsCursor - vh + 1
	}
	if m.labsScroll < 0 {
		m.labsScroll = 0
	}
}

func (m Model) updateLabsMachinesKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.wuEditingStep != 0 {
		return m.updateWriteupEditorKey(msg)
	}
	if m.labsSearchActive {
		switch strings.ToLower(msg.String()) {
		case "ctrl+c":
			return m, tea.Quit
		case "esc":
			if m.labsSearch.Value() != "" {
				m.labsSearch.SetValue("")
				m.labsCursor = 0
				m.rebuildLabsMachines()
			}
			m.labsSearchActive = false
			m.labsSearch.Blur()
			return m, nil
		case "enter":
			m.labsSearchActive = false
			m.labsSearch.Blur()
			return m, nil
		case "up":
			if m.labsCursor > 0 {
				m.labsCursor--
				m.clampLabsScroll()
			}
			return m, nil
		case "down":
			if m.labsCursor < len(m.labsFiltered)-1 {
				m.labsCursor++
				m.clampLabsScroll()
			}
			return m, nil
		}
		prev := m.labsSearch.Value()
		var cmd tea.Cmd
		m.labsSearch, cmd = m.labsSearch.Update(msg)
		if m.labsSearch.Value() != prev {
			m.labsCursor = 0
			m.rebuildLabsMachines()
		}
		return m, cmd
	}

	switch strings.ToLower(msg.String()) {
	case "ctrl+c":
		return m, tea.Quit
	case "esc", "q":
		if m.labsSearch.Value() != "" {
			m.labsSearch.SetValue("")
			m.labsCursor = 0
			m.rebuildLabsMachines()
			return m, nil
		}
		m.screen = viewHome
		return m, nil
	case "1":
		return m.switchLabsTab(1)
	case "2":
		return m.switchLabsTab(2)
	case "3":
		return m.switchLabsTab(3)
	case "/":
		m.labsSearchActive = true
		m.labsSearch.Focus()
		return m, nil
	case "up", "k":
		if m.labsCursor > 0 {
			m.labsCursor--
			m.clampLabsScroll()
		}
		return m, m.ensureCurrentMachineIntelCmd()
	case "down", "j":
		if m.labsCursor < len(m.labsFiltered)-1 {
			m.labsCursor++
			m.clampLabsScroll()
		}
		return m, m.ensureCurrentMachineIntelCmd()
	case "pgup":
		m.labsCursor = max(0, m.labsCursor-max(6, m.height-11))
		m.clampLabsScroll()
		return m, m.ensureCurrentMachineIntelCmd()
	case "pgdown":
		m.labsCursor = min(max(0, len(m.labsFiltered)-1), m.labsCursor+max(6, m.height-11))
		m.clampLabsScroll()
		return m, m.ensureCurrentMachineIntelCmd()
	case "f1":
		m.labsScope = ""
		m.labsCursor = 0
		m.rebuildLabsMachines()
		return m, m.ensureCurrentMachineIntelCmd()
	case "f2":
		m.labsScope = "sp"
		m.labsCursor = 0
		m.rebuildLabsMachines()
		return m, m.ensureCurrentMachineIntelCmd()
	case "f3":
		m.labsScope = "active"
		m.labsCursor = 0
		m.rebuildLabsMachines()
		return m, m.ensureCurrentMachineIntelCmd()
	case "f4":
		m.labsScope = "retired"
		m.labsCursor = 0
		m.rebuildLabsMachines()
		return m, m.ensureCurrentMachineIntelCmd()
	case "t":
		switch m.labsScope {
		case "":
			m.labsScope = "sp"
		case "sp":
			m.labsScope = "active"
		case "active":
			m.labsScope = "retired"
		default:
			m.labsScope = ""
		}
		m.labsCursor = 0
		m.rebuildLabsMachines()
		return m, m.ensureCurrentMachineIntelCmd()
	case "d":
		switch m.labsDiff {
		case "":
			m.labsDiff = "Very Easy"
		case "Very Easy":
			m.labsDiff = "Easy"
		case "Easy":
			m.labsDiff = "Medium"
		case "Medium":
			m.labsDiff = "Hard"
		case "Hard":
			m.labsDiff = "Insane"
		default:
			m.labsDiff = ""
		}
		m.labsCursor = 0
		m.rebuildLabsMachines()
		return m, nil
	case "s":
		switch m.labsOS {
		case "":
			m.labsOS = "Linux"
		case "Linux":
			m.labsOS = "Windows"
		case "Windows":
			m.labsOS = "Other"
		default:
			m.labsOS = ""
		}
		m.labsCursor = 0
		m.rebuildLabsMachines()
		return m, nil
	case "f":
		switch m.labsFilter {
		case "":
			m.labsFilter = "pwned"
		case "pwned":
			m.labsFilter = "pending"
		case "pending":
			m.labsFilter = "writeup"
		default:
			m.labsFilter = ""
		}
		m.labsCursor = 0
		m.rebuildLabsMachines()
		return m, nil
	case "r":
		m.labsBgSyncing = true
		m.labsNotice = "[*] Actualizando lista de maquinas HTB Labs..."
		return m, m.loadLabsMachinesCmd()
	case "enter":
		if m.labsCursor >= 0 && m.labsCursor < len(m.labsFiltered) {
			return m.openLabsAutomation(m.labsFiltered[m.labsCursor])
		}
		return m, nil
	case "m":
		if m.labsCursor >= 0 && m.labsCursor < len(m.labsFiltered) {
			return m.jumpToAcademyModules(m.labsFiltered[m.labsCursor])
		}
		return m, nil
	case "l":
		if m.labsCursor >= 0 && m.labsCursor < len(m.labsFiltered) {
			m.beginWriteupEdit(m.labsFiltered[m.labsCursor])
		}
		return m, nil
	case "b":
		if m.labsCursor >= 0 && m.labsCursor < len(m.labsFiltered) {
			mc := m.labsFiltered[m.labsCursor]
			wu, _ := labs.ResolveMachineWriteup(mc, m.creatorCatalog, m.writeups)
			return m, m.openWriteupCmd(mc.ID, mc.Name, wu)
		}
		return m, nil
	case "y":
		if m.labsCursor >= 0 && m.labsCursor < len(m.labsFiltered) {
			mc := m.labsFiltered[m.labsCursor]
			if wu, ok := labs.ResolveMachineWriteup(mc, m.creatorCatalog, m.writeups); ok && wu.YouTubeURL != "" {
				u := wu.YouTubeURL
				m.labsNotice = "[+] Abriendo YouTube: " + u
				return m, func() tea.Msg {
					if err := openTarget(u); err != nil {
						return officialWriteupOpenedMsg{machineName: mc.Name, url: u, err: err}
					}
					return nil
				}
			} else {
				m.labsNotice = "[!] Sin video de YouTube publicado aun. Pulsa [l] para añadir uno propio."
			}
		}
		return m, nil
	case "w":
		if m.labsCursor >= 0 && m.labsCursor < len(m.labsFiltered) {
			mc := m.labsFiltered[m.labsCursor]
			u := "https://app.hackthebox.com/machines/" + strings.ReplaceAll(mc.Name, " ", "%20")
			m.labsNotice = "[+] Abriendo en HTB Labs: " + u
			return m, func() tea.Msg {
				if err := openTarget(u); err != nil {
					return officialWriteupOpenedMsg{machineName: mc.Name, url: u, err: err}
				}
				return nil
			}
		}
		return m, nil
	case "e":
		return m.exportPortfolioNow()
	}
	return m, nil
}
