package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/purpesec/htbmd-cli/internal/auth"
	"github.com/purpesec/htbmd-cli/internal/config"
)

type settingsModel struct {
	cfgEditingField int // 0 = menu, 2 = cookie, 7 = output, 9 = labs token
	cfgInput        textinput.Model
	cfgNotice       string
	cfgLoginRunning bool
	cfgLoginStatus  string
	cfgLoginCh      chan loginEventMsg
	cfgLoginCancel  context.CancelFunc
	browserName     string
	browserErr      error
}

func (m *Model) persistSettings(next config.Settings) bool {
	path, err := config.Save(next)
	if err != nil {
		m.cfgNotice = "[!] No se pudo guardar: " + err.Error()
		return false
	}
	if next.Cookies != m.settings.Cookies || next.LabsToken != m.settings.LabsToken {
		m.statsID++
		m.statsReady, m.statsLoading = false, false
		m.statsView = viewport.Model{}
		m.statsContent = ""
	}
	if next.LabsToken != m.settings.LabsToken {
		m.labsSession++
		m.labsMachines, m.labsFiltered = nil, nil
		m.machineIntel, m.machineIntelBusy = nil, nil
		m.labsLoading, m.labsBgSyncing, m.labsSyncedOnce = false, false, false
		m.labsCursor, m.labsScroll = 0, 0
		m.rebuildWriteupsList()
	}
	m.changeAcademySession(next.Cookies)
	next.EnvPath = path
	m.settings = next
	m.cfgNotice = "[+] Configuración guardada."
	return true
}

func (m *settingsModel) closeConfigInput() {
	m.cfgEditingField = 0
	m.cfgInput.Reset()
	m.cfgInput.Blur()
	m.cfgInput.EchoMode = textinput.EchoNormal
}

func (m Model) updateConfigKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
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
			m.cfgLoginStatus = "Cancelando inicio de sesión…"
			return m, nil
		}
		return m, nil
	}

	if m.cfgEditingField != 0 {
		switch strings.ToLower(msg.String()) {
		case "ctrl+c":
			return m, tea.Quit
		case "esc":
			m.closeConfigInput()
			return m, nil
		case "enter":
			val := strings.TrimSpace(m.cfgInput.Value())
			if val == "" {
				m.closeConfigInput()
				return m, nil
			}
			next := m.settings
			switch m.cfgEditingField {
			case 2:
				ck, _, err := config.NormalizeCookieInput(val)
				if err != nil {
					m.cfgNotice = "[!] " + err.Error()
					return m, nil
				}
				next.Cookies = ck
			case 7:
				next.OutputDir = config.ExpandHome(config.TrimQuotes(val))
			case 9:
				if strings.EqualFold(val, "clear") {
					next.LabsToken = ""
				} else {
					next.LabsToken = config.NormalizeLabsToken(val)
				}
			}
			changedDir := next.OutputDir != m.settings.OutputDir
			if !m.persistSettings(next) {
				return m, nil
			}
			if m.cfgEditingField == 2 {
				m.cfgNotice = "Cookie guardada. Esc: volver al catálogo."
				if m.returnScreen == viewHome {
					m.cfgNotice = "Cookie guardada. Esc: volver al inicio."
				}
			}
			m.closeConfigInput()
			if changedDir {
				m.localMap = nil
				cmd := m.scanDownloadsCmd()
				return m, cmd
			}
			return m, nil
		}
		var cmd tea.Cmd
		m.cfgInput, cmd = m.cfgInput.Update(msg)
		return m, cmd
	}

	switch strings.ToLower(msg.String()) {
	case "ctrl+c":
		return m, tea.Quit
	case "enter", "esc":
		if m.returnScreen == viewBrowser {
			m.searchActive = false
			m.searchInput.Blur()
			return m.openCatalogue(viewBrowser, false)
		}
		m.screen = viewHome
		if len(m.allModules) == 0 {
			cmd := m.startCatalogueLoad()
			return m, cmd
		}
		return m, nil
	case "1":
		cmd := m.startBrowserLogin()
		return m, cmd
	case "2":
		m.cfgEditingField = 2
		m.cfgInput.EchoMode = textinput.EchoPassword
		m.cfgInput.SetValue("")
		m.cfgInput.Placeholder = "Cookie, JSON de Cookie-Editor o ruta .env"
		m.cfgInput.Focus()
		return m, nil
	case "3":
		idx := 0
		for i, l := range config.SupportedLanguages {
			if l.Code == m.settings.Lang {
				idx = (i + 1) % len(config.SupportedLanguages)
				break
			}
		}
		next := m.settings
		next.Lang = config.SupportedLanguages[idx].Code
		if m.persistSettings(next) {
			m.cfgNotice = "Idioma: " + config.LangLabel(m.settings.Lang)
		}
		return m, nil
	case "4", "5", "6", "8":
		next := m.settings
		switch msg.String() {
		case "4":
			next.LocalImages = !next.LocalImages
		case "5":
			next.EmbedImages = !next.EmbedImages
		case "6":
			next.GeneratePDF = !next.GeneratePDF
		case "8":
			next.Workers = (next.Workers % 8) + 1
		}
		m.persistSettings(next)
		return m, nil
	case "7":
		m.cfgEditingField = 7
		m.cfgInput.SetValue(m.settings.OutputDir)
		m.cfgInput.Placeholder = "~/HTB-Academy"
		m.cfgInput.Focus()
		return m, nil
	case "9":
		m.cfgEditingField = 9
		m.cfgInput.EchoMode = textinput.EchoPassword
		m.cfgInput.SetValue("")
		m.cfgInput.Placeholder = "Token de Labs o 'clear' para borrar"
		m.cfgInput.Focus()
		return m, nil
	}
	return m, nil
}

func (m Model) renderConfig() string {
	w := min(m.width, 92)
	envPath := m.settings.EnvPath
	if envPath == "" {
		envPath = config.DefaultEnvPath()
	}
	header := stHTB.Render("HTB2MD") + stDim.Render("  /  ") + stBold.Render("Configuración")
	browser := m.browserName
	if errors.Is(m.browserErr, auth.ErrNoDisplay) {
		browser = "Sin pantalla"
	} else if browser == "" {
		browser = "No disponible"
	}
	credential := func(value string) string {
		if strings.TrimSpace(value) == "" {
			return stDim.Render("Sin configurar")
		}
		return stGreen.Render("Configurada")
	}
	row := func(key, label, value string) string {
		return clip(stHTB.Render("["+key+"] ")+stText.Render(cell(label, 17))+value, w-4)
	}
	rows := []string{
		row("1", "SSO en navegador", browser),
		row("2", "Cookie Academy", credential(m.settings.Cookies)),
		row("9", "Clave de Labs", credential(m.settings.LabsToken)),
		row("3", "Idioma", config.LangLabel(m.settings.Lang)),
		row("4", "Imágenes locales", boolStyled(m.settings.LocalImages)+stDim.Render("  images/")),
		row("5", "MD incrustado", boolStyled(m.settings.EmbedImages)+stDim.Render("  Base64")),
		row("6", "PDF", boolStyled(m.settings.GeneratePDF)+stDim.Render("  "+m.pdfEngine)),
		row("7", "Destino", config.ShortenHome(m.settings.OutputDir)),
		row("8", "En paralelo", fmt.Sprintf("%d módulos", m.settings.Workers)),
	}
	notice := stDim.Render(clip(config.ShortenHome(envPath), w))
	if m.cfgNotice != "" {
		notice = stYellow.Render(clip(m.cfgNotice, w))
	}
	if m.cfgEditingField != 0 {
		labels := map[int]string{2: "Cookie de Academy", 7: "Carpeta de destino", 9: "Token de HTB Labs"}
		field := stBoxHTB.Width(w-2).Padding(0, 1).Render(stBold.Render(labels[m.cfgEditingField]) + "\n" + clip(m.cfgInput.View(), w-4))
		return strings.Join([]string{header, "", field, notice, shortcuts(w, "Enter Guardar", "Esc Cancelar")}, "\n")
	}
	footer := shortcuts(w, "1–9 Editar", "Esc Volver", "Ctrl+C Salir")
	if m.cfgLoginRunning {
		notice = clip(m.spin.View()+" "+m.cfgLoginStatus, w)
		footer = shortcuts(w, "Esc Cancelar")
	}
	body := strings.Join(rows, "\n")
	if m.height >= 18 {
		group := func(label string, items []string) string {
			return stBox.Width(w-2).Padding(0, 1).Render(stCyan.Bold(true).Render(label) + "\n" + strings.Join(items, "\n"))
		}
		body = group("Acceso", rows[:3]) + "\n" + group("Exportación", rows[3:])
	} else if m.height >= 14 {
		body = stBox.Width(w-2).Padding(0, 1).Render(body)
	}
	return strings.Join([]string{header, body, notice, footer}, "\n")
}

func boolStyled(v bool) string {
	if v {
		return stHTB.Render("Sí")
	}
	return stDim.Render("No")
}
