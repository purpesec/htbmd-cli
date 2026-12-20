package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/config"
)

type homeModel struct {
	homeCursor    int
	homeNotice    string
	areaCursor    int
	latestVersion string
}

type homeMenuItem struct {
	key   string
	title string
	desc  string
}

var homeMenuItems = []homeMenuItem{
	{"1", "Iniciar sesion HTB (SSO)", "Login en navegador -> Academy + Labs"},
	{"2", "HTB Academy", "Modulos, Paths, Areas y Progreso"},
	{"3", "HTB Labs", "Starting Point, Maquinas, VPN y Writeups"},
	{"4", "Configuracion (.env)", "Cookie manual, idioma, PDF, workers"},
	{"0", "Salir", "Cerrar htb2md"},
}

var bulkAreaOrder = []string{"Offensive", "Defensive", "General", "Purple", "LetsDefend", "ALL"}

func (m Model) updateHomeKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.cfgLoginRunning {
		switch strings.ToLower(msg.String()) {
		case "ctrl+c":
			if m.cfgLoginCancel != nil {
				m.cfgLoginCancel()
			}
			return m, tea.Quit
		case "esc":
			if m.cfgLoginCancel != nil {
				m.cfgLoginCancel()
			}
			m.cfgLoginStatus = "Cancelando login en navegador..."
			return m, nil
		}
		return m, nil
	}

	switch strings.ToLower(msg.String()) {
	case "ctrl+c", "q", "esc":
		return m, tea.Quit
	case "up", "k":
		if m.homeCursor > 0 {
			m.homeCursor--
		} else {
			m.homeCursor = len(homeMenuItems) - 1
		}
		return m, nil
	case "down", "j":
		m.homeCursor = (m.homeCursor + 1) % len(homeMenuItems)
		return m, nil
	case "enter", " ":
		return m.executeHomeChoice(m.homeCursor)
	case "1":
		m.homeCursor = 0
		return m.executeHomeChoice(0)
	case "2":
		m.homeCursor = 1
		return m.executeHomeChoice(1)
	case "3":
		m.homeCursor = 2
		return m.executeHomeChoice(2)
	case "4":
		m.homeCursor = 3
		return m.executeHomeChoice(3)
	case "0":
		return m, tea.Quit
	}
	return m, nil
}

func (m Model) executeHomeChoice(idx int) (tea.Model, tea.Cmd) {
	m.homeNotice = ""
	switch idx {
	case 0: // [1] Iniciar sesion HTB (SSO)
		cmd := m.startBrowserLogin()
		return m, cmd

	case 1: // [2] HTB Academy
		m.returnScreen = viewHome
		return m.switchDownloadTab(1)

	case 2: // [3] HTB Labs
		m.returnScreen = viewHome
		return m.switchLabsTab(1)

	case 3: // [4] Configuracion (.env)
		m.returnScreen = viewHome
		m.screen = viewConfig
		m.cfgEditingField = 0
		m.cfgNotice = ""
		return m, nil

	case 4: // [0] Salir
		return m, tea.Quit
	}
	return m, nil
}

func (m Model) updateAreasKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch strings.ToLower(msg.String()) {
	case "ctrl+c":
		return m, tea.Quit
	case "esc", "q":
		m.exitAcademyToReturnScreen()
		return m, nil
	case "1":
		return m.switchDownloadTab(1)
	case "2":
		return m.switchDownloadTab(2)
	case "3":
		return m.switchDownloadTab(3)
	case "4":
		return m.switchDownloadTab(4)
	case "up", "k":
		if m.areaCursor > 0 {
			m.areaCursor--
		} else {
			m.areaCursor = len(bulkAreaOrder) - 1
		}
		return m, nil
	case "down", "j":
		m.areaCursor = (m.areaCursor + 1) % len(bulkAreaOrder)
		return m, nil
	case "enter", " ":
		return m.startAreaBulkExport(bulkAreaOrder[m.areaCursor])
	}
	return m, nil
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
