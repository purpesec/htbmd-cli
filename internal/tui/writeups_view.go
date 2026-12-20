package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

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
