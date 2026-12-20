package tui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/purpesec/htbmd-cli/internal/academy"
)

type pathsModel struct {
	pathsLoading     bool
	allPaths         []academy.PathSummary
	filteredPath     []academy.PathSummary
	pathCursor       int
	pathScroll       int
	pathFilterType   string // "", "job_role", "skill"
	pathDiff         string // "", "Easy", "Medium", "Hard"
	pathSearchActive bool
	pathSearch       textinput.Model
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

func (m *Model) rebuildPathFilter() {
	m.pathsModel.filter()
	m.clampPathScroll()
}

func (m *pathsModel) filter() {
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
}

func (m *Model) clampPathScroll() {
	m.pathScroll = visibleOffset(m.pathScroll, m.pathCursor, m.listViewportHeight())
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

func (m Model) applyPaths(msg pathsLoadedMsg) (tea.Model, tea.Cmd) {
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
}

func (m Model) renderPaths() string {
	w := max(72, m.width-4)
	innerW := w - 2
	vh := m.listViewportHeight()

	fltLabel := "ALL"
	switch m.pathFilterType {
	case "job_role":
		fltLabel = "JOB ROLES"
	case "skill":
		fltLabel = "SKILL PATHS"
	}
	diffPill := stDim.Render("[d:ALL]")
	if m.pathDiff != "" {
		diffPill = difficultyStyled(m.pathDiff)
	}
	header := m.renderDownloadSubnav(2, "  "+stCyan.Render("[f:"+fltLabel+"]")+" "+diffPill+" "+
		stDim.Render(fmt.Sprintf("(%d paths)", len(m.filteredPath))))

	if m.pathsLoading {
		return header + "\n\n  " + m.spin.View() + " Cargando Paths de HTB Academy..."
	}

	searchLine := m.pathSearch.View()
	if !m.pathSearchActive {
		if q := strings.TrimSpace(m.pathSearch.Value()); q != "" {
			searchLine = stHTB.Render("[/]") + " " + stBold.Render(q) + "  " + stDim.Render("(Esc: limpiar · /: editar)")
		} else {
			searchLine = stDim.Render("[/] Pulsa '/' para buscar por nombre, cert (CJCA, CDSA, CPTS) o dificultad...")
		}
	}

	// Budget exact column widths so "(20 mods)" NEVER clips on the right edge:
	// ptr(1)+star(1)+sp(1)+type(3)+sp(1)+cert(6)+sp(1)+diff(6)+sp(1)+title(titleMax)+sp(1)+bar(10)+sp(1)+pct(6)+sp(1)+mods(7) = 47 + titleMax
	showBar := innerW >= 82
	fixedW := 37
	if showBar {
		fixedW = 48
	}
	titleMax := max(18, innerW-fixedW)

	colHdr := fmt.Sprintf("   %-3s %-6s %-6s %-*s", "TYP", "CERT", "LEVEL", titleMax, "PATH")
	if showBar {
		colHdr += fmt.Sprintf(" %-10s %6s %7s", "PROGRESS", "DONE", "MODULES")
	} else {
		colHdr += fmt.Sprintf(" %6s %7s", "DONE", "MODULES")
	}

	var lines []string
	end := min(len(m.filteredPath), m.pathScroll+vh)
	for i := m.pathScroll; i < end; i++ {
		pt := m.filteredPath[i]
		star := " "
		if pt.Enrolled {
			star = "*"
		}
		ptype := "SKL"
		if pt.Type == "job_role" {
			ptype = "JOB"
		}
		certPlain := "      "
		if pt.CertAcronym != "" {
			certPlain = fmt.Sprintf("[%-4s]", Truncate(pt.CertAcronym, 4))
		}
		diffPlain := difficultyPlain(pt.Difficulty)
		titlePad := fmt.Sprintf("%-*s", titleMax, Truncate(pt.Title, titleMax))
		pctTxt := fmt.Sprintf("%5.1f%%", pt.Progress)
		modsTxt := fmt.Sprintf("%2d mods", pt.ModulesCount)
		barTxt := ProgressBar(pt.Progress, 8)

		if i == m.pathCursor {
			var plain string
			if showBar {
				plain = fmt.Sprintf(">%s %s %s %s %s %s %s %s",
					star, ptype, certPlain, diffPlain, titlePad, barTxt, pctTxt, modsTxt)
			} else {
				plain = fmt.Sprintf(">%s %s %s %s %s %s %s",
					star, ptype, certPlain, diffPlain, titlePad, pctTxt, modsTxt)
			}
			lines = append(lines, stRowSel.Width(innerW).Render(Truncate(plain, innerW)))
		} else {
			starStyled := stDim.Render(star)
			if pt.Enrolled {
				starStyled = stHTB.Render("*")
			}
			typeStyled := stPurple.Render("SKL")
			if pt.Type == "job_role" {
				typeStyled = stCyan.Bold(true).Render("JOB")
			}
			certStyled := stDim.Render(certPlain)
			if pt.CertAcronym != "" {
				certStyled = stHTB.Render(certPlain)
			}
			barStyled := stDim.Render(barTxt)
			pctStyled := stDim.Render(pctTxt)
			if pt.Progress >= 100 {
				barStyled = stGreen.Render(barTxt)
				pctStyled = stGreen.Bold(true).Render(pctTxt)
			} else if pt.Progress > 0 {
				barStyled = stHTB.Render(barTxt)
				pctStyled = stHTB.Render(pctTxt)
			}

			if showBar {
				lines = append(lines, fmt.Sprintf(" %s %s %s %s %s %s %s %s",
					starStyled, typeStyled, certStyled, difficultyStyled(pt.Difficulty),
					stText.Render(titlePad), barStyled, pctStyled, stDim.Render(modsTxt)))
			} else {
				lines = append(lines, fmt.Sprintf(" %s %s %s %s %s %s %s",
					starStyled, typeStyled, certStyled, difficultyStyled(pt.Difficulty),
					stText.Render(titlePad), pctStyled, stDim.Render(modsTxt)))
			}
		}
	}
	for len(lines) < vh {
		lines = append(lines, "")
	}

	box := stBox.Width(w).Render(strings.Join([]string{
		searchLine,
		stDim.Render(strings.Repeat("-", innerW)),
		stDim.Render(Truncate(colHdr, innerW)),
		strings.Join(lines, "\n"),
	}, "\n"))

	footer := stDim.Render("[1/2/3/4] Modulos/Paths/Areas/Progreso  [/] Buscar  [d] Dificultad  [f] Tipo  [w] Web  [Esc] Menu")
	if m.pathSearchActive {
		footer = stHTB.Render("[BUSQUEDA ACTIVA] ") + stDim.Render("Escribe para filtrar  [Up/Down] Mover  [Enter] Fijar  [Esc] Limpiar")
	}
	return lipgloss.JoinVertical(lipgloss.Left, header, box, footer)
}
