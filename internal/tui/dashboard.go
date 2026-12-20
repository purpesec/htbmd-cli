package tui

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/purpesec/htbmd-cli/internal/service"
)

type dashboardModel struct {
	statsContext string // "academy" or "labs"
	statsMode    string // "academy", "labs", "all"
	statsLoading bool
	statsID      uint64
	statsView    viewport.Model
	statsReady   bool
	statsContent string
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
			fmt.Fprintln(&buf, "\n  [!] Academy: inicia sesión con Ctrl+E → [1].")
		case rep.AcademyErr != nil:
			fmt.Fprintf(&buf, "\n  [!] %v\n", rep.AcademyErr)
		case rep.Academy != nil:
			renderAcademyDashboard(&buf, *rep.Academy, snapshot)
		}
		switch {
		case errors.Is(rep.LabsErr, service.ErrMissingToken):
			fmt.Fprintln(&buf, "\n  [!] HTB Labs requiere un token.")
			fmt.Fprintln(&buf, "      1) Créalo en https://app.hackthebox.com/profile/settings")
			fmt.Fprintln(&buf, "      2) Pulsa Ctrl+E → [9] para guardarlo.")
		case rep.LabsErr != nil:
			fmt.Fprintf(&buf, "\n  [!] %v\n", rep.LabsErr)
		case rep.Labs != nil:
			RenderLabsDashboard(&buf, *rep.Labs)
		}
		if buf.Len() == 0 {
			return statsLoadedMsg{requestID: id, mode: mode, err: errors.New("sin datos de progreso")}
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
		m.statsView = viewport.New(1, 1)
		m.statsReady = true
	}
	m.statsContent = msg.content
	if msg.err != nil {
		m.statsContent = stRed.Render("[!] " + msg.err.Error())
	}
	m.resizeStats(width, height)
	m.statsView.GotoTop()
}

func (m *dashboardModel) resizeStats(width, height int) {
	m.statsView.Width = max(1, width-2)
	m.statsView.Height = max(1, height-4)
	m.statsView.SetContent(ansi.Wrap(m.statsContent, m.statsView.Width, ""))
	m.statsView.SetYOffset(m.statsView.YOffset)
}

func (m Model) renderStats() string {
	var header string
	footer := shortcuts(m.width, "↑↓ Mover", "r Actualizar", "Esc Volver", "Ctrl+E Ajustes")
	if m.statsContext == "labs" {
		header = m.renderLabsSubnav(3, "")
	} else {
		header = m.renderDownloadSubnav(4, "")
	}
	if m.statsLoading {
		return header + "\n\n  " + m.spin.View() + " Cargando progreso en vivo...\n\n" + footer
	}
	if !m.statsReady {
		return header + "\n\n  " + stDim.Render("Sin telemetria cargada.") + "\n\n" + footer
	}
	box := stBox.Width(m.statsView.Width).Render(m.statsView.View())
	return lipgloss.JoinVertical(lipgloss.Left, header, box, footer)
}
