package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/config"
)

func (m Model) renderDownload() string {
	w := max(72, m.width-4)
	innerW := w - 4

	pct := 0.0
	if m.dlTotal > 0 {
		pct = float64(m.dlDone) * 100.0 / float64(m.dlTotal)
	}
	elapsedDur := time.Since(m.dlStartedAt)
	if !m.dlRunning && !m.dlFinishedAt.IsZero() {
		elapsedDur = m.dlFinishedAt.Sub(m.dlStartedAt)
	}
	elapsed := FormatDurationMMSS(elapsedDur)

	// --- Top Progress / Summary Card ---
	var cardLines []string
	if m.dlRunning {
		cardLines = append(cardLines, fmt.Sprintf("  %s %s  %s  %s",
			m.spin.View(), stHTB.Render("DESCARGANDO..."), stDim.Render("·"), stBold.Render(Truncate(m.dlTitle, max(20, innerW-24)))))
		cardLines = append(cardLines, fmt.Sprintf("  %s  %d/%d (%3.0f%%)   %s %s   %s %d",
			stHTB.Render(ProgressBar(pct, 24)), m.dlDone, m.dlTotal, pct,
			stDim.Render("Tiempo:"), elapsed, stDim.Render("Workers:"), m.dlWorkers))
		active := m.sortedActiveStages()
		if active == "" {
			active = "Preparando descarga..."
		}
		cardLines = append(cardLines, "  "+stDim.Render("En curso: ")+stCyan.Render(Truncate(active, max(20, innerW-12))))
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
			titleTag, stDim.Render("·"), stBold.Render(Truncate(m.dlTitle, max(20, innerW-32)))))
		cardLines = append(cardLines, fmt.Sprintf("  %s  %d/%d (%.0f%%)   %s %s",
			stHTB.Render(ProgressBar(pct, 24)), m.dlDone, m.dlTotal, pct, stDim.Render("Tiempo total:"), stBold.Render(elapsed)))

		errStyled := stGreen.Render("0")
		if m.dlFailed > 0 {
			errStyled = stRed.Render(fmt.Sprintf("%d", m.dlFailed))
		}
		unlockTxt := ""
		if m.dlUnlocked > 0 {
			unlockTxt = stYellow.Render(fmt.Sprintf(" (%d gratis desbloqueados)", m.dlUnlocked))
		}
		cardLines = append(cardLines, fmt.Sprintf("  %s %s%s  %s  %s %s  %s  %s %s  %s  %s %s",
			stDim.Render("Exportados:"), stHTB.Render(fmt.Sprintf("%d", m.dlExported)), unlockTxt,
			stDim.Render("·"), stDim.Render("Locales:"), stCyan.Render(fmt.Sprintf("%d", m.dlExisted)),
			stDim.Render("·"), stDim.Render("Omitidos:"), stYellow.Render(fmt.Sprintf("%d", m.dlPaid+m.dlPreSkipped)),
			stDim.Render("·"), stDim.Render("Errores:"), errStyled))
		cardLines = append(cardLines, "  "+stDim.Render("Carpeta: ")+stBold.Render(Truncate(config.ShortenHome(m.dlTargetDir()), max(20, innerW-11))))
	}

	topCard := stBox.Width(w).Padding(0, 1).Render(strings.Join(cardLines, "\n"))
	if !m.dlRunning {
		topCard = stBoxHTB.Width(w).Padding(0, 1).Render(strings.Join(cardLines, "\n"))
	}

	// --- Clean Non-Wrapping Results Table ---
	vis := max(6, m.height-14)
	start := m.dlScroll
	if start > len(m.dlRows) {
		start = len(m.dlRows)
	}
	end := min(len(m.dlRows), start+vis)

	// Exact fixed column budget so NO row can ever wrap:
	// "  "(2) + status(6) + " "(1) + #id(4) + " "(1) + area(5) + " "(1) + title(titleMax) + " "(1) + secc(4) + "  "(2) + files(10) + "  "(2) + time(6) = 45 + titleMax
	titleMax := max(14, innerW-46)
	colHdr := fmt.Sprintf("  %-6s %-4s %-5s %-*s %4s  %-10s  %6s",
		"ESTADO", "ID", "AREA", titleMax, "MODULO", "SECC", "ARCHIVOS", "TIEMPO")

	var rows []string
	rows = append(rows, stDim.Render(Truncate(colHdr, innerW)))
	rows = append(rows, stDim.Render("  "+strings.Repeat("-", max(20, innerW-2))))

	if len(m.dlRows) == 0 && m.dlRunning {
		rows = append(rows, "")
		rows = append(rows, "  "+m.spin.View()+" "+stDim.Render("Esperando primer modulo completado..."))
	} else {
		for _, r := range m.dlRows[start:end] {
			idTxt := stDim.Render(fmt.Sprintf("#%3s", r.moduleID))
			areaTxt := areaStyle(r.area).Render(academy.AreaShortTag(r.area))
			titlePad := stText.Render(fmt.Sprintf("%-*s", titleMax, Truncate(r.title, titleMax)))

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
				rows = append(rows, fmt.Sprintf("  %s %s %s %s %s  %s  %s",
					stHTB.Render("[OK  ]"), idTxt, areaTxt, titlePad,
					stDim.Render(fmt.Sprintf("%4d", r.sections)),
					filesStyled,
					stDim.Render(fmt.Sprintf("%5.1fs", r.durSeconds))))

				// For single-module export, show clean human-readable output checklist
				if m.dlTotal == 1 {
					rows = append(rows, "")
					rows = append(rows, "  "+stBold.Render("Archivos guardados:"))
					rows = append(rows, "    "+stHTB.Render("[x]")+" "+stText.Render(r.title+".md")+" "+stDim.Render("+ images/"))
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
				rows = append(rows, fmt.Sprintf("  %s %s %s %s %s",
					stCyan.Render("[SKIP]"), idTxt, areaTxt, titlePad,
					stDim.Render("ya descargado en local")))
			case "PAID":
				rows = append(rows, fmt.Sprintf("  %s %s %s %s %s",
					stYellow.Render("[PAGO]"), idTxt, areaTxt, titlePad,
					stDim.Render(fmt.Sprintf("requiere %d Cubes (omitido)", r.cubes))))
			case "ERR":
				rows = append(rows, fmt.Sprintf("  %s %s %s",
					stRed.Render("[ERR ]"), idTxt, stRed.Render(Truncate(r.errMsg, max(20, innerW-16)))))
			}
		}
	}

	// Compact height so there isn't a huge empty void for 1-module downloads
	minRows := min(vis, max(8, len(rows)+1))
	for len(rows) < minRows {
		rows = append(rows, "")
	}

	tableBox := stBox.Width(w).Padding(0, 1).Render(strings.Join(rows, "\n"))

	var footer string
	if m.dlRunning {
		footer = stDim.Render("  [Up/Down] Desplazar  [Esc] Cancelar descarga  [Ctrl-C] Cancelar y salir")
	} else {
		noticeLine := ""
		if m.dlOpenNotice != "" {
			noticeLine = "\n  " + stCyan.Render(m.dlOpenNotice)
		}
		footer = "  " + stHTB.Render("[Enter / Esc]") + stText.Render(" Volver   ") +
			stHTB.Render("[o]") + stText.Render(" Abrir carpeta   ") +
			stDim.Render("[Up/Down] Desplazar") + noticeLine
	}

	return lipgloss.JoinVertical(lipgloss.Left, topCard, tableBox, footer)
}
