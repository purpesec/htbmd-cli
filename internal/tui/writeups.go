package tui

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/purpesec/htbmd-cli/internal/config"
	"github.com/purpesec/htbmd-cli/internal/labs"
)

type writeupsModel struct {
	writeups       labs.WriteupStore
	wuList         []labs.WriteupEntry
	wuCursor       int
	wuScroll       int
	wuSearchActive bool
	wuSearch       textinput.Model
	wuEditingStep  int // 0=off, 1=BlogURL, 2=YouTubeURL, 3=Tags
	wuDraft        labs.WriteupEntry
	wuInput        textinput.Model
}

type officialWriteupOpenedMsg struct {
	machineName string
	url         string
	openedPDF   bool
	fallback    bool
	err         error
}

func (m *Model) openWriteupCmd(machineID int, machineName string, wu labs.WriteupEntry) tea.Cmd {
	targetURL := strings.TrimSpace(wu.BlogURL)
	if targetURL == "" {
		msg := "[!] Esta maquina no tiene writeup oficial aun (maquina activa). Pulsa [l] para añadir uno propio."
		m.labsNotice = msg
		if m.screen == viewLabsAutomation {
			m.automation.enumNotice = msg
			m.updateAutomationContent()
		}
		return nil
	}
	if !wu.OfficialHTB {
		m.labsNotice = "[*] Abriendo Writeup: " + targetURL
		if m.screen == viewLabsAutomation {
			m.automation.enumNotice = m.labsNotice
			m.updateAutomationContent()
		}
		return func() tea.Msg {
			err := openTarget(targetURL)
			return officialWriteupOpenedMsg{machineName: machineName, url: targetURL, err: err}
		}
	}
	msg := "[*] Abriendo Writeup oficial HTB de " + machineName + "..."
	m.labsNotice = msg
	if m.screen == viewLabsAutomation {
		m.automation.enumNotice = msg
		m.updateAutomationContent()
	}
	token := strings.TrimSpace(m.settings.LabsToken)
	return func() tea.Msg {
		var pdfErr error
		if machineID > 0 && token != "" {
			if client, cerr := labs.NewClient(token); cerr == nil {
				var pdfURL string
				pdfURL, pdfErr = labs.FetchOfficialWriteupPDFURL(client, machineID)
				if pdfErr == nil && pdfURL != "" {
					err := openTarget(pdfURL)
					return officialWriteupOpenedMsg{
						machineName: machineName,
						url:         targetURL,
						openedPDF:   err == nil,
						err:         err,
					}
				}
			}
		}
		err := openTarget(targetURL)
		return officialWriteupOpenedMsg{
			machineName: machineName,
			url:         targetURL,
			fallback:    errors.Is(pdfErr, labs.ErrOfficialWriteupVIPRequired),
			err:         err,
		}
	}
}

func (m *Model) rebuildWriteupsList() {
	all := labs.CombinedWriteupEntries(m.creatorCatalog, m.writeups, m.labsMachines)
	q := strings.ToLower(strings.TrimSpace(m.wuSearch.Value()))
	if q == "" {
		m.wuList = all
	} else {
		filtered := make([]labs.WriteupEntry, 0, len(all))
		for _, e := range all {
			tagsJoin := strings.ToLower(strings.Join(e.Tags, " "))
			kind := ""
			if e.OfficialHTB {
				kind = "htb oficial"
			}
			if e.IsStartingPoint {
				kind += " starting point"
			}
			if strings.Contains(strings.ToLower(e.MachineName), q) ||
				strings.Contains(strings.ToLower(e.OS), q) ||
				strings.Contains(strings.ToLower(e.Difficulty), q) ||
				strings.Contains(tagsJoin, q) ||
				strings.Contains(kind, q) {
				filtered = append(filtered, e)
			}
		}
		m.wuList = filtered
	}
	if m.wuCursor >= len(m.wuList) {
		m.wuCursor = max(0, len(m.wuList)-1)
	}
	vh := max(6, m.height-11)
	if m.wuCursor < m.wuScroll {
		m.wuScroll = m.wuCursor
	}
	if m.wuCursor >= m.wuScroll+vh {
		m.wuScroll = m.wuCursor - vh + 1
	}
	if m.wuScroll < 0 {
		m.wuScroll = 0
	}
}

func (m *Model) beginWriteupEdit(mc labs.Machine) {
	key := labs.WriteupKey(mc.ID)
	cur, ok := m.writeups[key]
	if !ok {
		cur = labs.WriteupEntry{
			MachineID:   mc.ID,
			MachineName: mc.Name,
			OS:          mc.OS,
			Difficulty:  mc.Difficulty,
			Retired:     mc.Retired,
		}
	} else {
		if cur.MachineName == "" {
			cur.MachineName = mc.Name
		}
		if cur.OS == "" {
			cur.OS = mc.OS
		}
		if cur.Difficulty == "" {
			cur.Difficulty = mc.Difficulty
		}
	}
	m.wuDraft = cur
	m.wuEditingStep = 1 // 1 = Blog URL, 2 = YouTube URL, 3 = Tags
	m.wuInput.SetValue(cur.BlogURL)
	m.wuInput.Placeholder = "https://tu-blog.com/writeups/" + strings.ToLower(mc.Name) + " (o vacio)"
	m.wuInput.Focus()
	m.labsNotice = ""
}

func (m Model) updateWriteupEditorKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch strings.ToLower(msg.String()) {
	case "ctrl+c":
		return m, tea.Quit
	case "esc":
		m.wuEditingStep = 0
		m.wuInput.Blur()
		m.labsNotice = "[*] Edicion cancelada."
		return m, nil
	case "enter":
		val := strings.TrimSpace(m.wuInput.Value())
		switch m.wuEditingStep {
		case 1:
			m.wuDraft.BlogURL = val
			m.wuEditingStep = 2
			m.wuInput.SetValue(m.wuDraft.YouTubeURL)
			m.wuInput.Placeholder = "https://youtube.com/watch?v=... (o vacio)"
			m.wuInput.Focus()
			return m, nil
		case 2:
			m.wuDraft.YouTubeURL = val
			m.wuEditingStep = 3
			m.wuInput.SetValue(strings.Join(m.wuDraft.Tags, ", "))
			m.wuInput.Placeholder = "Ej: Kerberoasting, ADCS, SQLi, PrivEsc (separado por comas)"
			m.wuInput.Focus()
			return m, nil
		case 3:
			m.wuDraft.Tags = labs.ParseTags(val)
			m.wuDraft.UpdatedAt = time.Now().Format("2006-01-02")
			updated, err := labs.UpdateWriteup(m.wuDraft)
			if err != nil {
				m.labsNotice = "[!] Error guardando writeups.json: " + err.Error()
				return m, nil
			}
			m.writeups = updated
			if m.wuDraft.HasLinks() {
				m.labsNotice = fmt.Sprintf("[+] Enlaces guardados para %s!", m.wuDraft.MachineName)
			} else {
				m.labsNotice = fmt.Sprintf("[*] Enlaces eliminados para %s.", m.wuDraft.MachineName)
			}
			m.wuEditingStep = 0
			m.wuInput.Blur()
			m.rebuildLabsMachines()
			m.rebuildWriteupsList()
			return m, nil
		}
	}
	var cmd tea.Cmd
	m.wuInput, cmd = m.wuInput.Update(msg)
	return m, cmd
}

func (m Model) exportPortfolioNow() (tea.Model, tea.Cmd) {
	p, err := labs.ExportPortfolioMarkdown(m.writeups, m.settings.OutputDir)
	if err != nil {
		m.labsNotice = "[!] Error exportando PORTFOLIO.md: " + err.Error()
		return m, nil
	}
	m.labsNotice = "[+] Exportado: " + config.ShortenHome(p) + "  (pulsa [o] para abrir carpeta)"
	return m, nil
}

func (m Model) updateLabsWriteupsKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.wuEditingStep != 0 {
		return m.updateWriteupEditorKey(msg)
	}
	if m.wuSearchActive {
		switch strings.ToLower(msg.String()) {
		case "ctrl+c":
			return m, tea.Quit
		case "esc":
			if m.wuSearch.Value() != "" {
				m.wuSearch.SetValue("")
				m.wuCursor = 0
				m.rebuildWriteupsList()
			}
			m.wuSearchActive = false
			m.wuSearch.Blur()
			return m, nil
		case "enter":
			m.wuSearchActive = false
			m.wuSearch.Blur()
			return m, nil
		case "up":
			if m.wuCursor > 0 {
				m.wuCursor--
				m.rebuildWriteupsList()
			}
			return m, nil
		case "down":
			if m.wuCursor < len(m.wuList)-1 {
				m.wuCursor++
				m.rebuildWriteupsList()
			}
			return m, nil
		}
		prev := m.wuSearch.Value()
		var cmd tea.Cmd
		m.wuSearch, cmd = m.wuSearch.Update(msg)
		if m.wuSearch.Value() != prev {
			m.wuCursor = 0
			m.rebuildWriteupsList()
		}
		return m, cmd
	}

	switch strings.ToLower(msg.String()) {
	case "ctrl+c":
		return m, tea.Quit
	case "esc", "q":
		if m.wuSearch.Value() != "" {
			m.wuSearch.SetValue("")
			m.wuCursor = 0
			m.rebuildWriteupsList()
			return m, nil
		}
		m.screen = viewHome
		return m, nil
	case "1":
		return m.switchLabsTab(1)
	case "2":
		return m.switchLabsTab(2)
	case "3":
		return m.switchLabsTab(3)
	case "/":
		m.wuSearchActive = true
		m.wuSearch.Focus()
		return m, nil
	case "up", "k":
		if m.wuCursor > 0 {
			m.wuCursor--
			m.rebuildWriteupsList()
		}
		return m, nil
	case "down", "j":
		if m.wuCursor < len(m.wuList)-1 {
			m.wuCursor++
			m.rebuildWriteupsList()
		}
		return m, nil
	case "pgup":
		m.wuCursor = max(0, m.wuCursor-max(6, m.height-11))
		m.rebuildWriteupsList()
		return m, nil
	case "pgdown":
		m.wuCursor = min(max(0, len(m.wuList)-1), m.wuCursor+max(6, m.height-11))
		m.rebuildWriteupsList()
		return m, nil
	case "l", "enter":
		if m.wuCursor >= 0 && m.wuCursor < len(m.wuList) {
			e := m.wuList[m.wuCursor]
			m.beginWriteupEdit(labs.Machine{
				ID:         e.MachineID,
				Name:       e.MachineName,
				OS:         e.OS,
				Difficulty: e.Difficulty,
				Retired:    e.Retired,
			})
		}
		return m, nil
	case "b":
		if m.wuCursor >= 0 && m.wuCursor < len(m.wuList) {
			e := m.wuList[m.wuCursor]
			return m, m.openWriteupCmd(e.MachineID, e.MachineName, e)
		}
		return m, nil
	case "y":
		if m.wuCursor >= 0 && m.wuCursor < len(m.wuList) {
			e := m.wuList[m.wuCursor]
			if u := e.YouTubeURL; u != "" {
				m.labsNotice = "[+] Abriendo YouTube: " + u
				return m, func() tea.Msg {
					if err := openTarget(u); err != nil {
						return officialWriteupOpenedMsg{machineName: e.MachineName, url: u, err: err}
					}
					return nil
				}
			} else {
				m.labsNotice = "[!] Esta maquina no tiene YouTube enlazado."
			}
		}
		return m, nil
	case "w":
		if m.wuCursor >= 0 && m.wuCursor < len(m.wuList) {
			e := m.wuList[m.wuCursor]
			u := "https://app.hackthebox.com/machines/" + strings.ReplaceAll(e.MachineName, " ", "%20")
			m.labsNotice = "[+] Abriendo en HTB: " + u
			return m, func() tea.Msg {
				if err := openTarget(u); err != nil {
					return officialWriteupOpenedMsg{machineName: e.MachineName, url: u, err: err}
				}
				return nil
			}
		}
		return m, nil
	case "x":
		if m.wuCursor >= 0 && m.wuCursor < len(m.wuList) {
			e := m.wuList[m.wuCursor]
			key := labs.WriteupKey(e.MachineID)
			if _, ok := m.writeups[key]; !ok {
				m.labsNotice = "[*] Writeup oficial HTB (no editable con [x]; usa [l] para reemplazarlo)."
				return m, nil
			}
			updated, err := labs.UpdateWriteup(labs.WriteupEntry{MachineID: e.MachineID})
			if err != nil {
				m.labsNotice = "[!] Error guardando writeups.json: " + err.Error()
				return m, nil
			}
			m.writeups = updated
			m.rebuildWriteupsList()
			m.rebuildLabsMachines()
			m.labsNotice = "[*] Enlace local eliminado de " + e.MachineName
		}
		return m, nil
	case "e":
		return m.exportPortfolioNow()
	case "o":
		p := filepath.Join(m.settings.OutputDir, "HTB-Labs-PORTFOLIO.md")
		m.labsNotice = "[+] Abriendo " + config.ShortenHome(p)
		return m, func() tea.Msg {
			_ = openTarget(p)
			return nil
		}
	}
	return m, nil
}
