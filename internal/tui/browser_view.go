package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/lipgloss"
	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/config"
)

func (m Model) areaTabs() tabBar {
	names := []string{"Todo", "Off", "Def", "Gen", "Pur", "LD"}
	active := 1
	for i, area := range catalogueAreas {
		if area == m.activeArea {
			active = i + 1
		}
	}
	for detail := 2; ; detail-- {
		labels := make([]string, len(names))
		for i, name := range names {
			labels[i] = fmt.Sprintf("F%d", i+1)
			if detail >= 1 {
				labels[i] += " " + name
			}
			if detail == 2 {
				labels[i] += fmt.Sprintf(" %d", m.areaCounts[catalogueAreas[i]])
			}
		}
		bar := tabs("", labels, active, stSubTabOn)
		if lipgloss.Width(bar.text) <= m.width || detail == 0 {
			if detail == 0 {
				bar.text = edges(bar.text, stCyan.Render(names[active-1]), m.width)
			}
			return bar
		}
	}
}

func (m Model) browserListWidth() int {
	if m.width >= 100 && m.height >= 18 {
		return m.width - min(40, m.width/3) - 5 // two frames and a gutter
	}
	return max(1, m.width-2)
}

func searchLine(input textinput.Model, active bool, placeholder, filters string, width int) string {
	if active {
		return clip(input.View(), width)
	}
	left := stHTB.Render("/ ") + stDim.Render(placeholder)
	if q := strings.TrimSpace(input.Value()); q != "" {
		left = stHTB.Render("/ ") + stBold.Render(q)
	}
	return edges(left, stCyan.Render(filters), width)
}

func (m Model) renderBrowser() string {
	if m.browserHelp {
		return m.renderBrowserHelp()
	}
	meta := m.formatSummary()
	if m.bgSyncing {
		meta = m.spin.View() + " Sincronizando"
	}
	header := m.renderDownloadSubnav(1, stDim.Render(meta))
	w, vh := m.browserListWidth(), m.listViewportHeight()
	filters := map[string]string{"avail": "Disponibles", "pending": "Pendientes", "in_progress": "En curso", "fav": "Favoritos", "local": "Locales"}
	filter := strings.TrimSpace(filters[m.statusFilter] + " " + m.activeDiff)
	if n := len(m.selectedIDs); n > 0 {
		filter = strings.TrimSpace(fmt.Sprintf("%s  +%d", filter, n))
	}
	search := searchLine(m.searchInput, m.searchActive, "Buscar módulo, slug o ID", filter, w-2)
	rows := []string{" " + search, stDim.Render(m.moduleLine(w, nil, false))}
	for i := m.scrollOffset; i < min(len(m.rows), m.scrollOffset+vh); i++ {
		row := &m.rows[i]
		line := m.moduleLine(w, row, i != m.cursor)
		if i == m.cursor {
			line = stRowSel.Render("›" + cell(line[1:], w-1))
		} else if row.isHeader {
			line = areaStyle(row.area).Bold(true).Render(line)
		}
		rows = append(rows, line)
	}
	if len(m.rows) == 0 {
		rows = append(rows, stYellow.Render(clip(" Sin resultados. Revisa los filtros.", w)))
	}
	for len(rows) < vh+2 {
		rows = append(rows, "")
	}
	body := stBox.Width(w).Render(strings.Join(rows, "\n"))
	if sideW := m.width - w - 5; sideW > 0 {
		details := m.renderTargetInfo(sideW-2, vh+2)
		panel := stBox.Width(sideW).Height(vh+2).Padding(0, 1).Render(details)
		body = lipgloss.JoinHorizontal(lipgloss.Top, body, " ", panel)
	}
	action := "Enter Exportar"
	if len(m.selectedIDs) > 0 {
		action = fmt.Sprintf("Enter Exportar %d", len(m.selectedIDs))
	} else if m.cursor >= 0 && m.cursor < len(m.rows) && m.rows[m.cursor].isHeader {
		action = "Enter Área completa"
	}
	primary := shortcuts(m.width, action, "? Ayuda", "Esc Volver", "Tab Marcar", "o Carpeta", "w Web")
	secondary := shortcuts(m.width, "/ Buscar", "d Nivel", "f Estado", "g Agrupar", "r Actualizar", "Ctrl+E Ajustes")
	if m.searchActive {
		primary = shortcuts(m.width, "Enter Fijar", "Esc Limpiar", "↑↓ Mover")
		secondary = stDim.Render(clip("Escribe para filtrar los módulos", m.width))
	} else if m.statusMsg != "" {
		secondary = stYellow.Render(clip(m.statusMsg, m.width))
	}
	return strings.Join([]string{header, m.areaTabs().text, body, primary, secondary}, "\n")
}

// Use the same column budget for headings, regular rows and the cursor.
func (m Model) moduleLine(width int, row *browserRow, styled bool) string {
	if row != nil && row.isHeader {
		stats := fmt.Sprintf("%d módulos · %d locales", row.areaTot, row.areaLocal)
		if width >= 60 {
			stats = fmt.Sprintf("%d módulos · %d disponibles · %d locales", row.areaTot, row.areaAvail, row.areaLocal)
		}
		return "  " + edges(row.area, stats, width-3)
	}
	mark, id, area, diff, name, status, progress := " ", "ID", "Área", "Nivel", "Módulo", "Estado", "Avance"
	if row != nil {
		mod := row.mod
		name, id = mod.Name, "—"
		if mod.ID > 0 {
			id = fmt.Sprintf("#%d", mod.ID)
		}
		if m.selectedIDs[moduleKey(mod)] {
			mark = "+"
		}
		area = academy.AreaShortTag(mod.Area)
		diff = difficultyPlain(mod.Difficulty)
		status = moduleAccess(mod)
		if m.localMap[mod.Slug].Any() {
			status = "Local"
		}
		progress = "—"
		if m.usedAuth || mod.Progress > 0 {
			progress = fmt.Sprintf("%d%%", mod.Progress)
		}
		if styled {
			mark = stHTB.Render(mark)
			id = stDim.Render(id)
			area = areaStyle(mod.Area).Render(area)
			diff = difficultyStyled(mod.Difficulty)
			name = stText.Render(clip(name, width))
			switch status {
			case "Local":
				status = stHTB.Render(status)
			case "Gratis":
				status = stCyan.Render(status)
			case "Abierto":
				status = stGreen.Render(status)
			default:
				status = stDim.Render(status)
			}
		}
	}
	left := " " + mark + " "
	if width >= 48 {
		left += cell(id, 5) + " "
	}
	if width >= 68 && !m.grouped {
		left += cell(area, 5) + " "
	}
	if width >= 54 {
		left += cell(diff, 6) + " "
	}
	right := cell(status, 8) + fmt.Sprintf("%6s", progress)
	return edges(left+name, right, width-1)
}

func moduleAccess(mod academy.Module) string {
	switch badge := academy.AccessBadge(mod); badge {
	case "FREE":
		return "Gratis"
	case "?":
		return "—"
	default:
		if academy.IsAvailable(mod) {
			return "Abierto"
		}
		return badge
	}
}

func (m Model) renderTargetInfo(w, height int) string {
	if m.cursor < 0 || m.cursor >= len(m.rows) {
		return stDim.Render("Sin módulo seleccionado")
	}
	row := m.rows[m.cursor]
	var lines []string
	if row.isHeader {
		all := 0
		for _, mod := range m.allModules {
			if mod.Area == row.area {
				all++
			}
		}
		lines = []string{
			stHTB.Render(row.area), rule(w),
			edges("Área completa", fmt.Sprintf("%d módulos", all), w),
			edges("En la lista", fmt.Sprint(row.areaTot), w),
			edges("Disponibles", fmt.Sprint(row.areaAvail), w),
			edges("Locales", fmt.Sprint(row.areaLocal), w), "",
			stBold.Render("Exportación por área"),
			"Se incluye toda el área,",
			"incluso al usar filtros.", "",
		}
		lines = append(lines, strings.Split(m.exportPolicy(), "  ·  ")...)
	} else {
		mod := row.mod
		art := m.localMap[mod.Slug]
		saved := func(ok bool) string {
			if ok {
				return stHTB.Render("Guardado")
			}
			return stDim.Render("—")
		}
		lines = []string{
			stHTB.Render(clip(mod.Name, w)), rule(w),
			edges(areaStyle(mod.Area).Render(mod.Area), mod.Difficulty, w),
			edges("Acceso", moduleAccess(mod), w),
		}
		if m.usedAuth || mod.Progress > 0 {
			lines = append(lines, edges(stHTB.Render(ProgressBar(float64(mod.Progress), w-10)), fmt.Sprintf("%d%%", mod.Progress), w))
		}
		if mod.SectionsCount > 0 {
			lines = append(lines, edges("Secciones", fmt.Sprintf("%d/%d", mod.CompletedSections, mod.SectionsCount), w))
		}
		lines = append(lines, "", stBold.Render("Archivos locales"),
			edges("Markdown", saved(art.MD), w),
			edges("Base64", saved(art.Embedded), w),
			edges("PDF", saved(art.PDF), w), "")
		if art.Dir != "" {
			lines = append(lines, stDim.Render("Carpeta local"), config.ShortenHome(art.Dir))
		} else {
			lines = append(lines, stDim.Render("Directorio de salida"), config.ShortenHome(m.settings.OutputDir))
		}
		lines = append(lines, "", stDim.Render(strings.TrimPrefix(mod.PreviewURL, "https://")))
	}
	lines = lines[:min(height, len(lines))]
	for i := range lines {
		lines[i] = clip(lines[i], w)
	}
	return strings.Join(lines, "\n")
}

func (m Model) renderBrowserHelp() string {
	lines := []string{
		stHTB.Render("Academy  /  Atajos del catálogo"),
		"↑↓ / PgUp PgDn   Recorrer módulos",
		"/                Buscar por nombre o ID",
		"F1–F6            Cambiar de área",
		"d / f / g        Nivel, estado, agrupar",
		"Tab / Espacio    Marcar un módulo",
		"Ctrl+A / Ctrl+D  Marcar lista / limpiar",
		"Enter            Exportar selección,",
		"                 módulo o área completa",
		"o / w            Carpeta local / web",
		"r / Ctrl+E       Actualizar / ajustes",
		"Ctrl+L / Ctrl+P  Idioma / alternar PDF",
		"1–4              Pestañas de Academy",
	}
	if m.height < len(lines)+1 {
		lines = []string{
			lines[0],
			"↑↓ Mover · / Buscar · F1–F6 Área",
			"d Nivel · f Estado · g Agrupar",
			"Tab / Espacio   Marcar módulo",
			"Ctrl+A / Ctrl+D Marcar lista / limpiar",
			"Enter Exportar selección, módulo",
			"      o área completa",
			"o Carpeta · w Web · r Actualizar",
			"Ctrl+E Ajustes · Ctrl+L Idioma",
			"Ctrl+P Alternar PDF · 1–4 Pestañas",
		}
	}
	lines = lines[:min(len(lines), max(1, m.height-1))]
	lines = append(lines, shortcuts(m.width, "Esc Cerrar ayuda"))
	for i := range lines {
		lines[i] = clip(lines[i], m.width)
	}
	return strings.Join(lines, "\n")
}
