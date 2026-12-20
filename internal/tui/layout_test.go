package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/labs"
)

func layoutFixture(t *testing.T) Model {
	t.Helper()
	m := catalogueTestModel(t)
	name := "Introducción a 网络 — " + strings.Repeat("🗂️ ", 16)
	m.settings.Cookies = "htb_academy_session=fixture-secret"
	m.settings.LabsToken = "fixture-token"
	m.settings.OutputDir = strings.Repeat("/documentos", 15)
	m.homeNotice = ""
	m.bgSyncing = false
	m.syncedOnce, m.usedAuth = true, true
	for i := range 40 {
		m.allModules = append(m.allModules, academy.Module{ID: i + 1, Name: name, Slug: fmt.Sprint(i), Area: "General", Difficulty: "Easy", Progress: 67, Unlocked: true})
		m.allPaths = append(m.allPaths, academy.PathSummary{Title: name, ModulesCount: 23, Progress: 80, CertAcronym: "CJCA", Difficulty: "Easy"})
		m.labsMachines = append(m.labsMachines, labs.Machine{ID: i + 1, Name: name, OS: "Linux", Difficulty: "Easy", Retired: true})
		m.dlRows = append(m.dlRows, dlLogRow{kind: "OK", moduleID: "123", title: name, hasEmb: true, hasPDF: true})
	}
	m.rebuildRows()
	m.cursor = 1
	m.rebuildPathFilter()
	m.rebuildLabsMachines()
	m.rebuildWriteupsList()
	m.dlTitle, m.dlTotal, m.dlDone = name, 40, 19
	m.dlOpenNotice = "Aviso\n" + name
	m.dashboardModel.apply(statsLoadedMsg{mode: m.statsMode, content: strings.Repeat(name+"\n", 16)}, m.width, m.height)
	return m
}

func TestViewsFitTerminal(t *testing.T) {
	old := lipgloss.ColorProfile()
	defer lipgloss.SetColorProfile(old)
	m := layoutFixture(t)
	for _, profile := range []termenv.Profile{termenv.Ascii, termenv.TrueColor} {
		lipgloss.SetColorProfile(profile)
		for _, size := range [][2]int{{40, 12}, {60, 16}, {80, 24}, {100, 20}, {110, 32}, {156, 42}} {
			next, _ := m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			m = next.(Model)
			for _, screen := range []screenState{viewHome, viewLoading, viewBrowser, viewAreas, viewPaths, viewStats, viewConfig, viewDownload, viewLabsMachines, viewLabsWriteups} {
				m.screen = screen
				out := m.View()
				if screen == viewHome && (strings.Contains(out, "\x1b[") != (profile == termenv.TrueColor)) {
					t.Fatalf("unexpected ANSI output for profile %v", profile)
				}
				w, h := lipgloss.Size(out)
				if w > m.width || h > m.height {
					t.Errorf("screen=%d: %dx%d exceeds %dx%d\n%s", screen, w, h, m.width, m.height, ansi.Strip(out))
				}
				if strings.Contains(out, "fixture-secret") || strings.Contains(out, "fixture-token") {
					t.Fatal("credential exposed")
				}
			}
		}
	}
}

func clickText(t *testing.T, m Model, text string) Model {
	t.Helper()
	for y, line := range strings.Split(ansi.Strip(m.View()), "\n") {
		if left, _, ok := strings.Cut(line, text); ok {
			x := lipgloss.Width(left) + lipgloss.Width(text) - 1
			next, _ := m.Update(tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
			return next.(Model)
		}
	}
	t.Fatalf("missing %q in %s", text, m.View())
	return m
}

func TestResponsiveClickTargets(t *testing.T) {
	m := layoutFixture(t)
	for _, size := range [][2]int{{40, 12}, {80, 24}, {132, 40}} {
		next, _ := m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m = next.(Model)
		m.screen = viewHome
		if got := clickText(t, m, "Configuración"); got.screen != viewConfig {
			t.Fatal("missed settings row")
		}
		m = clickText(t, m, "HTB Academy")
		if m.width >= 100 {
			before := m.cursor
			next, _ := m.Update(tea.MouseMsg{X: m.width - 4, Y: 5, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
			if next.(Model).cursor != before {
				t.Fatal("a detail panel click selected a module")
			}
		}
		m = clickText(t, m, "F4")
		if m.screen != viewBrowser || m.activeArea != "General" {
			t.Fatal("missed area filter")
		}
		m = clickText(t, m, "Áreas")
		if m.screen != viewAreas {
			t.Fatal("missed Areas tab")
		}
		m = clickText(t, m, "Paths")
		if m.screen != viewPaths {
			t.Fatal("missed Paths tab")
		}
		m.screen = viewLabsMachines
		if got := clickText(t, m, "2 "); got.screen != viewLabsWriteups {
			t.Fatal("missed writeups tab")
		}
	}
}

func TestHelpAndResizePreserveCatalogueContext(t *testing.T) {
	m := layoutFixture(t)
	m.screen, m.cursor = viewBrowser, 19
	m.selectedIDs["1"] = true
	update := func(msg tea.Msg) {
		next, _ := m.Update(msg)
		m = next.(Model)
	}
	update(tea.WindowSizeMsg{Width: 40, Height: 12})
	update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("?")})
	if !strings.Contains(m.View(), "Atajos") {
		t.Fatal("help did not open")
	}
	update(tea.KeyMsg{Type: tea.KeyCtrlD})
	update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.screen != viewBrowser || m.cursor != 19 || !m.selectedIDs["1"] || !strings.Contains(m.View(), "›") {
		t.Fatal("lost selection or cursor after closing help")
	}
	update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/")})
	update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(strings.Repeat("x", 110) + "?")})
	if m.browserHelp || !strings.HasSuffix(m.searchInput.Value(), "?") || !strings.Contains(m.View(), "Sin resultados") {
		t.Fatal("search did not treat '?' as text")
	}
	update(tea.WindowSizeMsg{Width: 30, Height: 7})
	update(tea.KeyMsg{Type: tea.KeyEnter})
	if !m.searchActive || !strings.Contains(m.View(), "40×12") {
		t.Fatal("small-screen fallback accepted a hidden action")
	}
}

func TestAreaPolicyAndPathFailureAreVisible(t *testing.T) {
	m := catalogueTestModel(t)
	m.screen = viewAreas
	if !strings.Contains(m.View(), "desbloqueo manual") {
		t.Fatal("default export policy misrepresented")
	}
	m.settings.AutoUnlock, m.settings.RefreshExisting = true, true
	if !strings.Contains(m.View(), "desbloqueo automático") || !strings.Contains(m.View(), "Actualizar locales") {
		t.Fatal("export overrides missing")
	}
	m.screen = viewPaths
	next, _ := m.Update(pathsLoadedMsg{sessionID: m.sessionID, err: errors.New("sin conexión")})
	if out := next.View(); !strings.Contains(out, "sin conexión") || !strings.Contains(out, "Reintentar") {
		t.Fatal("path failure looks like an empty result")
	}
}

func TestSecretEditorAfterResize(t *testing.T) {
	for _, key := range []string{"2", "9"} {
		m := newTestSettingsModel(t)
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
		m = next.(Model)
		m.cfgInput.SetValue(strings.Repeat("secret", 100))
		next, _ = m.Update(tea.WindowSizeMsg{Width: 40, Height: 12})
		out := next.View()
		if strings.Contains(out, "secret") || !strings.Contains(out, "Guardar") || lipgloss.Width(out) > 40 {
			t.Fatal("secret or editor controls rendered incorrectly")
		}
	}
}
