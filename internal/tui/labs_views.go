package tui

import (
	"fmt"
	"strings"

	"github.com/purpesec/htbmd-cli/internal/labs"

	"github.com/charmbracelet/lipgloss"
)

func osShortTag(osName string) string {
	switch strings.ToLower(strings.TrimSpace(osName)) {
	case "linux":
		return "[LNX]"
	case "windows":
		return "[WIN]"
	case "openbsd", "freebsd":
		return "[BSD]"
	case "android":
		return "[AND]"
	default:
		return "[OTR]"
	}
}

func osStyledTag(osName string) string {
	tag := osShortTag(osName)
	switch tag {
	case "[LNX]":
		return stYellow.Render(tag)
	case "[WIN]":
		return stCyan.Render(tag)
	case "[BSD]":
		return stPurple.Render(tag)
	default:
		return stDim.Render(tag)
	}
}

func (m Model) labsScopeCounts() (all, sp, active, retired int) {
	q := strings.ToLower(strings.TrimSpace(m.labsSearch.Value()))
	for _, mc := range m.labsMachines {
		if !m.matchesLabsNonScopeFilters(mc, q) {
			continue
		}
		all++
		switch {
		case mc.IsStartingPoint:
			sp++
		case mc.Retired:
			retired++
		default:
			active++
		}
	}
	return all, sp, active, retired
}

type labsCatTab struct {
	scope string
	label string
}

func (m Model) labsCategoryTabs() []labsCatTab {
	if m.width < 50 {
		return []labsCatTab{{"", "F1"}, {"sp", "F2"}, {"active", "F3"}, {"retired", "F4"}}
	}
	if m.width < 76 {
		return []labsCatTab{{"", "F1 Todas"}, {"sp", "F2 SP"}, {"active", "F3 Activas"}, {"retired", "F4 Ret."}}
	}
	all, sp, active, retired := m.labsScopeCounts()
	return []labsCatTab{
		{"", fmt.Sprintf("F1:Todas (%d)", all)},
		{"sp", fmt.Sprintf("F2:Start-Pt (%d)", sp)},
		{"active", fmt.Sprintf("F3:Activas (%d)", active)},
		{"retired", fmt.Sprintf("F4:Retiradas (%d)", retired)},
	}
}

func (m Model) labsCategoryBar() tabBar {
	categories := m.labsCategoryTabs()
	active := 1
	labels := make([]string, len(categories))
	for i, t := range categories {
		labels[i] = t.label
		if m.labsScope == t.scope {
			active = i + 1
		}
	}
	bar := tabs("", labels, active, stSubTabOn)
	if m.width < 50 {
		bar.text += "  " + []string{"Todas", "Starting Point", "Activas", "Retiradas"}[active-1]
	}
	return bar
}

func (m Model) renderLabsCategoryBar(filterPills []string) string {
	bar := m.labsCategoryBar().text
	if len(filterPills) > 0 {
		bar += "  " + stDim.Render("│") + " " + strings.Join(filterPills, " ")
	}
	return clip(bar, m.width)
}

func (m Model) detectLabsCatClick(x int) (string, bool) {
	if idx := m.labsCategoryBar().hit(x); idx > 0 {
		return m.labsCategoryTabs()[idx-1].scope, true
	}
	return "", false
}

func machineStateBadge(mc labs.Machine) (plain string, styled string) {
	if mc.IsStartingPoint {
		switch mc.TierNum {
		case 0:
			return "[T0 ]", stCyan.Bold(true).Render("[T0 ]")
		case 1:
			return "[T1 ]", stHTB.Render("[T1 ]")
		default:
			return "[T2 ]", stPurple.Render("[T2 ]")
		}
	}
	if mc.Retired {
		return "[RET]", stDim.Render("[RET]")
	}
	return "[ACT]", stGreen.Render("[ACT]")
}

func (m Model) renderLabsMachines() string {
	var pills []string
	if m.labsDiff != "" {
		pills = append(pills, difficultyStyled(m.labsDiff))
	}
	if m.labsOS != "" {
		pills = append(pills, stCyan.Render("["+m.labsOS+"]"))
	}
	switch m.labsFilter {
	case "pwned":
		pills = append(pills, stGreen.Render("[PWNED]"))
	case "pending":
		pills = append(pills, stYellow.Render("[PENDIENTES]"))
	case "writeup":
		pills = append(pills, stPurple.Render("[CON WRITEUP]"))
	}
	statusExtra := ""
	if m.labsWorking {
		statusExtra = "  " + stHTB.Render("["+m.spin.View()+" workspace+vpn]")
	} else if m.labsBgSyncing {
		statusExtra = "  " + stDim.Render("["+m.spin.View()+" sync]")
	}
	header := m.renderLabsSubnav(1, statusExtra)
	catBar := m.renderLabsCategoryBar(pills)

	if m.labsLoading {
		return header + "\n" + catBar + "\n\n  " + m.spin.View() + " Cargando máquinas…"
	}

	rightW := m.labsMachinesSidebarWidth()
	showSide := rightW > 0
	leftW := m.labsMachinesListWidth()

	vh := m.labsListHeight()

	// Fixed row columns: ptr(2)+state(5)+sp(1)+os(5)+sp(1)+diff(6)+sp(1)+name(nameMax)+sp(1)+badges(16) = 38 + nameMax
	nameMax := max(14, leftW-40)

	var listLines []string
	end := min(len(m.labsFiltered), m.labsScroll+vh)
	for i := m.labsScroll; i < end; i++ {
		mc := m.labsFiltered[i]
		isCur := i == m.labsCursor
		stPlain, stStyled := machineStateBadge(mc)

		wu, hasWU := labs.ResolveMachineWriteup(mc, m.creatorCatalog, m.writeups)
		var bPlainParts []string
		var bStyledParts []string
		if mc.RootOwned {
			bPlainParts = append(bPlainParts, "[PWN]")
			bStyledParts = append(bStyledParts, stHTB.Render("[PWN]"))
		} else if mc.UserOwned {
			bPlainParts = append(bPlainParts, "[USR]")
			bStyledParts = append(bStyledParts, stYellow.Render("[USR]"))
		}
		if hasWU && wu.BlogURL != "" {
			if wu.OfficialHTB {
				bPlainParts = append(bPlainParts, "[HTB]")
				bStyledParts = append(bStyledParts, stCyan.Render("[HTB]"))
			} else {
				bPlainParts = append(bPlainParts, "[BLG]")
				bStyledParts = append(bStyledParts, stPurple.Render("[BLG]"))
			}
		}
		if hasWU && wu.YouTubeURL != "" {
			bPlainParts = append(bPlainParts, "[YT]")
			bStyledParts = append(bStyledParts, stRed.Render("[YT]"))
		}
		namePad := cell(mc.Name, nameMax)

		if leftW < 54 {
			entry := edges(" "+mc.Name, osShortTag(mc.OS)+" "+difficultyPlain(mc.Difficulty), leftW-2)
			if isCur {
				listLines = append(listLines, stRowSel.Render("›"+entry+" "))
			} else {
				listLines = append(listLines, " "+entry)
			}
		} else if isCur {
			plain := fmt.Sprintf("› %s %s %s %s %s",
				stPlain, osShortTag(mc.OS), difficultyPlain(mc.Difficulty), namePad, strings.Join(bPlainParts, ""))
			listLines = append(listLines, stRowSel.Render(cell(plain, leftW)))
		} else {
			listLines = append(listLines, fmt.Sprintf("  %s %s %s %s %s",
				stStyled, osStyledTag(mc.OS), difficultyStyled(mc.Difficulty), stText.Render(namePad), strings.Join(bStyledParts, "")))
		}
	}
	if len(m.labsFiltered) == 0 {
		listLines = append(listLines, stDim.Render(" Sin máquinas con estos filtros."))
	}
	for len(listLines) < vh {
		listLines = append(listLines, "")
	}

	for i := range listLines {
		listLines[i] = clip(listLines[i], leftW)
	}
	leftBox := stBox.Width(leftW).Height(vh + 2).Render(strings.Join([]string{
		searchLine(m.labsSearch, m.labsSearchActive, "Buscar máquina, SO o etiqueta", "", leftW),
		rule(leftW),
		strings.Join(listLines, "\n"),
	}, "\n"))

	var body string
	if showSide {
		card := strings.Split(m.renderMachineCard(rightW-2), "\n")
		card = card[:min(len(card), vh+2)]
		for i := range card {
			card[i] = clip(card[i], rightW-2)
		}
		rightBox := stBox.Width(rightW).Height(vh+2).Padding(0, 1).Render(strings.Join(card, "\n"))
		body = lipgloss.JoinHorizontal(lipgloss.Top, leftBox, " ", rightBox)
	} else {
		body = leftBox
	}

	parts := []string{header, catBar, body}
	if m.wuEditingStep != 0 {
		parts = append(parts, m.renderWriteupEditorBox(m.width-2))
	} else {
		footerW := max(40, m.width-2)
		footer1 := renderShortcutLine("ACCIONES", [][2]string{
			{"[Enter]", "Abrir"},
			{"[b]", "Writeup"},
			{"[m]", "Academy"},
			{"[w]", "Web HTB"},
			{"[Esc]", "Menu"},
		}, footerW)
		footer2 := renderShortcutLine("FILTROS", [][2]string{
			{"[/]", "Buscar"},
			{"[d]", "Nivel"},
			{"[s]", "SO"},
			{"[f]", "Estado"},
			{"[l]", "Enlazar"},
			{"[e]", "Portafolio"},
		}, footerW)
		if m.labsSearchActive {
			footer1 = renderShortcutLine("BUSQUEDA", [][2]string{
				{"[Up/Down]", "Mover"},
				{"[Enter]", "Fijar"},
				{"[Esc]", "Limpiar"},
			}, footerW)
		}
		if m.labsNotice != "" {
			footer2 = lipgloss.NewStyle().MaxWidth(footerW).Render(" " + stCyan.Render(Truncate(m.labsNotice, max(20, footerW-2))))
		}
		parts = append(parts, footer1, footer2)
	}
	return lipgloss.JoinVertical(lipgloss.Left, parts...)
}

func renderShortcutLine(group string, items [][2]string, maxW int) string {
	var parts []string
	for _, it := range items {
		parts = append(parts, strings.Trim(it[0], "[]")+" "+it[1])
	}
	if maxW < 86 {
		return shortcuts(maxW, parts...)
	}
	return stBold.Render(cell(group, 11)) + shortcuts(maxW-11, parts...)
}

func (m Model) labsMachinesSidebarWidth() int {
	if m.width < 100 || m.height < 24 || m.wuEditingStep != 0 {
		return 0
	}
	return min(44, max(36, m.width*36/100))
}

func (m Model) labsMachinesListWidth() int {
	right := m.labsMachinesSidebarWidth()
	if right == 0 {
		return max(1, m.width-2)
	}
	return m.width - right - 5
}

func cardSectionHeader(title, shortcut string, w int) []string {
	titleW := lipgloss.Width(title)
	shortW := lipgloss.Width(shortcut)
	gap := max(1, w-titleW-shortW)
	hdr := stBold.Render(title) + strings.Repeat(" ", gap) + stDim.Render(shortcut)
	rule := stDim.Render(strings.Repeat("─", max(10, w)))
	return []string{hdr, rule}
}

func (m Model) renderMachineCard(w int) string {
	if m.labsCursor < 0 || m.labsCursor >= len(m.labsFiltered) {
		return stDim.Render("Selecciona una maquina.")
	}
	mc := m.labsFiltered[m.labsCursor]
	wu, hasWU := labs.ResolveMachineWriteup(mc, m.creatorCatalog, m.writeups)
	rule := stDim.Render(strings.Repeat("─", max(10, w)))

	statePlain := "ACTIVE"
	stateTxt := stGreen.Render(statePlain)
	if mc.IsStartingPoint {
		statePlain = "SP · " + mc.Tier
		stateTxt = stCyan.Bold(true).Render(statePlain)
	} else if mc.Retired {
		statePlain = "RETIRED"
		stateTxt = stDim.Render(statePlain)
	}

	idStr := fmt.Sprintf("#%d", mc.ID)
	if mc.ID <= 0 {
		idStr = "sync..."
	}
	nameMax := max(8, w-lipgloss.Width(statePlain)-len(idStr)-2)
	namePlain := Truncate(mc.Name, nameMax)
	hdrGap := max(1, w-lipgloss.Width(namePlain)-1-len(idStr)-lipgloss.Width(statePlain))
	topLine := stHTB.Render(namePlain) + " " + stDim.Render(idStr) + strings.Repeat(" ", hdrGap) + stateTxt

	osPlain := Truncate(mc.OS, 11)
	osCol := stBold.Render(fmt.Sprintf("%-11s", osPlain))
	rowOS := fmt.Sprintf("%s %s %s %s",
		stDim.Render("SO    "), osCol, stDim.Render("Nivel "), difficultyStyled(mc.Difficulty))

	userPlain := "[ ] User"
	userStyled := stDim.Render(userPlain)
	if mc.UserOwned {
		userPlain = "[x] User"
		userStyled = stHTB.Render(userPlain)
	}
	rootStyled := stDim.Render("[ ] Root")
	if mc.RootOwned {
		rootStyled = stHTB.Render("[x] Root")
	}
	rowOwns := fmt.Sprintf("%s %s%s %s",
		stDim.Render("Owns  "), userStyled, strings.Repeat(" ", max(1, 11-len(userPlain))), rootStyled)

	vpnStyled := stGreen.Bold(true).Render("labs (.ovpn Maquinas)")
	if labs.MachineVPNProduct(mc) == labs.VPNProductStartingPoint {
		vpnStyled = stCyan.Bold(true).Render("starting_point (.ovpn)")
	}
	rowVPN := fmt.Sprintf("%s %s", stDim.Render("VPN   "), vpnStyled)

	intel, hasIntel := m.intelForMachine(mc)
	tagsTxt := ""
	if hasWU && len(wu.Tags) > 0 {
		tagsTxt = strings.Join(wu.Tags, " · ")
	} else if hasIntel && len(intel.Tags) > 0 {
		tagsTxt = strings.Join(intel.Tags, " · ")
	}
	var rowTags string
	if tagsTxt != "" {
		rowTags = fmt.Sprintf("%s %s", stDim.Render("Tags  "), stCyan.Render(Truncate(tagsTxt, max(10, w-7))))
	}

	var modLines []string
	switch {
	case hasIntel && len(intel.Modules) > 0:
		limit := min(3, len(intel.Modules))
		for i := 0; i < limit; i++ {
			ref := intel.Modules[i]
			bPlain, bStyled := m.academyModuleStatusBadgePair(ref.ID)
			idPad := fmt.Sprintf("#%-3d", ref.ID)
			if bPlain == "" {
				nMax := max(10, w-7)
				modLines = append(modLines, fmt.Sprintf("  %s %s", stCyan.Render(idPad), stText.Render(Truncate(ref.Name, nMax))))
			} else {
				nMax := max(10, w-8-lipgloss.Width(bPlain))
				nPad := fmt.Sprintf("%-*s", nMax, Truncate(ref.Name, nMax))
				modLines = append(modLines, fmt.Sprintf("  %s %s %s", stCyan.Render(idPad), stText.Render(nPad), bStyled))
			}
		}
	case hasIntel && intel.Source == "active-hidden":
		modLines = append(modLines, "  "+stDim.Render("(oculto por HTB · maquina activa)"))
	case m.machineIntelBusy[machineIntelKey(mc.Name)]:
		modLines = append(modLines, "  "+stDim.Render(m.spin.View()+" consultando HTB Academy..."))
	default:
		modLines = append(modLines, "  "+stDim.Render("(sin modulos asociados en HTB)"))
	}

	var resourceLines []string
	if hasWU && wu.BlogURL != "" {
		if wu.OfficialHTB {
			resourceLines = append(resourceLines,
				fmt.Sprintf("%s %s", stDim.Render("[b] Writeup "), stCyan.Render(Truncate("HTB Oficial (PDF/Web)", max(10, w-12)))),
				"  "+stDim.Render(Truncate(strings.TrimPrefix(wu.BlogURL, "https://"), max(12, w-2))),
			)
		} else {
			resourceLines = append(resourceLines,
				fmt.Sprintf("%s %s", stDim.Render("[b] Writeup "), stPurple.Render("Blog")),
				"  "+stPurple.Render(Truncate(wu.BlogURL, max(12, w-2))),
			)
		}
	} else {
		resourceLines = append(resourceLines, fmt.Sprintf("%s %s", stDim.Render("[b] Writeup "), stDim.Render("— (sin writeup · activa)")))
	}
	if hasWU && wu.YouTubeURL != "" {
		resourceLines = append(resourceLines, fmt.Sprintf("%s %s", stDim.Render("[y] YouTube "), stRed.Render(Truncate(wu.YouTubeURL, max(10, w-12)))))
	} else {
		resourceLines = append(resourceLines, fmt.Sprintf("%s %s", stDim.Render("[y] YouTube "), stDim.Render("— (proximamente)")))
	}

	card := []string{
		topLine,
		rule,
		rowOS,
	}
	if mc.Points > 0 || mc.Star > 0 {
		ptsPlain := Truncate(fmt.Sprintf("%d pts", mc.Points), 11)
		ptsCol := stText.Render(fmt.Sprintf("%-11s", ptsPlain))
		card = append(card, fmt.Sprintf("%s %s %s %s",
			stDim.Render("Pts   "), ptsCol, stDim.Render("Star  "), stText.Render(fmt.Sprintf("%.1f/5", mc.Star))))
	}
	card = append(card, rowOwns, rowVPN)
	if rowTags != "" {
		card = append(card, rowTags)
	}
	card = append(card,
		"",
		stHTB.Render(Truncate("▶ [Enter] Panel VPN + Enumerar", w)),
		"",
	)
	card = append(card, cardSectionHeader("MÓDULOS ACADEMY", "[m]", w)...)
	card = append(card, modLines...)
	card = append(card, "")
	card = append(card, cardSectionHeader("RECURSOS", "[l]", w)...)
	card = append(card, resourceLines...)
	return strings.Join(card, "\n")
}
