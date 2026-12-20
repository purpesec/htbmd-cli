package tui

import (
	"fmt"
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

func (m Model) View() string {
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

// renderDownloadSubnav renders the unified [ HTB ACADEMY ] [1] Modulos | [2] Paths | [3] Areas | [4] Progreso bar.
func (m Model) renderDownloadSubnav(active int, extra string) string {
	tab := func(idx int, label string) string {
		txt := fmt.Sprintf("[%d] %s", idx, label)
		if idx == active {
			return stTabOn.Render(txt)
		}
		return stTabOff.Render(" " + txt + " ")
	}
	return stHTB.Render("[ HTB ACADEMY ]") + " " +
		tab(1, "Modulos") + " " +
		tab(2, "Paths") + " " +
		tab(3, "Areas") + " " +
		tab(4, "Progreso") + extra
}
