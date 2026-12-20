package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/purpesec/htbmd-cli/internal/auth"
	"github.com/purpesec/htbmd-cli/internal/config"
)

type homeModel struct {
	homeCursor    int
	homeNotice    string
	loginFallback bool
	areaCursor    int
	latestVersion string
}

type homeMenuItem struct {
	key, title, desc string
}

var homeMenuItems = []homeMenuItem{
	{"1", "Iniciar sesión", "Conectar desde el navegador"},
	{"2", "HTB Academy", "Módulos, rutas y progreso"},
	{"3", "HTB Labs", "Máquinas, notas y progreso"},
	{"4", "Configuración", "Cuenta y formato de exportación"},
	{"0", "Salir", "Cerrar HTB2MD"},
}

func (m Model) updateHomeKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := strings.ToLower(msg.String())
	if m.cfgLoginRunning {
		if key == "ctrl+c" || key == "esc" {
			if m.cfgLoginCancel != nil {
				m.cfgLoginCancel()
			}
			if key == "ctrl+c" {
				return m, tea.Quit
			}
			m.cfgLoginStatus = "Cancelando inicio de sesión…"
		}
		return m, nil
	}
	switch key {
	case "ctrl+c", "q", "esc":
		return m, tea.Quit
	case "up", "k":
		m.homeCursor = (m.homeCursor + len(homeMenuItems) - 1) % len(homeMenuItems)
	case "down", "j":
		m.homeCursor = (m.homeCursor + 1) % len(homeMenuItems)
	case "enter", " ":
		return m.executeHomeChoice(m.homeCursor)
	default:
		for i, item := range homeMenuItems {
			if item.key == key {
				m.homeCursor = i
				return m.executeHomeChoice(i)
			}
		}
	}
	return m, nil
}

func (m Model) executeHomeChoice(idx int) (tea.Model, tea.Cmd) {
	m.homeNotice = ""
	m.loginFallback = false
	m.returnScreen = viewHome
	switch homeMenuItems[idx].key {
	case "1":
		cmd := m.startBrowserLogin()
		return m, cmd
	case "2":
		return m.switchDownloadTab(1)
	case "3":
		return m.switchLabsTab(1)
	case "4":
		m.screen = viewConfig
		m.cfgEditingField = 0
		m.cfgNotice = ""
	case "0":
		return m, tea.Quit
	}
	return m, nil
}

func (m Model) formatSummary() string {
	lang := strings.ToUpper(m.settings.Lang)
	if lang == "" {
		lang = "EN"
	}
	formats := []string{"MD"}
	if m.settings.LocalImages {
		formats[0] += "+img"
	}
	if m.settings.EmbedImages {
		formats = append(formats, "Base64")
	}
	if m.settings.GeneratePDF {
		formats = append(formats, "PDF")
	}
	return lang + " · " + strings.Join(formats, " · ")
}

type homeLayout struct {
	width, left, top, menuWidth, firstRow int
	banner, details, side                 bool
}

func (m Model) homeLayout() homeLayout {
	w := min(108, m.width)
	l := homeLayout{width: w, left: (m.width - w) / 2, menuWidth: w}
	l.banner = w >= 58 && m.height >= 22
	l.details = m.height >= 15
	l.side = w >= 94 && l.details
	if l.side {
		l.menuWidth -= 34
	}
	// Heading, menu border, rows, closing border, notice and key hints.
	l.firstRow = 2
	if l.details {
		l.firstRow += 3
	}
	if l.banner {
		l.firstRow += 7
	}
	l.top = max(0, (m.height-l.firstRow-len(homeMenuItems)-3)/2)
	l.firstRow += l.top
	return l
}

func (m Model) renderHome() string {
	l := m.homeLayout()
	w := l.width
	title := stHTB.Render("HTB") + stCyan.Bold(true).Render("2") + stHTB.Render("MD")
	var lines []string
	if l.banner {
		lines = append(lines, lipgloss.PlaceHorizontal(w, lipgloss.Center, RenderBanner()), "")
		title = stBold.Render("Inicio")
	}
	version := stDim.Render(appVersion+"  ·  ") + stPurple.Render("purpe")
	lines = append(lines, edges(title, version, w))
	academy, labs := m.academyStatus(), "sin token"
	if strings.TrimSpace(m.settings.LabsToken) != "" {
		labs = "con token"
	}
	if l.details {
		accounts := stHTB.Render("Academy ") + stText.Render(academy) + "   " + stCyan.Render("Labs ") + stText.Render(labs)
		if !l.side && w >= 68 {
			accounts = edges(accounts, stDim.Render(m.formatSummary()), w)
		}
		lines = append(lines, accounts)
	}
	inner := l.menuWidth - 4
	var rows []string
	if l.details {
		rows = append(rows, stDim.Render("  ACCESOS"), rule(inner))
	}
	for i, item := range homeMenuItems {
		label := "[" + item.key + "] " + item.title
		desc := ""
		if inner >= 54 {
			desc = clip(item.desc, inner-23)
			label = cell(label, 21)
		}
		if i == m.homeCursor {
			rows = append(rows, stRowSel.Render(cell("› "+label+desc, inner)))
		} else {
			rows = append(rows, "  "+stText.Render(label)+stDim.Render(desc))
		}
	}
	menu := stBoxHTB.Width(l.menuWidth-2).Padding(0, 1).Render(strings.Join(rows, "\n"))
	if l.side {
		const sideW = 29
		count := fmt.Sprintf("%d módulos", len(m.allModules))
		if m.bgSyncing {
			count = m.spin.View() + " Sincronizando"
		}
		info := []string{
			stCyan.Bold(true).Render("BIBLIOTECA"), rule(sideW),
			edges(stDim.Render("Catálogo"), count, sideW),
			edges(stDim.Render("Locales"), fmt.Sprint(len(m.localMap)), sideW),
			"", stText.Render(clip(m.formatSummary(), sideW)),
			stDim.Render(clip(config.ShortenHome(m.settings.OutputDir), sideW)),
		}
		panel := stBox.Width(sideW+2).Padding(0, 1).Render(strings.Join(info, "\n"))
		menu = lipgloss.JoinHorizontal(lipgloss.Top, menu, " ", panel)
	}
	lines = append(lines, menu)
	notice := stDim.Render(homeMenuItems[m.homeCursor].desc)
	footer := shortcuts(w, "↑↓ Mover", "Enter Abrir", "Esc Salir", "1–4 Acceso directo")
	switch {
	case m.cfgLoginRunning:
		notice = m.spin.View() + " " + stText.Render(m.cfgLoginStatus)
		footer = shortcuts(w, "Esc Cancelar") + stDim.Render("   Continúa en el navegador")
	case m.loginFallback:
		hint := "El navegador no se abrió aquí. Iniciar sesión en tu PC no conecta la herramienta."
		if w < lipgloss.Width(hint) {
			hint = "El acceso en tu PC no conecta la app."
		}
		lines = append(lines, stYellow.Render(hint))
		notice = stCyan.Underline(true).Render(auth.AcademyLoginURL)
		footer = shortcuts(w, "[4] Configuración → [2] Cookie Academy", "Esc Salir")
		if m.forcePublic {
			footer = stYellow.Render("Modo público: reinicia sin -public.")
		}
	case m.homeNotice != "":
		notice = stYellow.Render(m.homeNotice)
	case m.latestVersion != "":
		notice = stCyan.Render("Nueva versión v"+m.latestVersion) + stDim.Render("  ·  npm i -g htb2md@latest")
	case w >= 58:
		notice = ""
	}
	lines = append(lines, clip(notice, w), clip(footer, w))
	return strings.Repeat("\n", l.top) + lipgloss.NewStyle().PaddingLeft(l.left).Render(strings.Join(lines, "\n"))
}

// A stored cookie or a cached catalogue alone cannot confirm a live session.
func (m Model) academyStatus() string {
	switch {
	case m.forcePublic:
		return "público"
	case strings.TrimSpace(m.settings.Cookies) == "":
		return "sin cookie"
	case m.bgSyncing:
		return "consultando"
	case !m.syncedOnce || m.errMsg != "":
		return "sin verificar"
	case !m.usedAuth:
		return "solo público"
	default:
		return "con sesión"
	}
}

func (m Model) renderLoading() string {
	return strings.Join([]string{
		stHTB.Render("HTB ACADEMY"), "",
		m.spin.View() + " " + stText.Render("Sincronizando catálogo…"),
		clip(stDim.Render(config.ShortenHome(m.settings.OutputDir)), m.width), "",
		shortcuts(m.width, "Esc Volver"),
	}, "\n")
}
