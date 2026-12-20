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
	pathError        string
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
	m.pathError = ""
	if msg.err != nil {
		m.pathError = msg.err.Error()
		return m, nil
	}
	m.allPaths = msg.paths
	m.rebuildPathFilter()
	return m, nil
}

func (m Model) renderPaths() string {
	innerW := max(1, m.width-2)
	vh := m.listViewportHeight()

	fltLabel := "Todas"
	switch m.pathFilterType {
	case "job_role":
		fltLabel = "Profesionales"
	case "skill":
		fltLabel = "Habilidades"
	}
	diffPill := ""
	if m.pathDiff != "" {
		diffPill = " · " + m.pathDiff
	}
	header := m.renderDownloadSubnav(2, stCyan.Render(fmt.Sprintf("%d rutas", len(m.filteredPath))))

	if m.pathsLoading {
		return header + "\n\n  " + m.spin.View() + " Cargando rutas…"
	}
	if m.pathError != "" {
		return strings.Join([]string{header, "", stRed.Render("No se pudieron cargar las rutas."), clip(m.pathError, m.width),
			shortcuts(m.width, "2 Reintentar", "Esc Volver")}, "\n")
	}
	search := searchLine(m.pathSearch, m.pathSearchActive, "Buscar ruta o certificación", fltLabel+diffPill, innerW-2)

	// Budget exact column widths so "(20 mods)" NEVER clips on the right edge:
	// ptr(1)+star(1)+sp(1)+type(3)+sp(1)+cert(6)+sp(1)+diff(6)+sp(1)+title(titleMax)+sp(1)+bar(10)+sp(1)+pct(6)+sp(1)+mods(7) = 47 + titleMax
	showBar := innerW >= 82
	fixedW := 37
	if showBar {
		fixedW = 48
	}
	titleMax := max(18, innerW-fixedW)

	colHdr := fmt.Sprintf("   %-3s %-6s %-6s %-*s", "TIP", "CERT", "NIVEL", titleMax, "RUTA")
	if showBar {
		colHdr += fmt.Sprintf(" %-10s %6s %7s", "PROGRESO", "%", "MÓDULOS")
	} else {
		colHdr += fmt.Sprintf(" %6s %7s", "%", "MÓDULOS")
	}
	if innerW < 55 {
		colHdr = edges("   Ruta", "Avance   Módulos", innerW-1)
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
			certPlain = "[" + cell(pt.CertAcronym, 4) + "]"
		}
		diffPlain := difficultyPlain(pt.Difficulty)
		titlePad := cell(pt.Title, titleMax)
		pctTxt := fmt.Sprintf("%5.1f%%", pt.Progress)
		modsTxt := fmt.Sprintf("%2d mods", pt.ModulesCount)
		barTxt := ProgressBar(pt.Progress, 8)

		if innerW < 55 {
			entry := edges(star+" "+pt.Title, pctTxt+"  "+modsTxt, innerW-2)
			if i == m.pathCursor {
				lines = append(lines, stRowSel.Render("›"+entry+" "))
			} else {
				lines = append(lines, " "+entry)
			}
		} else if i == m.pathCursor {
			var plain string
			if showBar {
				plain = fmt.Sprintf("›%s %s %s %s %s %s %s %s",
					star, ptype, certPlain, diffPlain, titlePad, barTxt, pctTxt, modsTxt)
			} else {
				plain = fmt.Sprintf("›%s %s %s %s %s %s %s",
					star, ptype, certPlain, diffPlain, titlePad, pctTxt, modsTxt)
			}
			lines = append(lines, stRowSel.Render(cell(plain, innerW)))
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
		lines[len(lines)-1] = clip(lines[len(lines)-1], innerW)
	}
	if len(m.filteredPath) == 0 {
		lines = append(lines, stYellow.Render(" Sin rutas con estos filtros."))
	}
	for len(lines) < vh {
		lines = append(lines, "")
	}

	box := stBox.Width(innerW).Render(strings.Join([]string{
		" " + search,
		rule(innerW),
		stDim.Render(clip(colHdr, innerW)),
		strings.Join(lines, "\n"),
	}, "\n"))

	footer := shortcuts(m.width, "Enter Exportar ruta", "Esc Volver", "w Web")
	filters := shortcuts(m.width, "/ Buscar", "d Nivel", "f Tipo", "↑↓ Mover")
	if m.pathSearchActive {
		footer = shortcuts(m.width, "Enter Fijar", "Esc Limpiar", "↑↓ Mover")
		filters = ""
	}
	return lipgloss.JoinVertical(lipgloss.Left, header, box, footer, filters)
}
