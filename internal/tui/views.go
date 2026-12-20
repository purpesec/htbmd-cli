package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/config"
)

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

func (m Model) renderHome() string {
	boxW := min(90, max(64, m.width-4))
	innerW := boxW - 4

	acadStatus := stRed.Render("[-] Academy")
	if strings.TrimSpace(m.settings.Cookies) != "" {
		acadStatus = stHTB.Render("[+] Academy OK")
	}
	labsStatus := stDim.Render("[-] HTB Labs")
	if strings.TrimSpace(m.settings.LabsToken) != "" {
		labsStatus = stCyan.Render("[+] HTB Labs OK")
	}
	langTag := m.settings.Lang
	if langTag == "" {
		langTag = "en"
	}
	statusLine := fmt.Sprintf("  %s  %s  %s  PDF: %s  %s  Lang: %s  %s  Out: %s",
		acadStatus, labsStatus,
		stDim.Render("|"), stText.Render(m.pdfEngine),
		stDim.Render("|"), stText.Render(langTag),
		stDim.Render("|"), stDim.Render(Truncate(config.ShortenHome(m.settings.OutputDir), 22)))

	var rows []string
	rows = append(rows, stHTB.Render("  PICK YOUR MODE  ")+stDim.Render("(Flechas / 1-4 / Clic + Enter)"))
	rows = append(rows, stDim.Render("  "+strings.Repeat("-", max(20, innerW-2))))

	titleW := 36
	descW := max(18, innerW-titleW-10)
	for i, item := range homeMenuItems {
		titlePad := fmt.Sprintf("%-*s", titleW, Truncate(item.title, titleW))
		descTxt := Truncate(item.desc, descW)
		if i == m.homeCursor {
			plain := fmt.Sprintf(" > [%s] %s %s", item.key, titlePad, descTxt)
			rows = append(rows, stRowSel.Width(innerW).Render(Truncate(plain, innerW)))
		} else {
			keyStyled := stHTB.Render("[" + item.key + "]")
			if item.key == "0" {
				keyStyled = stDim.Render("[0]")
			}
			rows = append(rows, fmt.Sprintf("   %s %s %s", keyStyled, stBold.Render(titlePad), stDim.Render(descTxt)))
		}
	}

	menuBox := stBoxHTB.Width(boxW).Padding(0, 1).Render(strings.Join(rows, "\n"))

	var out []string
	out = append(out, RenderBanner())
	out = append(out, RenderSubtitle("Own the notes. Track the grind."))
	out = append(out, "")
	out = append(out, statusLine)
	out = append(out, "")
	out = append(out, menuBox)

	if m.cfgLoginRunning {
		out = append(out, "")
		out = append(out, "  "+m.spin.View()+" "+stHTB.Render(m.cfgLoginStatus))
		out = append(out, "  "+stDim.Render("Inicia sesion en la ventana del navegador... [Esc] Cancelar"))
	} else {
		if m.latestVersion != "" {
			out = append(out, "")
			out = append(out, "  "+stCyan.Bold(true).Render("[!] Nueva version v"+m.latestVersion+" disponible")+
				stDim.Render("  ->  ")+stText.Render("npm i -g htb2md@latest"))
		}
		if m.homeNotice != "" {
			out = append(out, "")
			out = append(out, "  "+stYellow.Render(m.homeNotice))
		}
		out = append(out, "")
		out = append(out, "  "+stHTB.Render("[Up/Down]")+stDim.Render(" Mover   ")+
			stHTB.Render("[Enter/Clic]")+stDim.Render(" Abrir   ")+
			stHTB.Render("[1-4]")+stDim.Render(" Acceso rapido   ")+
			stDim.Render("[0/Esc/q] Salir"))
	}
	return strings.Join(out, "\n")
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

func (m Model) renderAreas() string {
	boxW := min(84, max(60, m.width-4))
	innerW := boxW - 4

	header := m.renderDownloadSubnav(3, "  "+stDim.Render("[Enter/Clic] Descargar area  [Esc] Menu"))

	var rows []string
	rows = append(rows, stDim.Render(fmt.Sprintf("   %-16s %-12s %-15s %-12s", "AREA", "TOTAL", "DISPONIBLES", "YA LOCALES")))
	rows = append(rows, stDim.Render("  "+strings.Repeat("-", max(20, innerW-2))))

	for i, area := range bulkAreaOrder {
		mods := m.allModules
		label := "TODAS LAS AREAS"
		if area != "ALL" {
			mods = academy.FilterByArea(m.allModules, area)
			label = area
		}
		tot := len(mods)
		avail, loc := 0, 0
		for _, mod := range mods {
			if academy.IsAvailable(mod) {
				avail++
			}
			if m.localMap[mod.Slug].Any() {
				loc++
			}
		}
		if i == m.areaCursor {
			plain := fmt.Sprintf(" > %-16s %-12s %-15s %-12s",
				label, fmt.Sprintf("%d mods", tot), fmt.Sprintf("%d open/free", avail), fmt.Sprintf("%d local", loc))
			rows = append(rows, stRowSel.Width(innerW).Render(Truncate(plain, innerW)))
		} else {
			lblStyled := stHTB.Render(fmt.Sprintf("%-16s", label))
			if area != "ALL" {
				lblStyled = areaStyle(area).Bold(true).Render(fmt.Sprintf("%-16s", label))
			}
			rows = append(rows, fmt.Sprintf("   %s %s %s %s",
				lblStyled,
				stDim.Render(fmt.Sprintf("%-12s", fmt.Sprintf("%d mods", tot))),
				stGreen.Render(fmt.Sprintf("%-15s", fmt.Sprintf("%d open/free", avail))),
				stCyan.Render(fmt.Sprintf("%-12s", fmt.Sprintf("%d local", loc)))))
		}
	}

	box := stBox.Width(boxW).Padding(0, 1).Render(strings.Join(rows, "\n"))
	note := stDim.Render("  [+] Auto-desbloquea modulos gratis (0c) | [-] Omite modulos de pago | [*] Reanuda saltando locales")
	footer := stDim.Render("  [1/2/3/4] Modulos/Paths/Areas/Progreso  [Up/Down] Mover  [Enter/Clic] Descargar  [Esc] Menu")
	return strings.Join([]string{header, "", box, "", note, footer}, "\n")
}

func (m Model) renderLoading() string {
	var b strings.Builder
	b.WriteString("\n")
	b.WriteString(RenderBanner())
	b.WriteString("\n")
	b.WriteString(RenderSubtitle("Own the notes. Track the grind."))
	b.WriteString("\n\n")
	b.WriteString(fmt.Sprintf("  %s %s\n", m.spin.View(), stText.Render("Sincronizando catalogo de HTB Academy...")))
	b.WriteString(fmt.Sprintf("  %s %s\n", stDim.Render("Config:"), stDim.Render(config.ShortenHome(m.settings.EnvPath))))
	b.WriteString(fmt.Sprintf("  %s %s\n", stDim.Render("Output:"), stDim.Render(config.ShortenHome(m.settings.OutputDir))))
	b.WriteString("\n  " + stDim.Render("[Esc] Volver al menu") + "\n")
	return b.String()
}

func (m Model) renderBrowser() string {
	// Area counts for live pill tabs
	counts := map[string]int{"ALL": 0}
	for _, mod := range m.allModules {
		if m.statusFilter != "" && !m.matchesStatusFilter(mod) {
			continue
		}
		if m.activeDiff != "" && !strings.EqualFold(strings.TrimSpace(mod.Difficulty), m.activeDiff) {
			continue
		}
		counts["ALL"]++
		a := mod.Area
		if a == "" {
			a = "Other"
		}
		counts[a]++
	}

	tabDefs := []struct{ key, lbl, area string }{
		{"F1", "ALL", "ALL"},
		{"F2", "OFF", "Offensive"},
		{"F3", "DEF", "Defensive"},
		{"F4", "GEN", "General"},
		{"F5", "PUR", "Purple"},
		{"F6", "LD", "LetsDefend"},
	}
	var tabParts []string
	for _, t := range tabDefs {
		txt := fmt.Sprintf("%s:%s(%d)", t.key, t.lbl, counts[t.area])
		if strings.EqualFold(m.activeArea, t.area) {
			tabParts = append(tabParts, stTabOn.Render(txt))
		} else {
			tabParts = append(tabParts, stTabOff.Render(txt))
		}
	}

	langTag := m.settings.Lang
	if langTag == "" {
		langTag = "en"
	}
	var fmts []string
	if m.settings.LocalImages {
		fmts = append(fmts, "MD")
	} else {
		fmts = append(fmts, "URL")
	}
	if m.settings.EmbedImages {
		fmts = append(fmts, "EMB")
	}
	if m.settings.GeneratePDF {
		fmts = append(fmts, "PDF")
	}
	flt := ""
	switch m.statusFilter {
	case "avail":
		flt += " " + stGreen.Render("[DISPONIBLES]")
	case "pending":
		flt += " " + stYellow.Render("[PENDIENTES]")
	case "in_progress":
		flt += " " + stCyan.Render("[EN PROGRESO]")
	case "fav":
		flt += " " + stPurple.Render("[FAVORITOS]")
	case "local":
		flt += " " + stHTB.Render("[LOCALES]")
	}
	if m.activeDiff != "" {
		flt += " " + difficultyStyled(m.activeDiff)
	}
	if m.bgSyncing {
		flt += " " + stDim.Render("["+m.spin.View()+" sync]")
	}
	selCount := ""
	if len(m.selectedIDs) > 0 {
		selCount = " " + stHTB.Render(fmt.Sprintf("[SEL:%d]", len(m.selectedIDs)))
	}

	topHeader := m.renderDownloadSubnav(1, "  "+
		stDim.Render(fmt.Sprintf("%s | %s", langTag, strings.Join(fmts, "+")))+flt+selCount)
	tabsLine := strings.Join(tabParts, " ")

	showSide := m.width >= 100
	rightW := 0
	if showSide {
		rightW = min(38, max(32, m.width*33/100))
	}
	leftW := m.width - rightW - 4
	if showSide {
		leftW -= 2
	}
	if leftW < 46 {
		leftW = 46
	}

	// Render scrollable module rows with area + difficulty + status badges
	vh := m.listViewportHeight()
	var listLines []string
	end := min(len(m.rows), m.scrollOffset+vh)
	// Fixed widths: ptr(1)+mark(1)+sp(1)+#id(4)+sp(1)+area(5)+sp(1)+diff(6)+sp(1)+sp(1)+badge(13) = 35
	nameMax := max(16, leftW-36)

	for i := m.scrollOffset; i < end; i++ {
		r := m.rows[i]
		isCur := i == m.cursor
		var line string
		if r.isHeader {
			hdr := fmt.Sprintf("===[ %s ]=== [tot:%d open:%d local:%d] <Enter=dump>",
				strings.ToUpper(r.area), r.areaTot, r.areaAvail, r.areaLocal)
			hdr = Truncate(hdr, leftW-3)
			if isCur {
				line = stRowSel.Width(leftW).Render("> " + hdr)
			} else {
				line = areaStyle(r.area).Bold(true).Render("  " + hdr)
			}
		} else {
			mod := r.mod
			ptr := " "
			if isCur {
				ptr = ">"
			}
			mark := " "
			if m.selectedIDs[moduleKey(mod)] {
				mark = "+"
			}
			idStr := "  -"
			if mod.ID > 0 {
				idStr = fmt.Sprintf("%3d", mod.ID)
			}
			badge := m.moduleBadge(mod)
			shortName := Truncate(mod.Name, nameMax)
			paddedName := fmt.Sprintf("%-*s", nameMax, shortName)
			if isCur {
				plain := fmt.Sprintf("%s%s #%s %s %s %s %s",
					ptr, mark, idStr, academy.AreaShortTag(mod.Area), difficultyPlain(mod.Difficulty), paddedName, badgePlain(mod, m.localMap[mod.Slug].Any()))
				line = stRowSel.Width(leftW).Render(Truncate(plain, leftW))
			} else {
				line = fmt.Sprintf("%s%s %s %s %s %s %s",
					stDim.Render(ptr),
					stHTB.Render(mark),
					stDim.Render("#"+idStr),
					areaStyle(mod.Area).Render(academy.AreaShortTag(mod.Area)),
					difficultyStyled(mod.Difficulty),
					stText.Render(paddedName),
					badge)
			}
		}
		listLines = append(listLines, line)
	}
	for len(listLines) < vh {
		listLines = append(listLines, "")
	}

	searchLine := m.searchInput.View()
	if !m.searchActive {
		if q := strings.TrimSpace(m.searchInput.Value()); q != "" {
			searchLine = stHTB.Render("[/]") + " " + stBold.Render(q) + "  " + stDim.Render("(Esc: limpiar · /: editar)")
		} else {
			searchLine = stDim.Render("[/] Pulsa '/' para buscar por nombre, slug o ID...")
		}
	}

	leftContent := strings.Join([]string{
		searchLine,
		stDim.Render(strings.Repeat("-", max(10, leftW))),
		strings.Join(listLines, "\n"),
	}, "\n")
	leftPane := stBox.Width(leftW).Height(vh + 3).Render(leftContent)

	var body string
	if showSide {
		rightPane := stBox.Width(rightW).Height(vh + 3).Render(m.renderTargetInfo(rightW - 2))
		body = lipgloss.JoinHorizontal(lipgloss.Top, leftPane, " ", rightPane)
	} else {
		body = leftPane
	}

	footer1 := stDim.Render("[1/2/3/4] Modulos/Paths/Areas/Progreso  [/] Buscar  [Enter] Descargar  [o] Carpeta  [w] Web")
	footer2 := stDim.Render("[F1-F6] Area  [d] Dificultad  [f] Estado  [Space] Multi  [r] Sync  [Esc] Menu")
	if m.searchActive {
		footer1 = stHTB.Render("[BUSQUEDA ACTIVA] ") + stDim.Render("Escribe para filtrar  [Up/Down] Mover  [Enter] Fijar  [Esc] Limpiar")
	}
	if m.statusMsg != "" {
		footer2 = stYellow.Render("[*] " + m.statusMsg)
	}

	return lipgloss.JoinVertical(lipgloss.Left, topHeader, tabsLine, body, footer1, footer2)
}

func badgePlain(mod academy.Module, isLocal bool) string {
	prog := ""
	if mod.Progress >= 100 {
		prog = " [100%]"
	} else if mod.Progress > 0 {
		prog = fmt.Sprintf(" [%d%%]", mod.Progress)
	}
	if isLocal {
		return "[LOCAL]" + prog
	}
	if mod.Unlocked || (mod.State != "" && !strings.EqualFold(mod.State, "locked")) {
		return "[OPEN]" + prog
	}
	if mod.CostCubes != nil && *mod.CostCubes == 0 {
		return "[FREE]" + prog
	}
	if mod.CostCubes != nil {
		return fmt.Sprintf("[%dc]", *mod.CostCubes)
	}
	return "[PUB]"
}

func (m Model) moduleBadge(mod academy.Module) string {
	prog := ""
	if mod.Progress >= 100 {
		prog = " " + stGreen.Render("[100%]")
	} else if mod.Progress > 0 {
		prog = " " + stCyan.Render(fmt.Sprintf("[%d%%]", mod.Progress))
	}
	if m.localMap[mod.Slug].Any() {
		return stHTB.Render("[LOCAL]") + prog
	}
	if mod.Unlocked || (mod.State != "" && !strings.EqualFold(mod.State, "locked")) {
		return stGreen.Render("[OPEN] ") + prog
	}
	if mod.CostCubes != nil && *mod.CostCubes == 0 {
		return stYellow.Render("[FREE] ") + prog
	}
	if mod.CostCubes != nil {
		return stDim.Render(fmt.Sprintf("[%dc]", *mod.CostCubes))
	}
	return stDim.Render("[PUB]  ")
}

func (m Model) renderTargetInfo(w int) string {
	if w < 20 {
		w = 20
	}
	sep := stDim.Render(strings.Repeat("-", w))
	if m.cursor < 0 || m.cursor >= len(m.rows) {
		return stHTB.Render("[ TARGET INFO ]") + "\n" + sep + "\n" + stDim.Render("No module selected.")
	}
	row := m.rows[m.cursor]
	if row.isHeader {
		return strings.Join([]string{
			stHTB.Render("[+] BULK DUMP :: " + strings.ToUpper(row.area)),
			sep,
			fmt.Sprintf("%s %d/%d avail (%d local)", stDim.Render("SCOPE :"), row.areaAvail, row.areaTot, row.areaLocal),
			fmt.Sprintf("%s %s/%s/", stDim.Render("DIR   :"), config.ShortenHome(m.settings.OutputDir), row.area),
			"",
			stHTB.Render("[*] <Enter> / Double-Click:"),
			"  Dump all open/free modules",
			"  in " + row.area + " (parallel).",
			"",
			stDim.Render("Auto-unlock (0c): ") + boolStyled(m.settings.AutoUnlock),
			stDim.Render("[-] Skips paid Cubes safely"),
			stDim.Render("[*] Skips existing files"),
			stDim.Render("[+] Out: .md, -embedded, .pdf"),
		}, "\n")
	}

	mod := row.mod
	art := m.localMap[mod.Slug]
	diffFmt := stDim.Render("[----] " + mod.Difficulty)
	switch mod.Difficulty {
	case "Fundamental":
		diffFmt = stGreen.Render("[#---] Fundamental")
	case "Easy":
		diffFmt = stHTB.Render("[##--] Easy")
	case "Medium":
		diffFmt = stYellow.Render("[###-] Medium")
	case "Hard":
		diffFmt = stRed.Render("[####] Hard")
	}

	accessFmt := stDim.Render("[*] PUBLIC")
	if mod.Unlocked || (mod.State != "" && !strings.EqualFold(mod.State, "locked")) {
		accessFmt = stGreen.Render("[+] UNLOCKED")
	} else if mod.CostCubes != nil && *mod.CostCubes == 0 {
		accessFmt = stYellow.Render("[*] FREE (0c)")
	} else if mod.CostCubes != nil {
		accessFmt = stRed.Render(fmt.Sprintf("[-] LOCKED (%dc · skip)", *mod.CostCubes))
	}

	secTxt := ""
	if mod.SectionsCount > 0 {
		secTxt = fmt.Sprintf(" (%d/%d)", mod.CompletedSections, mod.SectionsCount)
	}
	progFmt := stHTB.Render(ProgressBar(float64(mod.Progress), 8)) +
		fmt.Sprintf(" %d%%", mod.Progress) + stDim.Render(secTxt)

	chk := func(ok bool) string {
		if ok {
			return stHTB.Render("[x] saved")
		}
		return stDim.Render("[ ] missing")
	}

	idTxt := "-"
	if mod.ID > 0 {
		idTxt = fmt.Sprintf("#%d", mod.ID)
	}
	shortURL := strings.TrimPrefix(mod.PreviewURL, "https://")
	areaDir := mod.Area
	if areaDir == "" {
		areaDir = "Other"
	}

	return strings.Join([]string{
		stHTB.Render(Truncate(mod.Name, w)),
		sep,
		fmt.Sprintf("%s %s  %s %s", stDim.Render("ID    :"), stBold.Render(idTxt), stDim.Render("AREA:"), stBold.Render(areaDir)),
		fmt.Sprintf("%s %s", stDim.Render("LEVEL :"), diffFmt),
		fmt.Sprintf("%s %s", stDim.Render("ACCESS:"), accessFmt),
		fmt.Sprintf("%s %s", stDim.Render("PROG  :"), progFmt),
		"",
		stBold.Render("LOCAL ARTIFACTS"),
		fmt.Sprintf("  .md + images : %s", chk(art.MD)),
		fmt.Sprintf("  -embedded.md : %s", chk(art.Embedded)),
		fmt.Sprintf("  .pdf         : %s", chk(art.PDF)),
		"",
		stDim.Render("DIR:"),
		"  " + Truncate(config.ShortenHome(m.settings.OutputDir)+"/"+areaDir+"/", w-2),
		"  " + Truncate(mod.Slug+"/", w-2),
		stDim.Render("URL:"),
		"  " + Truncate(shortURL, w-2),
	}, "\n")
}

func (m Model) renderPaths() string {
	w := max(72, m.width-4)
	innerW := w - 2
	vh := max(6, m.height-9)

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

func (m Model) renderConfig() string {
	envPath := m.settings.EnvPath
	if envPath == "" {
		envPath = config.DefaultEnvPath() + " (new)"
	}

	var b strings.Builder
	b.WriteString(RenderBanner() + "\n")
	b.WriteString(RenderSubtitle("Configuration & Settings") + "\n\n")

	browserHint := stDim.Render("no Chromium browser found")
	if m.browserName != "" {
		browserHint = stGreen.Render("Auto Academy + Labs via " + m.browserName + " (Recommended)")
	}

	rows := []string{
		fmt.Sprintf("%s %s", stCyan.Render("Config (.env):"), stBold.Render(envPath)),
		stDim.Render(strings.Repeat("-", 70)),
		fmt.Sprintf("%s Browser Login  : %s", stHTB.Render("[1]"), browserHint),
		fmt.Sprintf("%s Manual Cookie  : %s", stHTB.Render("[2]"), stText.Render(config.MaskCookie(m.settings.Cookies))),
		fmt.Sprintf("%s Idioma         : %s", stHTB.Render("[3]"), stText.Render(config.LangLabel(m.settings.Lang))),
		fmt.Sprintf("%s MD local       : %s", stHTB.Render("[4]"), boolStyled(m.settings.LocalImages)+" (images/)"),
		fmt.Sprintf("%s MD embedded    : %s", stHTB.Render("[5]"), boolStyled(m.settings.EmbedImages)+" (Base64)"),
		fmt.Sprintf("%s PDF            : %s", stHTB.Render("[6]"), boolStyled(m.settings.GeneratePDF)+stDim.Render(" (engine: "+m.pdfEngine+")")),
		fmt.Sprintf("%s Destino        : %s", stHTB.Render("[7]"), stText.Render(config.ShortenHome(m.settings.OutputDir))),
		fmt.Sprintf("%s Workers        : %s", stHTB.Render("[8]"), stText.Render(fmt.Sprintf("%d parallel", m.settings.Workers))),
		fmt.Sprintf("%s HTB Labs Token : %s", stHTB.Render("[9]"), stText.Render(config.MaskToken(m.settings.LabsToken))),
	}

	b.WriteString(stBox.Width(min(78, max(54, m.width-4))).Padding(0, 1).Render(strings.Join(rows, "\n")))
	b.WriteString("\n\n")

	if m.cfgNotice != "" {
		b.WriteString("  " + stYellow.Render(m.cfgNotice) + "\n\n")
	}

	if m.cfgLoginRunning {
		b.WriteString("  " + m.spin.View() + " " + stHTB.Render(m.cfgLoginStatus) + "\n")
		b.WriteString("  " + stDim.Render("Complete login in the browser window. [Esc] Cancel") + "\n")
	} else if m.cfgEditingField != 0 {
		promptTitle := ""
		switch m.cfgEditingField {
		case 2:
			promptTitle = "Paste htb_academy_session, Cookie-Editor JSON, or .env path:"
		case 7:
			promptTitle = "Enter output directory path:"
		case 9:
			promptTitle = "Paste HTB Labs App Token (https://app.hackthebox.com/profile/settings):"
		}
		b.WriteString("  " + stHTB.Render(promptTitle) + "\n")
		b.WriteString("  " + m.cfgInput.View() + "\n")
		b.WriteString("  " + stDim.Render("[Enter] Save   [Esc] Cancel") + "\n")
	} else {
		b.WriteString("  " + stHTB.Render("[1]") + stText.Render(" Browser Login (SSO)   ") +
			stHTB.Render("[Enter/Esc]") + stText.Render(" Volver al Menu   ") +
			stHTB.Render("[2-9]") + stText.Render(" Editar   ") +
			stDim.Render("[Ctrl-C] Salir") + "\n")
	}
	return b.String()
}

func boolStyled(v bool) string {
	if v {
		return stHTB.Render("ON ")
	}
	return stDim.Render("OFF")
}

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
		if m.dlFailed > 0 && m.dlExported == 0 {
			titleTag = stRed.Render("[!] DESCARGA CON ERRORES")
		}
		cardLines = append(cardLines, fmt.Sprintf("  %s  %s  %s",
			titleTag, stDim.Render("·"), stBold.Render(Truncate(m.dlTitle, max(20, innerW-32)))))
		cardLines = append(cardLines, fmt.Sprintf("  %s  %d/%d (100%%)   %s %s",
			stHTB.Render(ProgressBar(100, 24)), m.dlDone, m.dlTotal, stDim.Render("Tiempo total:"), stBold.Render(elapsed)))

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
		footer = stDim.Render("  Descargando en paralelo...  [Up/Down] Desplazar  [Ctrl-C] Cancelar")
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
