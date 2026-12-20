package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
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

// switchDownloadTab switches cleanly between [1] Modulos, [2] Paths, [3] Areas, and [4] Progreso Academy.
func (m Model) switchDownloadTab(tab int) (tea.Model, tea.Cmd) {
	m.searchActive = false
	m.searchInput.Blur()
	m.pathSearchActive = false
	m.pathSearch.Blur()
	m.lastClickIdx = -1

	switch tab {
	case 1: // Modulos
		return m.openCatalogue(viewBrowser, false)

	case 2: // Paths
		if strings.TrimSpace(m.settings.Cookies) == "" {
			m.statusMsg = "Para ver rutas: Esc → [1] Iniciar sesión"
			m.homeNotice = "Para ver rutas, pulsa [1] Iniciar sesión."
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
			m.statusMsg = "Para ver progreso: Esc → [1] Iniciar sesión"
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

func (m Model) View() string {
	if m.tooSmall() {
		return clip("Amplía a 40×12 · Esc volver", m.width)
	}
	switch m.screen {
	case viewHome:
		return m.renderHome()
	case viewAreas:
		return m.renderAreas()
	case viewLoading:
		return m.renderLoading()
	case viewBrowser:
		return m.renderBrowser()
	case viewPaths:
		return m.renderPaths()
	case viewLabsMachines:
		return m.renderLabsMachines()
	case viewLabsAutomation:
		return m.renderLabsAutomation()
	case viewLabsWriteups:
		return m.renderLabsWriteups()
	case viewStats:
		return m.renderStats()
	case viewConfig:
		return m.renderConfig()
	case viewDownload:
		return m.renderDownload()
	default:
		return ""
	}
}
