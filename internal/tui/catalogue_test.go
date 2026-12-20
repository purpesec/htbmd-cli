package tui

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/config"
	"github.com/purpesec/htbmd-cli/internal/markdown"
)

type catalogueTransportFunc func(*http.Request) (*http.Response, error)

func (f catalogueTransportFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func catalogueTestModel(t *testing.T) Model {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("USERPROFILE", dir)
	t.Setenv("HOME", dir)
	s := config.Defaults()
	s.OutputDir = dir
	return newModel(s, false, false)
}

func TestColdCatalogueSharesHomePreload(t *testing.T) {
	m := catalogueTestModel(t)
	m.forcePublic = true
	if !m.bgSyncing || m.screen != viewHome {
		t.Fatal("empty catalogue should be loading at home")
	}
	// Hold the catalogue response while the user navigates between tabs.
	started, release := make(chan struct{}, 1), make(chan struct{})
	resume := sync.OnceFunc(func() { close(release) })
	oldTransport := http.DefaultTransport
	http.DefaultTransport = catalogueTransportFunc(func(req *http.Request) (*http.Response, error) {
		body := ""
		switch req.URL.Path {
		case "/catalogue":
			started <- struct{}{}
			<-release
			body = `<a href="/course/preview/intro"><span class="module-name">Intro</span></a>`
		case "/catalogue/paths": // optional public cost data
		default:
			return nil, errors.New("unexpected catalogue request")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})
	load := m.loadCatalogueCmd()
	response := make(chan tea.Msg, 1)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		response <- load()
	}()
	t.Cleanup(func() {
		resume()
		<-finished
		http.DefaultTransport = oldTransport
	})
	select {
	case <-started:
	case <-finished:
		t.Fatal("preload did not request the catalogue")
	}
	next, cmd := m.switchDownloadTab(1)
	m = next.(Model)
	if cmd != nil || m.screen != viewLoading {
		t.Fatal("entering Modules must wait on the existing request")
	}
	next, cmd = m.switchDownloadTab(3)
	m = next.(Model)
	if cmd != nil || m.loadingTarget != viewAreas {
		t.Fatal("Areas must share that request as well")
	}
	resume()
	next, cmd = m.Update(<-response)
	m = next.(Model)
	if cmd == nil || m.screen != viewAreas || !m.syncedOnce || len(m.allModules) != 1 {
		t.Fatal("catalogue should be visible before background work runs")
	}
	if _, err := os.Stat(academy.CacheFilePath()); !os.IsNotExist(err) {
		t.Fatalf("cache written on UI thread: %v", err)
	}
}

func TestRefreshKeepsInteractiveCatalogue(t *testing.T) {
	m := catalogueTestModel(t)
	beta := academy.Module{Name: "Module B", Slug: "module-b", Area: "General"}
	m.screen, m.bgSyncing, m.syncedOnce, m.grouped = viewBrowser, false, true, false
	m.activeArea = "General"
	m.searchInput.SetValue("module")
	m.allModules = []academy.Module{beta}
	m.selectedIDs[beta.Slug] = true
	m.rebuildRows()
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	m = next.(Model)
	if cmd == nil || m.screen != viewBrowser || !m.bgSyncing {
		t.Fatal("refresh must leave the browser interactive")
	}
	next, cmd = m.openCatalogue(viewBrowser, true)
	m = next.(Model)
	if cmd != nil {
		t.Fatal("duplicate refresh")
	}
	beta.ID = 2
	m.applyCatalogue(catalogueLoadedMsg{requestID: m.catalogueID, usedAuth: true, modules: []academy.Module{
		{ID: 1, Name: "Module A", Area: "General"}, beta, {ID: 3, Name: "Hidden", Area: "General"},
	}})
	if len(m.rows) != 2 || m.rows[m.cursor].mod.ID != 2 || !m.selectedIDs["2"] || m.searchInput.Value() != "module" || m.activeArea != "General" {
		t.Fatal("refresh lost search, filter, cursor or selection")
	}
	m.startCatalogueLoad()
	m.applyCatalogue(catalogueLoadedMsg{requestID: m.catalogueID, err: errors.New("offline")})
	if m.bgSyncing || m.screen != viewBrowser || m.rows[m.cursor].mod.ID != 2 || m.statusMsg == "" {
		t.Fatal("refresh failure discarded catalogue")
	}
	m.startCatalogueLoad()
	m.applyCatalogue(catalogueLoadedMsg{requestID: m.catalogueID, modules: []academy.Module{{Name: "public fallback"}}})
	if !m.usedAuth || m.rows[m.cursor].mod.ID != 2 {
		t.Fatal("public fallback discarded account progress")
	}
}

func TestLateCatalogueAndScanResults(t *testing.T) {
	m := catalogueTestModel(t)
	old := m.catalogueID
	m.changeAcademySession("new test session")
	m.startCatalogueLoad()
	m.applyCatalogue(catalogueLoadedMsg{requestID: old, usedAuth: true, modules: []academy.Module{{Name: "previous account"}}})
	if !m.bgSyncing || len(m.allModules) != 0 {
		t.Fatal("stale response accepted")
	}
	oldScan := m.scanID
	m.scanDownloadsCmd()
	next, _ := m.Update(localDownloadsMsg{id: oldScan, artifacts: map[string]markdown.LocalArtifacts{"old": {}}})
	if len(next.(Model).localMap) != 0 {
		t.Fatal("stale scan accepted")
	}
}

func TestDashboardSharesAndRefreshesLocalSnapshot(t *testing.T) {
	m := catalogueTestModel(t)
	initial := scanDownloads(m.scanID, m.localSnapshot)().(localDownloadsMsg)
	if len(initial.artifacts) != 0 {
		t.Fatal("expected empty initial snapshot")
	}
	dir := filepath.Join(m.settings.OutputDir, "General", "example")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Example.md"), []byte("sample"), 0600); err != nil {
		t.Fatal(err)
	}
	rep := academy.ProgressReport{CompletedModules: []academy.Module{{ID: 1, Name: "Example", Slug: "example"}}}
	var buf strings.Builder
	renderAcademyDashboard(&buf, rep, m.localSnapshot)
	if strings.Contains(buf.String(), "[LOCAL]") {
		t.Fatal("dashboard read the filesystem instead of the active snapshot")
	}
	m.screen = viewStats
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	m = next.(Model)
	buf.Reset()
	renderAcademyDashboard(&buf, rep, m.localSnapshot)
	if !strings.Contains(buf.String(), "[LOCAL]") || len(initial.artifacts) != 0 {
		t.Fatal("refresh failed to create an independent snapshot")
	}
}

func TestCatalogueCacheSessionAndWriteOrder(t *testing.T) {
	m := catalogueTestModel(t)
	m.changeAcademySession("test cookie")
	key := m.catalogueSessionKey()
	latest := catalogueLoadedMsg{requestID: 2, usedAuth: true, modules: []academy.Module{{Name: "Current", Progress: 82, IsFavourite: true}}}
	if msg := m.cacheWriter.save(latest, key); msg != nil {
		t.Fatal(msg)
	}
	m.cacheWriter.save(catalogueLoadedMsg{requestID: 1, modules: []academy.Module{{Name: "Old"}}}, "")
	for _, tc := range []struct {
		key      string
		wantAuth bool
	}{{key, true}, {"another session", false}, {"", false}} {
		mods, auth, _, err := academy.LoadCatalogueCache(tc.key)
		if err != nil || len(mods) != 1 || mods[0].Name != "Current" || auth != tc.wantAuth || (mods[0].Progress == 82) != tc.wantAuth || mods[0].IsFavourite != tc.wantAuth {
			t.Fatal("incorrect cache scope or revision")
		}
	}
	legacy := filepath.Join(t.TempDir(), "legacy.json")
	if err := os.WriteFile(legacy, []byte(`{"usedAuth":true,"modules":[{"name":"Legacy","progress":60,"unlocked":true}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	mods, auth, _, err := academy.LoadCatalogueCacheFrom(legacy, key)
	if err != nil || len(mods) != 1 || auth || mods[0].Name != "Legacy" || mods[0].Unlocked || mods[0].Progress != 0 {
		t.Fatal("legacy cache must open without unverified account data")
	}
}
