package tui

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/purpesec/htbmd-cli/internal/service"
)

type dashboardModel struct {
	statsContext string // "academy" or "labs"
	statsMode    string // "academy", "labs", "all"
	statsLoading bool
	statsID      uint64
	statsView    viewport.Model
	statsReady   bool
}

func (m Model) startStats(mode string) (tea.Model, tea.Cmd) {
	m.statsID++
	m.statsMode, m.statsContext = mode, mode
	m.screen, m.statsLoading = viewStats, true
	return m, m.loadStatsCmd(mode)
}

func (m Model) loadStatsCmd(mode string) tea.Cmd {
	settings := m.settings
	snapshot := m.localSnapshot
	id := m.statsID
	return func() tea.Msg {
		var buf bytes.Buffer
		rep := service.LoadProgress(settings, mode)
		switch {
		case errors.Is(rep.AcademyErr, service.ErrMissingCookie):
			fmt.Fprintln(&buf, "\n  [!] HTB Academy requires HTB_COOKIES. Press Ctrl-E -> [1] to configure.")
		case rep.AcademyErr != nil:
			fmt.Fprintf(&buf, "\n  [!] %v\n", rep.AcademyErr)
		case rep.Academy != nil:
			renderAcademyDashboard(&buf, *rep.Academy, snapshot)
		}
		switch {
		case errors.Is(rep.LabsErr, service.ErrMissingToken):
			fmt.Fprintln(&buf, "\n  [!] HTB Labs requires HTB_LABS_TOKEN.")
			fmt.Fprintln(&buf, "      1) Generate an App Token at: https://app.hackthebox.com/profile/settings")
			fmt.Fprintln(&buf, "      2) Press [c] (or Ctrl-E -> [9]) to save your token in .env.")
		case rep.LabsErr != nil:
			fmt.Fprintf(&buf, "\n  [!] %v\n", rep.LabsErr)
		case rep.Labs != nil:
			RenderLabsDashboard(&buf, *rep.Labs)
		}
		if buf.Len() == 0 {
			return statsLoadedMsg{requestID: id, mode: mode, err: fmt.Errorf("no progress data available")}
		}
		return statsLoadedMsg{requestID: id, mode: mode, content: buf.String()}
	}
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
		if m.statsMode != "labs" {
			scan := m.scanDownloadsCmd()
			next, load := m.startStats(m.statsMode)
			return next, tea.Batch(scan, load)
		}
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

func (m Model) applyStats(msg statsLoadedMsg) (tea.Model, tea.Cmd) {
	if m.screen == viewStats {
		m.dashboardModel.apply(msg, m.width, m.height)
	}
	return m, nil
}

func (m *dashboardModel) apply(msg statsLoadedMsg, width, height int) {
	if msg.requestID != m.statsID || msg.mode != m.statsMode {
		return
	}
	m.statsLoading = false
	if !m.statsReady {
		m.statsView = viewport.New(max(40, width-4), max(10, height-7))
		m.statsReady = true
	}
	if msg.err != nil {
		m.statsView.SetContent("\n  " + stRed.Render("[!] "+msg.err.Error()))
	} else {
		m.statsView.SetContent(msg.content)
	}
	m.statsView.GotoTop()
}

func (m Model) renderStats() string {
	var header, footer string
	if m.statsContext == "labs" {
		header = m.renderLabsSubnav(3, "  "+stDim.Render("Telemetria HTB Labs v4"))
		footer = stDim.Render("[1/2/3] Maquinas/Writeups/Progreso  [Up/Down/PgUp/PgDn] Desplazar  [r] Refrescar  [Esc] Menu")
	} else {
		header = m.renderDownloadSubnav(4, "  "+stDim.Render("Telemetria HTB Academy"))
		footer = stDim.Render("[1/2/3/4] Modulos/Paths/Areas/Progreso  [Up/Down/PgUp/PgDn] Desplazar  [r] Refrescar  [Esc] Menu")
	}
	if m.statsLoading {
		return header + "\n\n  " + m.spin.View() + " Cargando progreso en vivo...\n\n" + footer
	}
	if !m.statsReady {
		return header + "\n\n  " + stDim.Render("Sin telemetria cargada.") + "\n\n" + footer
	}
	box := stBox.Width(max(44, m.width-2)).Render(m.statsView.View())
	return lipgloss.JoinVertical(lipgloss.Left, header, box, footer)
}
