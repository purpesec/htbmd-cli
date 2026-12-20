package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/purpesec/htbmd-cli/internal/academy"
)

var bulkAreaOrder = []string{"Offensive", "Defensive", "General", "Purple", "LetsDefend", "ALL"}

func (m Model) updateAreasKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key := strings.ToLower(msg.String()); key {
	case "ctrl+c":
		return m, tea.Quit
	case "esc", "q":
		m.exitAcademyToReturnScreen()
	case "1", "2", "3", "4":
		return m.switchDownloadTab(int(key[0] - '0'))
	case "up", "k":
		m.areaCursor = (m.areaCursor + len(bulkAreaOrder) - 1) % len(bulkAreaOrder)
	case "down", "j":
		m.areaCursor = (m.areaCursor + 1) % len(bulkAreaOrder)
	case "enter", " ":
		return m.startAreaBulkExport(bulkAreaOrder[m.areaCursor])
	}
	return m, nil
}

func (m Model) exportPolicy() string {
	unlock := "manual"
	if m.settings.AutoUnlock {
		unlock = "automático"
	}
	existing := "Omitir locales completos"
	if m.settings.RefreshExisting {
		existing = "Actualizar locales"
	}
	if m.width < 58 {
		existing = "Reanudar"
		if m.settings.RefreshExisting {
			existing = "Actualizar"
		}
		return "0 Cubes: " + unlock + "  ·  " + existing
	}
	return "0 Cubes: desbloqueo " + unlock + "  ·  " + existing
}

const areaFirstRow = 3

func (m Model) renderAreas() string {
	width := min(94, m.width) - 2
	cols := "%5s %9s %7s"
	free := "Ab./0c"
	if width >= 58 {
		cols, free = "%9s %20s %12s", "Abiertos o gratis"
	}
	table := func(area, total, available, local string) string {
		return edges(area, fmt.Sprintf(cols, total, available, local), width-3)
	}
	rows := []string{stDim.Render("  " + table("Área", "Total", free, "Locales"))}
	for i, area := range bulkAreaOrder {
		mods, label := m.allModules, "Todas"
		if area != "ALL" {
			mods, label = academy.FilterByArea(m.allModules, area), area
		}
		avail, loc := 0, 0
		for _, mod := range mods {
			if academy.IsAvailable(mod) {
				avail++
			}
			if m.localMap[mod.Slug].Any() {
				loc++
			}
		}
		row := table(label, fmt.Sprint(len(mods)), fmt.Sprint(avail), fmt.Sprint(loc))
		if i == m.areaCursor {
			rows = append(rows, stRowSel.Render("› "+row+" "))
		} else {
			rows = append(rows, "  "+areaStyle(area).Render(row))
		}
	}
	policy := m.exportPolicy()
	lines := []string{
		m.renderDownloadSubnav(3, stDim.Render(m.formatSummary())),
		stBox.Width(width).Render(strings.Join(rows, "\n")),
		stText.Render(clip(policy, m.width)),
	}
	if m.statusMsg != "" {
		notice := stYellow.Render(clip(m.statusMsg, m.width))
		if m.height == 12 {
			return strings.Join(append(lines, notice), "\n")
		}
		lines = append(lines, notice)
	}
	return strings.Join(append(lines, shortcuts(m.width, "Enter Exportar área", "Esc Volver", "↑↓ Mover")), "\n")
}
