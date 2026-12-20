package tui

import (
	"sync"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/markdown"
	"github.com/purpesec/htbmd-cli/internal/service"
)

func (m Model) catalogueSessionKey() string {
	return service.CatalogueSessionKey(m.settings.Cookies, m.forcePublic)
}

// Commands run concurrently in Bubble Tea, so an earlier refresh must not
// replace a newer snapshot on disk.
type catalogueWriter struct {
	mu        sync.Mutex
	lastSaved uint64
}

func (w *catalogueWriter) save(msg catalogueLoadedMsg, sessionKey string) tea.Msg {
	w.mu.Lock()
	defer w.mu.Unlock()
	if msg.requestID <= w.lastSaved {
		return nil
	}
	if err := academy.SaveCatalogueCache(msg.modules, msg.usedAuth, sessionKey); err != nil {
		return catalogueSaveError{requestID: msg.requestID, err: err}
	}
	w.lastSaved = msg.requestID
	return nil
}

type catalogueSaveError struct {
	requestID uint64
	err       error
}

type localDownloadsMsg struct {
	id        uint64
	artifacts map[string]markdown.LocalArtifacts
}

// Concurrent catalogue and dashboard commands share one read-only snapshot.
// A refresh, export or output directory change creates a new generation.
type downloadSnapshot func() map[string]markdown.LocalArtifacts

func newDownloadSnapshot(dir string) downloadSnapshot {
	return sync.OnceValue(func() map[string]markdown.LocalArtifacts {
		return markdown.ScanLocalDownloads(dir)
	})
}

func (m *Model) scanDownloadsCmd() tea.Cmd {
	m.scanID++
	m.localSnapshot = newDownloadSnapshot(m.settings.OutputDir)
	return scanDownloads(m.scanID, m.localSnapshot)
}

func scanDownloads(id uint64, snapshot downloadSnapshot) tea.Cmd {
	return func() tea.Msg {
		return localDownloadsMsg{id, snapshot()}
	}
}

func (m *Model) startCatalogueLoad() tea.Cmd {
	if m.bgSyncing {
		return nil
	}
	m.catalogueID++
	m.bgSyncing = true
	return m.loadCatalogueCmd()
}

func (m Model) openCatalogue(target screenState, refresh bool) (tea.Model, tea.Cmd) {
	m.screen = target
	if len(m.allModules) == 0 {
		m.loadingTarget = target
		m.screen = viewLoading
	}
	if refresh || !m.syncedOnce {
		cmd := m.startCatalogueLoad()
		if refresh && cmd != nil {
			cmd = tea.Batch(cmd, m.scanDownloadsCmd())
		}
		return m, cmd
	}
	return m, nil
}

func (m *Model) changeAcademySession(cookies string) {
	if cookies == m.settings.Cookies {
		return
	}
	m.settings.Cookies = cookies
	m.sessionID++
	m.catalogueID++
	m.bgSyncing, m.syncedOnce, m.usedAuth = false, false, false
	m.allModules, m.rows = nil, nil
	m.cursor, m.scrollOffset = 0, 0
	m.selectedIDs = make(map[string]bool)
	m.allPaths, m.filteredPath = nil, nil
	m.pathsLoading = false
	m.pathError = ""
}

// A refresh or an asynchronous [LOCAL] update can move the current row.
func (m *Model) rebuildCatalogueRows() {
	if m.cursor < 0 || m.cursor >= len(m.rows) {
		m.rebuildRows()
		return
	}
	before := m.rows[m.cursor]
	m.rebuildRows()
	for i, row := range m.rows {
		if sameCatalogueRow(before, row) {
			m.cursor = i
			m.clampBrowserScroll()
			return
		}
	}
}

func sameCatalogueRow(a, b browserRow) bool {
	if a.isHeader || b.isHeader {
		return a.isHeader && b.isHeader && a.area == b.area
	}
	if a.mod.ID > 0 && b.mod.ID > 0 {
		return a.mod.ID == b.mod.ID
	}
	return a.mod.Slug != "" && a.mod.Slug == b.mod.Slug
}

func (m *Model) applyCatalogue(msg catalogueLoadedMsg) tea.Cmd {
	if !m.bgSyncing || msg.requestID != m.catalogueID {
		return nil
	}
	m.bgSyncing = false
	if msg.err != nil {
		m.errMsg = msg.err.Error()
		if m.screen == viewLoading {
			m.screen = viewHome
			m.homeNotice = "[!] Error cargando catalogo: " + m.errMsg
		} else if len(m.allModules) > 0 {
			m.statusMsg = "No se pudo actualizar el catalogo. Mostrando la copia local."
		}
		return nil
	}
	if m.usedAuth && !msg.usedAuth {
		m.statusMsg = "Progreso sin actualizar. Mostrando la última copia de tu sesión."
		m.errMsg = m.statusMsg
		return nil
	}
	// A public entry uses its slug as key until the authenticated API supplies an ID.
	for _, mod := range msg.modules {
		if mod.ID > 0 && m.selectedIDs[mod.Slug] {
			delete(m.selectedIDs, mod.Slug)
			m.selectedIDs[moduleKey(mod)] = true
		}
	}
	m.allModules, m.usedAuth, m.syncedOnce = msg.modules, msg.usedAuth, true
	m.errMsg, m.statusMsg = "", msg.warning
	m.rebuildCatalogueRows()
	if m.screen == viewLoading {
		m.screen = m.loadingTarget
	}
	writer, key := m.cacheWriter, ""
	if msg.usedAuth {
		key = m.catalogueSessionKey()
	}
	return func() tea.Msg { return writer.save(msg, key) }
}
