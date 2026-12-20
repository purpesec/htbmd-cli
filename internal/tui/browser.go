package tui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/config"
	"github.com/purpesec/htbmd-cli/internal/markdown"
	"github.com/purpesec/htbmd-cli/internal/service"
)

type browserModel struct {
	browserHelp   bool
	areaCounts    map[string]int
	bgSyncing     bool
	syncedOnce    bool
	catalogueID   uint64
	scanID        uint64
	localSnapshot downloadSnapshot
	cacheWriter   *catalogueWriter
	allModules    []academy.Module
	localMap      map[string]markdown.LocalArtifacts
	rows          []browserRow
	cursor        int
	scrollOffset  int
	selectedIDs   map[string]bool
	activeArea    string // "ALL", "Offensive", "Defensive", "General", "Purple", "LetsDefend"
	activeDiff    string // "", "Fundamental", "Easy", "Medium", "Hard"
	statusFilter  string // "", "avail", "pending", "in_progress", "fav", "local"
	grouped       bool
	searchActive  bool
	searchInput   textinput.Model
	lastClickIdx  int
	lastClickAt   time.Time
}

type browserRow struct {
	isHeader  bool
	area      string
	areaTot   int
	areaAvail int
	areaLocal int
	mod       academy.Module
}

func (m Model) loadCatalogueCmd() tea.Cmd {
	id := m.catalogueID
	cookies := m.settings.Cookies
	forcePublic := m.forcePublic
	return func() tea.Msg {
		result, err := service.LoadCatalogue(cookies, forcePublic, true)
		msg := catalogueLoadedMsg{requestID: id, modules: result.Modules, usedAuth: result.UsedAuth, err: err}
		if result.Warning != nil {
			msg.warning = strings.ReplaceAll(result.Warning.Error(), "\n", " · ")
		}
		return msg
	}
}

func (m browserModel) matchesStatusFilter(mod academy.Module) bool {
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
	m.browserModel.buildRows()
	m.clampBrowserScroll()
}

func (m *browserModel) buildRows() {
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
	m.areaCounts = map[string]int{"ALL": len(mods)}
	for _, mod := range mods {
		m.areaCounts[mod.Area]++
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
}

const listFirstRow = 5

func (m Model) listViewportHeight() int {
	return max(1, m.height-listFirstRow-3) // bottom border and two hint lines
}

var catalogueAreas = []string{"ALL", "Offensive", "Defensive", "General", "Purple", "LetsDefend"}

func (m *Model) setArea(tab int) {
	m.activeArea = catalogueAreas[tab-1]
	m.cursor, m.lastClickIdx = 0, -1
	m.rebuildRows()
}

func (m *Model) clampBrowserScroll() {
	m.scrollOffset = visibleOffset(m.scrollOffset, m.cursor, m.listViewportHeight())
}

// Keep the selection in view without scrolling rows already visible.
func visibleOffset(offset, cursor, height int) int {
	return max(0, min(cursor, max(offset, cursor-height+1)))
}

func (m Model) updateBrowserKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.browserHelp {
		switch msg.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "?", "esc", "q", "enter":
			m.browserHelp = false
		}
		return m, nil
	}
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
	case "?":
		m.browserHelp = true
		m.lastClickIdx = -1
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
	case "f1", "f2", "f3", "f4", "f5", "f6":
		m.setArea(int(msg.String()[1] - '0'))
		return m, nil
	case "alt+0", "alt+1", "alt+2", "alt+3", "alt+4", "alt+5":
		m.setArea(int(msg.String()[4]-'0') + 1)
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
