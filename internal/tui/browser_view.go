package tui

import (
	"fmt"
	"strings"

	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/config"

	"github.com/charmbracelet/lipgloss"
)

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
