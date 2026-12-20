package tui

import (
	"context"
	"errors"
	"fmt"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/purpesec/htbmd-cli/internal/auth"
	"github.com/purpesec/htbmd-cli/internal/service"
)

func (m *Model) showLoginLink() {
	if m.screen == viewHome {
		m.loginFallback = true
	} else {
		m.cfgNotice = auth.AcademyLoginURL
	}
}

func waitLoginEventCmd(ch <-chan loginEventMsg) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			return loginEventMsg{done: true, err: errors.New("login channel closed")}
		}
		return ev
	}
}

func (m *Model) startBrowserLogin() tea.Cmd {
	if m.browserErr != nil {
		m.showLoginLink()
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan loginEventMsg, 16)
	m.cfgLoginRunning = true
	m.cfgLoginStatus = "Abriendo el navegador para iniciar sesión…"
	m.cfgLoginCh = ch
	m.cfgLoginCancel = cancel
	m.cfgNotice = ""

	go func() {
		defer close(ch)
		res, err := auth.BrowserLogin(ctx, auth.Options{
			OnStatus: func(s string) {
				select {
				case ch <- loginEventMsg{status: s}:
				default:
				}
			},
		})
		ch <- loginEventMsg{done: true, result: res, err: err}
	}()

	return waitLoginEventCmd(ch)
}

func (m Model) applyLogin(msg loginEventMsg) (tea.Model, tea.Cmd) {
	if !msg.done {
		if msg.status != "" {
			m.cfgLoginStatus = msg.status
		}
		if m.cfgLoginRunning && m.cfgLoginCh != nil {
			return m, waitLoginEventCmd(m.cfgLoginCh)
		}
		return m, nil
	}
	m.cfgLoginRunning = false
	m.cfgLoginStatus = ""
	if m.cfgLoginCancel != nil {
		m.cfgLoginCancel()
		m.cfgLoginCancel = nil
	}
	if msg.err != nil {
		notice := "[!] " + msg.err.Error()
		if errors.Is(msg.err, context.Canceled) {
			notice = "Inicio de sesión cancelado."
		} else if errors.Is(msg.err, auth.ErrBrowserStartup) || errors.Is(msg.err, auth.ErrNoDisplay) {
			m.showLoginLink()
			return m, nil
		}
		m.cfgNotice = notice
		m.homeNotice = notice
		return m, nil
	}
	next := service.WithLogin(m.settings, msg.result)
	if !m.persistSettings(next) {
		m.homeNotice = m.cfgNotice
		return m, nil
	}
	var notice string
	if msg.result.LabsToken != "" {
		notice = fmt.Sprintf("[+] SSO OK (%s): Academy @%s + HTB Labs @%s guardados!",
			msg.result.BrowserName, msg.result.AcademyUser, msg.result.LabsUser)
	} else {
		notice = fmt.Sprintf("[+] Academy OK (@%s) guardado! (%s)",
			msg.result.AcademyUser, msg.result.LabsNote)
	}
	m.cfgNotice = notice
	m.homeNotice = notice
	if len(m.allModules) == 0 {
		switch m.screen {
		case viewBrowser, viewAreas:
			return m.openCatalogue(m.screen, false)
		case viewLoading:
			return m.openCatalogue(m.loadingTarget, false)
		}
	}
	if m.screen == viewHome {
		m.homeCursor = 1 // Move focus to [2] Descargas after login
		if len(m.allModules) == 0 {
			cmd := m.startCatalogueLoad()
			return m, cmd
		}
	}
	return m, nil
}
