package tui

import (
	"context"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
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
			m.cfgLoginStatus = "Cancelling browser login..."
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
		m.cfgInput.Placeholder = "Paste htb_academy_session, Cookie-Editor JSON, or .env path..."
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
			m.cfgNotice = "[+] Language: " + config.LangLabel(m.settings.Lang)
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
		m.cfgInput.Placeholder = "Paste HTB Labs App Token (or type 'clear')..."
		m.cfgInput.Focus()
		return m, nil
	}
	return m, nil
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
