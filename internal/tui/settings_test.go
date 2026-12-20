package tui

import (
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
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

func TestHeadlessLoginOpensManualSettings(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux display environment")
	}
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("HTB_BROWSER", "")
	m := catalogueTestModel(t)
	const academyURL = "https://academy.hackthebox.com/login"
	if !strings.Contains(m.View(), "Acceso manual") || !strings.Contains(m.View(), academyURL) {
		t.Fatal("home should display the local browser URL")
	}
	for range 2 {
		next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("1")})
		m = next.(Model)
		if cmd != nil || m.cfgLoginRunning || m.screen != viewConfig || m.cfgEditingField != 0 {
			t.Fatal("expected manual settings without starting SSO or editing a field")
		}
		for _, hint := range []string{"Sin pantalla", "[2] Cookie", "[9] Token", academyURL, "https://app.hackthebox.com/profile/settings"} {
			if !strings.Contains(m.View(), hint) {
				t.Fatalf("missing %q in %s", hint, m.View())
			}
		}
	}
	small, _ := m.Update(tea.WindowSizeMsg{Width: 40, Height: 12})
	if !strings.Contains(small.View(), academyURL) {
		t.Fatal("the login URL must remain copyable on a small terminal")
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
