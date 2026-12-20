package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/config"
)

func downloadRows(height int) int {
	return max(1, height-11)
}

func (m Model) renderDownload() string {
	w := max(1, m.width-2)
	innerW := max(1, w-2)

	pct := 0.0
	if m.dlTotal > 0 {
		pct = float64(m.dlDone) * 100.0 / float64(m.dlTotal)
	}
	var elapsedDur time.Duration
	if !m.dlStartedAt.IsZero() {
		elapsedDur = time.Since(m.dlStartedAt)
	}
	if !m.dlRunning && !m.dlFinishedAt.IsZero() && !m.dlStartedAt.IsZero() {
		elapsedDur = m.dlFinishedAt.Sub(m.dlStartedAt)
	}
	elapsed := FormatDurationMMSS(elapsedDur)

	// --- Top Progress / Summary Card ---
	var cardLines []string
	if m.dlRunning {
		cardLines = append(cardLines, fmt.Sprintf("  %s %s  %s  %s",
			m.spin.View(), stHTB.Render("DESCARGANDO…"), stDim.Render("·"), stBold.Render(clip(m.dlTitle, innerW))))
		cardLines = append(cardLines, m.downloadProgress(innerW, pct, elapsed))
		active := m.sortedActiveStages()
		if active == "" {
			active = "Preparando descarga..."
		}
		cardLines = append(cardLines, "  "+stDim.Render("En curso: ")+stCyan.Render(clip(active, innerW-12)))
	} else {
		titleTag := stHTB.Render("[+] DESCARGA COMPLETADA")
		switch {
		case m.dlCancelled:
			titleTag = stYellow.Render("[!] DESCARGA CANCELADA")
		case m.dlAuthFailed:
			titleTag = stRed.Render("[!] SESIÓN CADUCADA")
		case m.dlFailed > 0:
			titleTag = stRed.Render("[!] DESCARGA CON ERRORES")
		case m.dlTotal == 0:
			titleTag = stYellow.Render("SIN DESCARGAS")
		}
		cardLines = append(cardLines, fmt.Sprintf("  %s  %s  %s",
			titleTag, stDim.Render("·"), stBold.Render(clip(m.dlTitle, innerW))))
		cardLines = append(cardLines, m.downloadProgress(innerW, pct, elapsed))

		errStyled := stGreen.Render("0")
		if m.dlFailed > 0 {
			errStyled = stRed.Render(fmt.Sprintf("%d", m.dlFailed))
		}
		summary := fmt.Sprintf("  Exportados: %d   Errores: %s   Locales: %d   Omitidos: %d",
			m.dlExported, errStyled, m.dlExisted, m.dlPaid+m.dlPreSkipped)
		if lipgloss.Width(summary) > innerW {
			summary = fmt.Sprintf("  OK %d  Err %s  Loc %d  Om %d", m.dlExported, errStyled, m.dlExisted, m.dlPaid+m.dlPreSkipped)
		}
		dest := "  " + stDim.Render("Carpeta: ") + config.ShortenHome(m.dlTargetDir())
		if m.dlUnlocked > 0 {
			dest = edges(dest, stYellow.Render(fmt.Sprintf("%d desbloqueos gratis", m.dlUnlocked)), innerW)
		}
		cardLines = append(cardLines, summary, dest)
	}
	for i := range cardLines {
		cardLines[i] = clip(cardLines[i], innerW)
	}
	topCard := stBoxHTB.Width(w).Padding(0, 1).Render(strings.Join(cardLines, "\n"))

	// --- Clean Non-Wrapping Results Table ---
	vis := downloadRows(m.height)
	start := min(m.dlScroll, max(0, len(m.dlRows)-vis))
	end := min(len(m.dlRows), start+vis)

	// Exact fixed column budget so NO row can ever wrap:
	// "  "(2) + status(6) + " "(1) + #id(4) + " "(1) + area(5) + " "(1) + title(titleMax) + " "(1) + secc(4) + "  "(2) + files(10) + "  "(2) + time(6) = 45 + titleMax
	titleMax := max(14, innerW-46)
	colHdr := fmt.Sprintf("  %-6s %-4s %-5s %-*s %4s  %-10s  %6s",
		"ESTADO", "ID", "AREA", titleMax, "MODULO", "SECC", "ARCHIVOS", "TIEMPO")

	var rows []string
	if innerW < 60 {
		colHdr = edges("ESTADO  MÓDULO", "DETALLE", innerW)
	}
	rows = append(rows, stDim.Render(clip(colHdr, innerW)))

	if len(m.dlRows) == 0 && m.dlRunning {
		rows = append(rows, "  "+m.spin.View()+" "+stDim.Render("Esperando resultados…"))
	} else {
		for _, r := range m.dlRows[start:end] {
			idTxt := stDim.Render(fmt.Sprintf("#%3s", r.moduleID))
			areaTxt := areaStyle(r.area).Render(academy.AreaShortTag(r.area))
			titlePad := stText.Render(cell(r.title, titleMax))
			switch r.kind {
			case "OK":
				var fParts []string
				fParts = append(fParts, "MD")
				if r.hasEmb {
					fParts = append(fParts, "EMB")
				}
				if r.hasPDF {
					fParts = append(fParts, "PDF")
				}
				filesPad := fmt.Sprintf("%-10s", strings.Join(fParts, " "))
				filesStyled := stHTB.Render(filesPad)
				if !r.hasPDF && r.pdfWarn != "" {
					filesStyled = stYellow.Render(fmt.Sprintf("%-10s", "MD (noPDF)"))
				}
				if innerW < 60 {
					rows = append(rows, edges(stHTB.Render("[OK]")+"    "+r.title, filesStyled, innerW))
				} else {
					rows = append(rows, fmt.Sprintf("  %s %s %s %s %s  %s  %s",
						stHTB.Render("[OK  ]"), idTxt, areaTxt, titlePad,
						stDim.Render(fmt.Sprintf("%4d", r.sections)),
						filesStyled,
						stDim.Render(fmt.Sprintf("%5.1fs", r.durSeconds))))
				}

				// For single-module export, show clean human-readable output checklist
				if m.dlTotal == 1 {
					rows = append(rows, "")
					rows = append(rows, "  "+stBold.Render("Archivos guardados:"))
					images := ""
					if m.settings.LocalImages {
						images = stDim.Render(" + images/")
					}
					rows = append(rows, "    "+stHTB.Render("[x]")+" "+stText.Render(r.title+".md")+images)
					if r.hasEmb {
						rows = append(rows, "    "+stCyan.Render("[x]")+" "+stText.Render(r.title+"-embedded.md")+" "+stDim.Render("(imagenes incrustadas Base64)"))
					}
					if r.hasPDF {
						rows = append(rows, "    "+stHTB.Render("[x]")+" "+stText.Render(r.title+".pdf")+" "+stDim.Render("(listo para leer/imprimir)"))
					} else if r.pdfWarn != "" {
						rows = append(rows, "    "+stYellow.Render("[!]")+" "+stYellow.Render("PDF no generado: "+r.pdfWarn))
					}
					if r.unlocked {
						rows = append(rows, "    "+stGreen.Render("[+]")+" "+stDim.Render("Modulo gratuito (0 Cubes) desbloqueado automaticamente"))
					}
				}
			case "SKIP":
				rows = append(rows, edges(stCyan.Render("[SKIP]")+"  "+r.title, stDim.Render("Ya local"), innerW))
			case "PAID":
				rows = append(rows, edges(stYellow.Render("[PAGO]")+"  "+r.title, stDim.Render(fmt.Sprintf("%d Cubes", r.cubes)), innerW))
			case "ERR":
				rows = append(rows, stRed.Render("[ERR] ")+idTxt+" "+stRed.Render(clip(r.errMsg, innerW-11)))
			}
		}
	}

	rows = rows[:min(len(rows), vis+1)]
	for i := range rows {
		rows[i] = clip(rows[i], innerW)
	}

	tableBox := stBox.Width(w).Padding(0, 1).Render(strings.Join(rows, "\n"))

	var footer string
	if m.dlRunning {
		footer = shortcuts(m.width, "Esc Cancelar", "Ctrl+C Cancelar y salir", "↑↓ Mover")
	} else {
		noticeLine := ""
		if m.dlOpenNotice != "" {
			noticeLine = "\n" + stCyan.Render(clip(m.dlOpenNotice, m.width))
		}
		action := "Esc Volver"
		if m.dlAuthFailed {
			action = "Enter Iniciar sesión"
		}
		footer = shortcuts(m.width, action, "o Abrir carpeta", "↑↓ Mover") + noticeLine
	}

	return lipgloss.JoinVertical(lipgloss.Left, topCard, tableBox, footer)
}

func (m Model) downloadProgress(w int, pct float64, elapsed string) string {
	count := fmt.Sprintf("%d/%d (%.0f%%)", m.dlDone, m.dlTotal, pct)
	if m.dlRunning && m.dlTotal == 0 {
		count = "Preparando…"
	}
	if m.dlRunning && w >= 70 {
		elapsed += fmt.Sprintf("   En paralelo: %d", m.dlWorkers)
	}
	barW := min(36, w-lipgloss.Width(count)-len(elapsed)-8)
	if barW >= 4 {
		count = stHTB.Render(ProgressBar(pct, barW)) + "  " + count
	}
	return edges("  "+count, stBold.Render(elapsed), w)
}
