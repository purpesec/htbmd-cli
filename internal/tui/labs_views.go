package tui

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/config"
	"github.com/purpesec/htbmd-cli/internal/labs"
)

type officialWriteupOpenedMsg struct {
	machineName string
	url         string
	openedPDF   bool
	fallback    bool
	err         error
}

func (m *Model) openWriteupCmd(machineID int, machineName string, wu labs.WriteupEntry) tea.Cmd {
	targetURL := strings.TrimSpace(wu.BlogURL)
	if targetURL == "" {
		msg := "[!] Esta maquina no tiene writeup oficial aun (maquina activa). Pulsa [l] para añadir uno propio."
		m.labsNotice = msg
		if m.screen == viewLabsAutomation {
			m.automation.enumNotice = msg
			m.updateAutomationContent()
		}
		return nil
	}
	if !wu.OfficialHTB {
		m.labsNotice = "[*] Abriendo Writeup: " + targetURL
		if m.screen == viewLabsAutomation {
			m.automation.enumNotice = m.labsNotice
			m.updateAutomationContent()
		}
		return func() tea.Msg {
			err := openTarget(targetURL)
			return officialWriteupOpenedMsg{machineName: machineName, url: targetURL, err: err}
		}
	}
	msg := "[*] Abriendo Writeup oficial HTB de " + machineName + "..."
	m.labsNotice = msg
	if m.screen == viewLabsAutomation {
		m.automation.enumNotice = msg
		m.updateAutomationContent()
	}
	token := strings.TrimSpace(m.settings.LabsToken)
	return func() tea.Msg {
		var pdfErr error
		if machineID > 0 && token != "" {
			if client, cerr := labs.NewClient(token); cerr == nil {
				var pdfURL string
				pdfURL, pdfErr = labs.FetchOfficialWriteupPDFURL(client, machineID)
				if pdfErr == nil && pdfURL != "" {
					err := openTarget(pdfURL)
					return officialWriteupOpenedMsg{
						machineName: machineName,
						url:         targetURL,
						openedPDF:   err == nil,
						err:         err,
					}
				}
			}
		}
		err := openTarget(targetURL)
		return officialWriteupOpenedMsg{
			machineName: machineName,
			url:         targetURL,
			fallback:    errors.Is(pdfErr, labs.ErrOfficialWriteupVIPRequired),
			err:         err,
		}
	}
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

func (m *Model) rebuildWriteupsList() {
	all := labs.CombinedWriteupEntries(m.creatorCatalog, m.writeups, m.labsMachines)
	q := strings.ToLower(strings.TrimSpace(m.wuSearch.Value()))
	if q == "" {
		m.wuList = all
	} else {
		filtered := make([]labs.WriteupEntry, 0, len(all))
		for _, e := range all {
			tagsJoin := strings.ToLower(strings.Join(e.Tags, " "))
			kind := ""
			if e.OfficialHTB {
				kind = "htb oficial"
			}
			if e.IsStartingPoint {
				kind += " starting point"
			}
			if strings.Contains(strings.ToLower(e.MachineName), q) ||
				strings.Contains(strings.ToLower(e.OS), q) ||
				strings.Contains(strings.ToLower(e.Difficulty), q) ||
				strings.Contains(tagsJoin, q) ||
				strings.Contains(kind, q) {
				filtered = append(filtered, e)
			}
		}
		m.wuList = filtered
	}
	if m.wuCursor >= len(m.wuList) {
		m.wuCursor = max(0, len(m.wuList)-1)
	}
	vh := max(6, m.height-11)
	if m.wuCursor < m.wuScroll {
		m.wuScroll = m.wuCursor
	}
	if m.wuCursor >= m.wuScroll+vh {
		m.wuScroll = m.wuCursor - vh + 1
	}
	if m.wuScroll < 0 {
		m.wuScroll = 0
	}
}

func (m *Model) beginWriteupEdit(mc labs.Machine) {
	key := labs.WriteupKey(mc.ID)
	cur, ok := m.writeups[key]
	if !ok {
		cur = labs.WriteupEntry{
			MachineID:   mc.ID,
			MachineName: mc.Name,
			OS:          mc.OS,
			Difficulty:  mc.Difficulty,
			Retired:     mc.Retired,
		}
	} else {
		if cur.MachineName == "" {
			cur.MachineName = mc.Name
		}
		if cur.OS == "" {
			cur.OS = mc.OS
		}
		if cur.Difficulty == "" {
			cur.Difficulty = mc.Difficulty
		}
	}
	m.wuDraft = cur
	m.wuEditingStep = 1 // 1 = Blog URL, 2 = YouTube URL, 3 = Tags
	m.wuInput.SetValue(cur.BlogURL)
	m.wuInput.Placeholder = "https://tu-blog.com/writeups/" + strings.ToLower(mc.Name) + " (o vacio)"
	m.wuInput.Focus()
	m.labsNotice = ""
}

func (m Model) updateWriteupEditorKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch strings.ToLower(msg.String()) {
	case "ctrl+c":
		return m, tea.Quit
	case "esc":
		m.wuEditingStep = 0
		m.wuInput.Blur()
		m.labsNotice = "[*] Edicion cancelada."
		return m, nil
	case "enter":
		val := strings.TrimSpace(m.wuInput.Value())
		switch m.wuEditingStep {
		case 1:
			m.wuDraft.BlogURL = val
			m.wuEditingStep = 2
			m.wuInput.SetValue(m.wuDraft.YouTubeURL)
			m.wuInput.Placeholder = "https://youtube.com/watch?v=... (o vacio)"
			m.wuInput.Focus()
			return m, nil
		case 2:
			m.wuDraft.YouTubeURL = val
			m.wuEditingStep = 3
			m.wuInput.SetValue(strings.Join(m.wuDraft.Tags, ", "))
			m.wuInput.Placeholder = "Ej: Kerberoasting, ADCS, SQLi, PrivEsc (separado por comas)"
			m.wuInput.Focus()
			return m, nil
		case 3:
			m.wuDraft.Tags = labs.ParseTags(val)
			m.wuDraft.UpdatedAt = time.Now().Format("2006-01-02")
			updated, err := labs.UpdateWriteup(m.wuDraft)
			if err != nil {
				m.labsNotice = "[!] Error guardando writeups.json: " + err.Error()
				return m, nil
			}
			m.writeups = updated
			if m.wuDraft.HasLinks() {
				m.labsNotice = fmt.Sprintf("[+] Enlaces guardados para %s!", m.wuDraft.MachineName)
			} else {
				m.labsNotice = fmt.Sprintf("[*] Enlaces eliminados para %s.", m.wuDraft.MachineName)
			}
			m.wuEditingStep = 0
			m.wuInput.Blur()
			m.rebuildLabsMachines()
			m.rebuildWriteupsList()
			return m, nil
		}
	}
	var cmd tea.Cmd
	m.wuInput, cmd = m.wuInput.Update(msg)
	return m, cmd
}

func (m Model) exportPortfolioNow() (tea.Model, tea.Cmd) {
	p, err := labs.ExportPortfolioMarkdown(m.writeups, m.settings.OutputDir)
	if err != nil {
		m.labsNotice = "[!] Error exportando PORTFOLIO.md: " + err.Error()
		return m, nil
	}
	m.labsNotice = "[+] Exportado: " + config.ShortenHome(p) + "  (pulsa [o] para abrir carpeta)"
	return m, nil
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

func (m Model) updateLabsWriteupsKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.wuEditingStep != 0 {
		return m.updateWriteupEditorKey(msg)
	}
	if m.wuSearchActive {
		switch strings.ToLower(msg.String()) {
		case "ctrl+c":
			return m, tea.Quit
		case "esc":
			if m.wuSearch.Value() != "" {
				m.wuSearch.SetValue("")
				m.wuCursor = 0
				m.rebuildWriteupsList()
			}
			m.wuSearchActive = false
			m.wuSearch.Blur()
			return m, nil
		case "enter":
			m.wuSearchActive = false
			m.wuSearch.Blur()
			return m, nil
		case "up":
			if m.wuCursor > 0 {
				m.wuCursor--
				m.rebuildWriteupsList()
			}
			return m, nil
		case "down":
			if m.wuCursor < len(m.wuList)-1 {
				m.wuCursor++
				m.rebuildWriteupsList()
			}
			return m, nil
		}
		prev := m.wuSearch.Value()
		var cmd tea.Cmd
		m.wuSearch, cmd = m.wuSearch.Update(msg)
		if m.wuSearch.Value() != prev {
			m.wuCursor = 0
			m.rebuildWriteupsList()
		}
		return m, cmd
	}

	switch strings.ToLower(msg.String()) {
	case "ctrl+c":
		return m, tea.Quit
	case "esc", "q":
		if m.wuSearch.Value() != "" {
			m.wuSearch.SetValue("")
			m.wuCursor = 0
			m.rebuildWriteupsList()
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
		m.wuSearchActive = true
		m.wuSearch.Focus()
		return m, nil
	case "up", "k":
		if m.wuCursor > 0 {
			m.wuCursor--
			m.rebuildWriteupsList()
		}
		return m, nil
	case "down", "j":
		if m.wuCursor < len(m.wuList)-1 {
			m.wuCursor++
			m.rebuildWriteupsList()
		}
		return m, nil
	case "pgup":
		m.wuCursor = max(0, m.wuCursor-max(6, m.height-11))
		m.rebuildWriteupsList()
		return m, nil
	case "pgdown":
		m.wuCursor = min(max(0, len(m.wuList)-1), m.wuCursor+max(6, m.height-11))
		m.rebuildWriteupsList()
		return m, nil
	case "l", "enter":
		if m.wuCursor >= 0 && m.wuCursor < len(m.wuList) {
			e := m.wuList[m.wuCursor]
			m.beginWriteupEdit(labs.Machine{
				ID:         e.MachineID,
				Name:       e.MachineName,
				OS:         e.OS,
				Difficulty: e.Difficulty,
				Retired:    e.Retired,
			})
		}
		return m, nil
	case "b":
		if m.wuCursor >= 0 && m.wuCursor < len(m.wuList) {
			e := m.wuList[m.wuCursor]
			return m, m.openWriteupCmd(e.MachineID, e.MachineName, e)
		}
		return m, nil
	case "y":
		if m.wuCursor >= 0 && m.wuCursor < len(m.wuList) {
			e := m.wuList[m.wuCursor]
			if u := e.YouTubeURL; u != "" {
				m.labsNotice = "[+] Abriendo YouTube: " + u
				return m, func() tea.Msg {
					if err := openTarget(u); err != nil {
						return officialWriteupOpenedMsg{machineName: e.MachineName, url: u, err: err}
					}
					return nil
				}
			} else {
				m.labsNotice = "[!] Esta maquina no tiene YouTube enlazado."
			}
		}
		return m, nil
	case "w":
		if m.wuCursor >= 0 && m.wuCursor < len(m.wuList) {
			e := m.wuList[m.wuCursor]
			u := "https://app.hackthebox.com/machines/" + strings.ReplaceAll(e.MachineName, " ", "%20")
			m.labsNotice = "[+] Abriendo en HTB: " + u
			return m, func() tea.Msg {
				if err := openTarget(u); err != nil {
					return officialWriteupOpenedMsg{machineName: e.MachineName, url: u, err: err}
				}
				return nil
			}
		}
		return m, nil
	case "x":
		if m.wuCursor >= 0 && m.wuCursor < len(m.wuList) {
			e := m.wuList[m.wuCursor]
			key := labs.WriteupKey(e.MachineID)
			if _, ok := m.writeups[key]; !ok {
				m.labsNotice = "[*] Writeup oficial HTB (no editable con [x]; usa [l] para reemplazarlo)."
				return m, nil
			}
			updated, err := labs.UpdateWriteup(labs.WriteupEntry{MachineID: e.MachineID})
			if err != nil {
				m.labsNotice = "[!] Error guardando writeups.json: " + err.Error()
				return m, nil
			}
			m.writeups = updated
			m.rebuildWriteupsList()
			m.rebuildLabsMachines()
			m.labsNotice = "[*] Enlace local eliminado de " + e.MachineName
		}
		return m, nil
	case "e":
		return m.exportPortfolioNow()
	case "o":
		p := filepath.Join(m.settings.OutputDir, "HTB-Labs-PORTFOLIO.md")
		m.labsNotice = "[+] Abriendo " + config.ShortenHome(p)
		return m, func() tea.Msg {
			_ = openTarget(p)
			return nil
		}
	}
	return m, nil
}

// renderLabsSubnav renders the unified [ HTB LABS ] [1] Maquinas | [2] Writeups | [3] Progreso bar.
func (m Model) renderLabsSubnav(active int, extra string) string {
	tab := func(idx int, label string) string {
		txt := fmt.Sprintf("[%d] %s", idx, label)
		if idx == active {
			return stTabOn.Render(txt)
		}
		return stTabOff.Render(" " + txt + " ")
	}
	return stCyan.Bold(true).Render("[ HTB LABS ]") + " " +
		tab(1, "Maquinas") + " " +
		tab(2, "Writeups") + " " +
		tab(3, "Progreso") + extra
}

func osShortTag(osName string) string {
	switch strings.ToLower(strings.TrimSpace(osName)) {
	case "linux":
		return "[LNX]"
	case "windows":
		return "[WIN]"
	case "openbsd", "freebsd":
		return "[BSD]"
	case "android":
		return "[AND]"
	default:
		return "[OTR]"
	}
}

func osStyledTag(osName string) string {
	tag := osShortTag(osName)
	switch tag {
	case "[LNX]":
		return stYellow.Render(tag)
	case "[WIN]":
		return stCyan.Render(tag)
	case "[BSD]":
		return stPurple.Render(tag)
	default:
		return stDim.Render(tag)
	}
}

func (m Model) renderWriteupEditorBox(w int) string {
	stepTitle := ""
	switch m.wuEditingStep {
	case 1:
		stepTitle = fmt.Sprintf("Paso 1/3 · URL de tu Writeup (Blog) para %s:", m.wuDraft.MachineName)
	case 2:
		stepTitle = fmt.Sprintf("Paso 2/3 · URL de tu video de YouTube para %s:", m.wuDraft.MachineName)
	case 3:
		stepTitle = fmt.Sprintf("Paso 3/3 · Tecnicas / Tags (separadas por coma) para %s:", m.wuDraft.MachineName)
	}
	content := strings.Join([]string{
		stHTB.Render(stepTitle),
		m.wuInput.View(),
		stDim.Render("[Enter] Siguiente / Guardar   [Esc] Cancelar"),
	}, "\n")
	return stBoxHTB.Width(w).Padding(0, 1).Render(content)
}

func (m Model) labsScopeCounts() (all, sp, active, retired int) {
	q := strings.ToLower(strings.TrimSpace(m.labsSearch.Value()))
	for _, mc := range m.labsMachines {
		if !m.matchesLabsNonScopeFilters(mc, q) {
			continue
		}
		all++
		switch {
		case mc.IsStartingPoint:
			sp++
		case mc.Retired:
			retired++
		default:
			active++
		}
	}
	return all, sp, active, retired
}

type labsCatTab struct {
	scope string
	label string
}

func (m Model) labsCategoryTabs() []labsCatTab {
	all, sp, active, retired := m.labsScopeCounts()
	return []labsCatTab{
		{"", fmt.Sprintf("F1:Todas (%d)", all)},
		{"sp", fmt.Sprintf("F2:Start-Pt (%d)", sp)},
		{"active", fmt.Sprintf("F3:Activas (%d)", active)},
		{"retired", fmt.Sprintf("F4:Retiradas (%d)", retired)},
	}
}

func (m Model) renderLabsCategoryBar(filterPills []string) string {
	tabs := m.labsCategoryTabs()
	var parts []string
	for _, t := range tabs {
		if m.labsScope == t.scope {
			parts = append(parts, stSubTabOn.Render(t.label))
		} else {
			parts = append(parts, stTabOff.Render(" "+t.label+" "))
		}
	}
	bar := strings.Join(parts, " ")
	if len(filterPills) > 0 {
		bar += "  " + stDim.Render("│") + " " + strings.Join(filterPills, " ")
	}
	return bar
}

func (m Model) detectLabsCatClick(x int) (string, bool) {
	tabs := m.labsCategoryTabs()
	pos := 0
	for _, t := range tabs {
		w := lipgloss.Width(t.label) + 2
		if x >= pos && x < pos+w {
			return t.scope, true
		}
		pos += w + 1
	}
	return "", false
}

func machineStateBadge(mc labs.Machine) (plain string, styled string) {
	if mc.IsStartingPoint {
		switch mc.TierNum {
		case 0:
			return "[T0 ]", stCyan.Bold(true).Render("[T0 ]")
		case 1:
			return "[T1 ]", stHTB.Render("[T1 ]")
		default:
			return "[T2 ]", stPurple.Render("[T2 ]")
		}
	}
	if mc.Retired {
		return "[RET]", stDim.Render("[RET]")
	}
	return "[ACT]", stGreen.Render("[ACT]")
}

func (m Model) renderLabsMachines() string {
	var pills []string
	if m.labsDiff != "" {
		pills = append(pills, difficultyStyled(m.labsDiff))
	}
	if m.labsOS != "" {
		pills = append(pills, stCyan.Render("["+m.labsOS+"]"))
	}
	switch m.labsFilter {
	case "pwned":
		pills = append(pills, stGreen.Render("[PWNED]"))
	case "pending":
		pills = append(pills, stYellow.Render("[PENDIENTES]"))
	case "writeup":
		pills = append(pills, stPurple.Render("[CON WRITEUP]"))
	}
	statusExtra := ""
	if m.labsWorking {
		statusExtra = "  " + stHTB.Render("["+m.spin.View()+" workspace+vpn]")
	} else if m.labsBgSyncing {
		statusExtra = "  " + stDim.Render("["+m.spin.View()+" sync]")
	}
	header := m.renderLabsSubnav(1, statusExtra)
	catBar := m.renderLabsCategoryBar(pills)

	if m.labsLoading {
		return header + "\n" + catBar + "\n\n  " + m.spin.View() + " Cargando Starting Point + maquinas HTB Labs..."
	}

	rightW := m.labsMachinesSidebarWidth()
	showSide := rightW > 0
	leftW := m.labsMachinesListWidth()

	vh := max(6, m.height-11)
	if m.wuEditingStep != 0 {
		vh = max(4, vh-5)
	}

	// Fixed row columns: ptr(2)+state(5)+sp(1)+os(5)+sp(1)+diff(6)+sp(1)+name(nameMax)+sp(1)+badges(16) = 38 + nameMax
	nameMax := max(14, leftW-40)

	var listLines []string
	end := min(len(m.labsFiltered), m.labsScroll+vh)
	for i := m.labsScroll; i < end; i++ {
		mc := m.labsFiltered[i]
		isCur := i == m.labsCursor
		stPlain, stStyled := machineStateBadge(mc)

		wu, hasWU := labs.ResolveMachineWriteup(mc, m.creatorCatalog, m.writeups)
		var bPlainParts []string
		var bStyledParts []string
		if mc.RootOwned {
			bPlainParts = append(bPlainParts, "[PWN]")
			bStyledParts = append(bStyledParts, stHTB.Render("[PWN]"))
		} else if mc.UserOwned {
			bPlainParts = append(bPlainParts, "[USR]")
			bStyledParts = append(bStyledParts, stYellow.Render("[USR]"))
		}
		if hasWU && wu.BlogURL != "" {
			if wu.OfficialHTB {
				bPlainParts = append(bPlainParts, "[HTB]")
				bStyledParts = append(bStyledParts, stCyan.Render("[HTB]"))
			} else {
				bPlainParts = append(bPlainParts, "[BLG]")
				bStyledParts = append(bStyledParts, stPurple.Render("[BLG]"))
			}
		}
		if hasWU && wu.YouTubeURL != "" {
			bPlainParts = append(bPlainParts, "[YT]")
			bStyledParts = append(bStyledParts, stRed.Render("[YT]"))
		}
		namePad := fmt.Sprintf("%-*s", nameMax, Truncate(mc.Name, nameMax))

		if isCur {
			plain := fmt.Sprintf("> %s %s %s %s %s",
				stPlain, osShortTag(mc.OS), difficultyPlain(mc.Difficulty), namePad, strings.Join(bPlainParts, ""))
			listLines = append(listLines, stRowSel.Width(leftW).Render(Truncate(plain, leftW)))
		} else {
			listLines = append(listLines, fmt.Sprintf("  %s %s %s %s %s",
				stStyled, osStyledTag(mc.OS), difficultyStyled(mc.Difficulty), stText.Render(namePad), strings.Join(bStyledParts, "")))
		}
	}
	if len(m.labsFiltered) == 0 {
		listLines = append(listLines, "", "  "+stDim.Render("Sin maquinas con los filtros actuales."))
	}
	for len(listLines) < vh {
		listLines = append(listLines, "")
	}

	searchLine := m.labsSearch.View()
	if !m.labsSearchActive {
		if q := strings.TrimSpace(m.labsSearch.Value()); q != "" {
			searchLine = stHTB.Render("[/]") + " " + stBold.Render(q) + "  " + stDim.Render("(Esc: limpiar · /: editar)")
		} else {
			searchLine = stDim.Render("[/] Pulsa '/' para buscar maquina, Tier, SO, dificultad o tag...")
		}
	}

	leftBox := stBox.Width(leftW).Height(vh + 3).Render(strings.Join([]string{
		searchLine,
		stDim.Render(strings.Repeat("-", max(10, leftW))),
		strings.Join(listLines, "\n"),
	}, "\n"))

	var body string
	if showSide {
		rightBox := stBox.Width(rightW).Height(vh+3).Padding(0, 1).Render(m.renderMachineCard(rightW - 4))
		body = lipgloss.JoinHorizontal(lipgloss.Top, leftBox, " ", rightBox)
	} else {
		body = leftBox
	}

	parts := []string{header, catBar, body}
	if m.wuEditingStep != 0 {
		parts = append(parts, m.renderWriteupEditorBox(max(60, m.width-4)))
	} else {
		footerW := max(40, m.width-2)
		footer1 := renderShortcutLine("ACCIONES", [][2]string{
			{"[Enter]", "Abrir"},
			{"[b]", "Writeup"},
			{"[m]", "Academy"},
			{"[w]", "Web HTB"},
			{"[Esc]", "Menu"},
		}, footerW)
		footer2 := renderShortcutLine("FILTROS", [][2]string{
			{"[/]", "Buscar"},
			{"[d]", "Nivel"},
			{"[s]", "SO"},
			{"[f]", "Estado"},
			{"[l]", "Enlazar"},
			{"[e]", "Portafolio"},
		}, footerW)
		if m.labsSearchActive {
			footer1 = renderShortcutLine("BUSQUEDA", [][2]string{
				{"[Up/Down]", "Mover"},
				{"[Enter]", "Fijar"},
				{"[Esc]", "Limpiar"},
			}, footerW)
		}
		if m.labsNotice != "" {
			footer2 = lipgloss.NewStyle().MaxWidth(footerW).Render(" " + stCyan.Render(Truncate(m.labsNotice, max(20, footerW-2))))
		}
		parts = append(parts, footer1, footer2)
	}
	return lipgloss.JoinVertical(lipgloss.Left, parts...)
}

func renderShortcutLine(group string, items [][2]string, maxW int) string {
	var parts []string
	for _, it := range items {
		keyStyle := stCyan
		if it[0] == "[Enter]" {
			keyStyle = stHTB
		}
		parts = append(parts, keyStyle.Render(it[0])+" "+stDim.Render(it[1]))
	}
	line := " " + stBold.Render(fmt.Sprintf("%-9s", group)) + " " + strings.Join(parts, stDim.Render("  ·  "))
	return lipgloss.NewStyle().MaxWidth(max(20, maxW)).Render(line)
}

func (m Model) labsMachinesSidebarWidth() int {
	if m.width < 100 {
		return 0
	}
	return min(44, max(36, m.width*36/100))
}

func (m Model) labsMachinesListWidth() int {
	right := m.labsMachinesSidebarWidth()
	if right == 0 {
		return max(48, m.width-4)
	}
	return max(48, m.width-right-6)
}

func cardSectionHeader(title, shortcut string, w int) []string {
	titleW := lipgloss.Width(title)
	shortW := lipgloss.Width(shortcut)
	gap := max(1, w-titleW-shortW)
	hdr := stBold.Render(title) + strings.Repeat(" ", gap) + stDim.Render(shortcut)
	rule := stDim.Render(strings.Repeat("─", max(10, w)))
	return []string{hdr, rule}
}

func (m Model) renderMachineCard(w int) string {
	if m.labsCursor < 0 || m.labsCursor >= len(m.labsFiltered) {
		return stDim.Render("Selecciona una maquina.")
	}
	mc := m.labsFiltered[m.labsCursor]
	wu, hasWU := labs.ResolveMachineWriteup(mc, m.creatorCatalog, m.writeups)
	rule := stDim.Render(strings.Repeat("─", max(10, w)))

	statePlain := "ACTIVE"
	stateTxt := stGreen.Render(statePlain)
	if mc.IsStartingPoint {
		statePlain = "SP · " + mc.Tier
		stateTxt = stCyan.Bold(true).Render(statePlain)
	} else if mc.Retired {
		statePlain = "RETIRED"
		stateTxt = stDim.Render(statePlain)
	}

	idStr := fmt.Sprintf("#%d", mc.ID)
	if mc.ID <= 0 {
		idStr = "sync..."
	}
	nameMax := max(8, w-lipgloss.Width(statePlain)-len(idStr)-2)
	namePlain := Truncate(mc.Name, nameMax)
	hdrGap := max(1, w-lipgloss.Width(namePlain)-1-len(idStr)-lipgloss.Width(statePlain))
	topLine := stHTB.Render(namePlain) + " " + stDim.Render(idStr) + strings.Repeat(" ", hdrGap) + stateTxt

	osPlain := Truncate(mc.OS, 11)
	osCol := stBold.Render(fmt.Sprintf("%-11s", osPlain))
	rowOS := fmt.Sprintf("%s %s %s %s",
		stDim.Render("SO    "), osCol, stDim.Render("Nivel "), difficultyStyled(mc.Difficulty))

	userPlain := "[ ] User"
	userStyled := stDim.Render(userPlain)
	if mc.UserOwned {
		userPlain = "[x] User"
		userStyled = stHTB.Render(userPlain)
	}
	rootStyled := stDim.Render("[ ] Root")
	if mc.RootOwned {
		rootStyled = stHTB.Render("[x] Root")
	}
	rowOwns := fmt.Sprintf("%s %s%s %s",
		stDim.Render("Owns  "), userStyled, strings.Repeat(" ", max(1, 11-len(userPlain))), rootStyled)

	vpnStyled := stGreen.Bold(true).Render("labs (.ovpn Maquinas)")
	if labs.MachineVPNProduct(mc) == labs.VPNProductStartingPoint {
		vpnStyled = stCyan.Bold(true).Render("starting_point (.ovpn)")
	}
	rowVPN := fmt.Sprintf("%s %s", stDim.Render("VPN   "), vpnStyled)

	intel, hasIntel := m.intelForMachine(mc)
	tagsTxt := ""
	if hasWU && len(wu.Tags) > 0 {
		tagsTxt = strings.Join(wu.Tags, " · ")
	} else if hasIntel && len(intel.Tags) > 0 {
		tagsTxt = strings.Join(intel.Tags, " · ")
	}
	var rowTags string
	if tagsTxt != "" {
		rowTags = fmt.Sprintf("%s %s", stDim.Render("Tags  "), stCyan.Render(Truncate(tagsTxt, max(10, w-7))))
	}

	var modLines []string
	switch {
	case hasIntel && len(intel.Modules) > 0:
		limit := min(3, len(intel.Modules))
		for i := 0; i < limit; i++ {
			ref := intel.Modules[i]
			bPlain, bStyled := m.academyModuleStatusBadgePair(ref.ID)
			idPad := fmt.Sprintf("#%-3d", ref.ID)
			if bPlain == "" {
				nMax := max(10, w-7)
				modLines = append(modLines, fmt.Sprintf("  %s %s", stCyan.Render(idPad), stText.Render(Truncate(ref.Name, nMax))))
			} else {
				nMax := max(10, w-8-lipgloss.Width(bPlain))
				nPad := fmt.Sprintf("%-*s", nMax, Truncate(ref.Name, nMax))
				modLines = append(modLines, fmt.Sprintf("  %s %s %s", stCyan.Render(idPad), stText.Render(nPad), bStyled))
			}
		}
	case hasIntel && intel.Source == "active-hidden":
		modLines = append(modLines, "  "+stDim.Render("(oculto por HTB · maquina activa)"))
	case m.machineIntelBusy[machineIntelKey(mc.Name)]:
		modLines = append(modLines, "  "+stDim.Render(m.spin.View()+" consultando HTB Academy..."))
	default:
		modLines = append(modLines, "  "+stDim.Render("(sin modulos asociados en HTB)"))
	}

	var resourceLines []string
	if hasWU && wu.BlogURL != "" {
		if wu.OfficialHTB {
			resourceLines = append(resourceLines,
				fmt.Sprintf("%s %s", stDim.Render("[b] Writeup "), stCyan.Render(Truncate("HTB Oficial (PDF/Web)", max(10, w-12)))),
				"  "+stDim.Render(Truncate(strings.TrimPrefix(wu.BlogURL, "https://"), max(12, w-2))),
			)
		} else {
			resourceLines = append(resourceLines,
				fmt.Sprintf("%s %s", stDim.Render("[b] Writeup "), stPurple.Render("Blog")),
				"  "+stPurple.Render(Truncate(wu.BlogURL, max(12, w-2))),
			)
		}
	} else {
		resourceLines = append(resourceLines, fmt.Sprintf("%s %s", stDim.Render("[b] Writeup "), stDim.Render("— (sin writeup · activa)")))
	}
	if hasWU && wu.YouTubeURL != "" {
		resourceLines = append(resourceLines, fmt.Sprintf("%s %s", stDim.Render("[y] YouTube "), stRed.Render(Truncate(wu.YouTubeURL, max(10, w-12)))))
	} else {
		resourceLines = append(resourceLines, fmt.Sprintf("%s %s", stDim.Render("[y] YouTube "), stDim.Render("— (proximamente)")))
	}

	card := []string{
		topLine,
		rule,
		rowOS,
	}
	if mc.Points > 0 || mc.Star > 0 {
		ptsPlain := Truncate(fmt.Sprintf("%d pts", mc.Points), 11)
		ptsCol := stText.Render(fmt.Sprintf("%-11s", ptsPlain))
		card = append(card, fmt.Sprintf("%s %s %s %s",
			stDim.Render("Pts   "), ptsCol, stDim.Render("Star  "), stText.Render(fmt.Sprintf("%.1f/5", mc.Star))))
	}
	card = append(card, rowOwns, rowVPN)
	if rowTags != "" {
		card = append(card, rowTags)
	}
	card = append(card,
		"",
		stHTB.Render(Truncate("▶ [Enter] Panel VPN + Enumerar", w)),
		"",
	)
	card = append(card, cardSectionHeader("MÓDULOS ACADEMY", "[m]", w)...)
	card = append(card, modLines...)
	card = append(card, "")
	card = append(card, cardSectionHeader("RECURSOS", "[l]", w)...)
	card = append(card, resourceLines...)
	return strings.Join(card, "\n")
}

func (m Model) renderLabsWriteups() string {
	w := max(72, m.width-4)
	innerW := w - 4
	vh := max(6, m.height-11)
	if m.wuEditingStep != 0 {
		vh = max(4, vh-5)
	}

	syncPill := ""
	if m.labsBgSyncing {
		syncPill = "  " + stDim.Render("["+m.spin.View()+" sync]")
	}
	header := m.renderLabsSubnav(2, "  "+stCyan.Render(fmt.Sprintf("%d writeups", len(m.wuList)))+
		syncPill+"  "+stDim.Render("[e] Exportar PORTFOLIO.md"))

	searchLine := m.wuSearch.View()
	if !m.wuSearchActive {
		if q := strings.TrimSpace(m.wuSearch.Value()); q != "" {
			searchLine = stHTB.Render("[/]") + " " + stBold.Render(q) + "  " + stDim.Render("(Esc: limpiar · /: editar)")
		} else {
			searchLine = stDim.Render("[/] Pulsa '/' para buscar writeup por maquina, SO, nivel o tag...")
		}
	}

	// Columns: ptr(2)+name(16)+sp(1)+os(5)+sp(1)+diff(6)+sp(1)+tags(tagsW)+sp(1)+wu(7)+sp(1)+yt(4)+sp(1)+date(10) = 56 + tagsW
	tagsW := max(14, innerW-58)
	colHdr := fmt.Sprintf("  %-16s %-5s %-6s %-*s %-7s %-4s %10s",
		"MAQUINA", "SO", "LEVEL", tagsW, "TAGS / TECNICAS", "WRITEUP", "YT", "FECHA")

	var rows []string
	rows = append(rows, searchLine)
	rows = append(rows, stDim.Render("  "+strings.Repeat("-", max(20, innerW-2))))
	rows = append(rows, stDim.Render(Truncate(colHdr, innerW)))
	rows = append(rows, stDim.Render("  "+strings.Repeat("-", max(20, innerW-2))))

	if len(m.wuList) == 0 {
		rows = append(rows, "")
		if strings.TrimSpace(m.wuSearch.Value()) != "" {
			rows = append(rows, "  "+stDim.Render("Sin writeups que coincidan con la busqueda."))
		} else {
			rows = append(rows, "  "+stYellow.Render("[*] Inicia sesion o sincroniza maquinas en [1] Maquinas para cargar los writeups oficiales HTB."))
		}
	} else {
		end := min(len(m.wuList), m.wuScroll+vh)
		for i := m.wuScroll; i < end; i++ {
			e := m.wuList[i]
			namePad := fmt.Sprintf("%-16s", Truncate(e.MachineName, 16))
			tagsPad := fmt.Sprintf("%-*s", tagsW, Truncate(strings.Join(e.Tags, ", "), tagsW))
			blgPlain := "   -   "
			blgStyled := stDim.Render(blgPlain)
			if e.BlogURL != "" {
				if e.OfficialHTB {
					blgPlain = " [HTB] "
					blgStyled = stCyan.Render(blgPlain)
				} else {
					blgPlain = " [BLG] "
					blgStyled = stPurple.Render(blgPlain)
				}
			}
			ytPlain := " -  "
			ytStyled := stDim.Render(ytPlain)
			if e.YouTubeURL != "" {
				ytPlain = "[YT]"
				ytStyled = stRed.Render(ytPlain)
			}
			if i == m.wuCursor {
				plain := fmt.Sprintf("> %s %s %s %s %s %s %10s",
					namePad, osShortTag(e.OS), difficultyPlain(e.Difficulty), tagsPad, blgPlain, ytPlain, e.UpdatedAt)
				rows = append(rows, stRowSel.Width(innerW).Render(Truncate(plain, innerW)))
			} else {
				rows = append(rows, fmt.Sprintf("  %s %s %s %s %s %s %s",
					stBold.Render(namePad), osStyledTag(e.OS), difficultyStyled(e.Difficulty),
					stCyan.Render(tagsPad), blgStyled, ytStyled, stDim.Render(fmt.Sprintf("%10s", e.UpdatedAt))))
			}
		}
	}
	for len(rows) < vh+4 {
		rows = append(rows, "")
	}

	box := stBox.Width(w).Padding(0, 1).Render(strings.Join(rows, "\n"))
	parts := []string{header, box}
	if m.wuEditingStep != 0 {
		parts = append(parts, m.renderWriteupEditorBox(w))
	} else {
		footer := renderShortcutLine("ACCIONES", [][2]string{
			{"[/]", "Buscar"},
			{"[b]", "Writeup"},
			{"[l]", "Enlazar"},
			{"[e]", "Portafolio"},
			{"[Esc]", "Menu"},
		}, w)
		if m.wuSearchActive {
			footer = renderShortcutLine("BUSQUEDA", [][2]string{
				{"[Up/Down]", "Mover"},
				{"[Enter]", "Fijar"},
				{"[Esc]", "Limpiar"},
			}, w)
		}
		if m.labsNotice != "" {
			footer = lipgloss.NewStyle().MaxWidth(w).Render(" " + stCyan.Render(Truncate(m.labsNotice, max(20, w-2))))
		}
		parts = append(parts, footer)
	}
	return lipgloss.JoinVertical(lipgloss.Left, parts...)
}
