package tui

import (
	"context"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/purpesec/htbmd-cli/internal/auth"
	"github.com/purpesec/htbmd-cli/internal/config"
)

func newTestSettingsModel(t *testing.T) Model {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Chdir(dir)
	return newModel(config.Defaults(), true, false)
}

func TestHeadlessLoginShowsLinkBelowHomeMenu(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux display environment")
	}
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("HTB_BROWSER", "")
	m := catalogueTestModel(t)
	if strings.Contains(m.View(), auth.AcademyLoginURL) {
		t.Fatal("link shown before login was requested")
	}
	for _, key := range []tea.KeyMsg{{Type: tea.KeyRunes, Runes: []rune("1")}, {Type: tea.KeyEnter}} {
		next, cmd := m.Update(key)
		m = next.(Model)
		if cmd != nil || m.cfgLoginRunning || m.screen != viewHome {
			t.Fatal("login should stay on home without launching SSO")
		}
		out := m.View()
		_, below, found := strings.Cut(out, "[0] Salir")
		if !found || !strings.Contains(below, "en tu PC no conecta") || !strings.Contains(below, auth.AcademyLoginURL) || !strings.Contains(below, "[2] Cookie Academy") {
			t.Fatalf("missing fallback below the menu:\n%s", out)
		}
	}
	small, _ := m.Update(tea.WindowSizeMsg{Width: 40, Height: 12})
	if out := small.View(); !strings.Contains(out, auth.AcademyLoginURL) || !strings.Contains(out, "[2] Cookie Academy") || lipgloss.Width(out) > 40 || lipgloss.Height(out) > 12 {
		t.Fatalf("fallback does not fit 40×12:\n%s", out)
	}
	settings, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("4")})
	if settings.(Model).screen != viewConfig || strings.Contains(settings.View(), auth.AcademyLoginURL) {
		t.Fatal("settings should open separately, without the login banner")
	}
}

func TestHomeSessionNeedsFreshAuthenticatedCatalogue(t *testing.T) {
	m := catalogueTestModel(t)
	m.settings.Cookies = "htb_academy_session=fixture"
	m.usedAuth, m.bgSyncing = true, false // cached catalogue only
	if strings.Contains(m.View(), "con sesión") {
		t.Fatal("a cached catalogue cannot confirm an active session")
	}
	m.startCatalogueLoad()
	m.applyCatalogue(catalogueLoadedMsg{requestID: m.catalogueID, usedAuth: true})
	if !strings.Contains(m.View(), "con sesión") {
		t.Fatal("authenticated catalogue did not update home")
	}
	m.startCatalogueLoad()
	m.applyCatalogue(catalogueLoadedMsg{requestID: m.catalogueID, usedAuth: false})
	if strings.Contains(m.View(), "con sesión") || !m.usedAuth {
		t.Fatal("public fallback must keep the cache without presenting it as a live session")
	}
}

func TestBrowserStartupFailureButNotCancellationShowsLink(t *testing.T) {
	m := catalogueTestModel(t)
	m.cfgLoginRunning = true
	for _, err := range []error{auth.ErrBrowserStartup, context.Canceled} {
		next, _ := m.Update(loginEventMsg{done: true, err: err})
		if next.(Model).screen != viewHome || strings.Contains(next.View(), auth.AcademyLoginURL) != (err == auth.ErrBrowserStartup) {
			t.Fatalf("incorrect fallback for %v:\n%s", err, next.View())
		}
	}
}

func TestConfigCancelAndFailedSave(t *testing.T) {
	m := newTestSettingsModel(t)
	m.settings.EnvPath = ".env"
	if err := os.WriteFile(".env", []byte("OTHER=keep\n"), 0600); err != nil {
		t.Fatal(err)
	}
	m.updateConfigKey(tea.KeyMsg{Type: tea.KeyEsc})
	if b, err := os.ReadFile(".env"); err != nil || string(b) != "OTHER=keep\n" {
		t.Fatal("Esc wrote to disk")
	}
	m.settings.EnvPath = t.TempDir()
	got, _ := m.updateConfigKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("9")})
	m = got.(Model)
	if m.cfgInput.EchoMode != textinput.EchoPassword {
		t.Fatal("token is visible")
	}
	m.cfgInput.SetValue("fixture")
	got, _ = m.updateConfigKey(tea.KeyMsg{Type: tea.KeyEnter})
	m = got.(Model)
	if !strings.Contains(m.cfgNotice, "[!]") || m.settings.LabsToken != "" || m.cfgEditingField != 9 {
		t.Fatal("failed save was committed")
	}
	got, _ = m.updateConfigKey(tea.KeyMsg{Type: tea.KeyEsc})
	m = got.(Model)
	if m.cfgInput.Value() != "" {
		t.Fatal("cancel did not clear secret")
	}
}

func TestStatsIgnoresObsoleteReplies(t *testing.T) {
	m := newTestSettingsModel(t)
	got, _ := m.startStats("labs")
	m = got.(Model)
	for _, msg := range []statsLoadedMsg{
		{mode: "academy", requestID: m.statsID},
		{mode: "labs", requestID: m.statsID - 1},
	} {
		got, _ = m.Update(msg)
		if !got.(Model).statsLoading {
			t.Fatal("stale reply replaced dashboard")
		}
	}
	got, _ = m.Update(statsLoadedMsg{mode: "labs", requestID: m.statsID, content: "fresh"})
	if got.(Model).statsLoading {
		t.Fatal("current reply ignored")
	}
}
