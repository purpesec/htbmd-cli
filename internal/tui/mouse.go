package tui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func (m Model) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if m.screen == viewBrowser && m.browserHelp {
		return m, nil
	}
	click := msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft
	if click && msg.Y == 0 {
		switch m.screen {
		case viewBrowser, viewAreas, viewPaths, viewStats, viewLabsMachines, viewLabsWriteups, viewLabsAutomation:
			if (m.screen == viewLabsAutomation && m.automation.sudoIntent != "") || m.wuEditingStep != 0 {
				return m, nil
			}
			labs := m.screen == viewLabsMachines || m.screen == viewLabsWriteups || m.screen == viewLabsAutomation ||
				(m.screen == viewStats && m.statsContext == "labs")
			if tab := m.navigation(labs, 0).hit(msg.X); tab > 0 {
				if labs {
					return m.switchLabsTab(tab)
				}
				return m.switchDownloadTab(tab)
			}
		}
	}
	switch m.screen {
	case viewHome:
		if m.cfgLoginRunning {
			return m, nil
		}
		if msg.Button == tea.MouseButtonWheelUp && m.homeCursor > 0 {
			m.homeCursor--
			return m, nil
		}
		if msg.Button == tea.MouseButtonWheelDown && m.homeCursor < len(homeMenuItems)-1 {
			m.homeCursor++
			return m, nil
		}
		if click {
			l := m.homeLayout()
			rowY := msg.Y - l.firstRow
			if msg.X > l.left && msg.X < l.left+l.menuWidth-1 && rowY >= 0 && rowY < len(homeMenuItems) {
				m.homeCursor = rowY
				return m.executeHomeChoice(rowY)
			}
		}
	case viewAreas:
		if msg.Button == tea.MouseButtonWheelUp && m.areaCursor > 0 {
			m.areaCursor--
			return m, nil
		}
		if msg.Button == tea.MouseButtonWheelDown && m.areaCursor < len(bulkAreaOrder)-1 {
			m.areaCursor++
			return m, nil
		}
		if click && msg.X > 0 && msg.X < min(94, m.width)-1 {
			rowY := msg.Y - areaFirstRow
			if rowY >= 0 && rowY < len(bulkAreaOrder) {
				m.areaCursor = rowY
				return m.startAreaBulkExport(bulkAreaOrder[rowY])
			}
		}
	case viewPaths:
		if msg.Button == tea.MouseButtonWheelUp && m.pathCursor > 0 {
			m.pathCursor--
			m.clampPathScroll()
			return m, nil
		}
		if msg.Button == tea.MouseButtonWheelDown && m.pathCursor < len(m.filteredPath)-1 {
			m.pathCursor++
			m.clampPathScroll()
			return m, nil
		}
		if click && !m.pathsLoading && msg.X > 0 && msg.X < m.width-1 {
			rowY := msg.Y - listFirstRow
			if rowY >= 0 && rowY < m.listViewportHeight() {
				idx := m.pathScroll + rowY
				if idx >= 0 && idx < len(m.filteredPath) {
					m.pathSearchActive = false
					m.pathSearch.Blur()
					now := time.Now()
					if idx == m.lastClickIdx && now.Sub(m.lastClickAt) < 450*time.Millisecond {
						m.pathCursor = idx
						m.lastClickIdx = -1
						return m.triggerPathEnter()
					}
					m.pathCursor = idx
					m.lastClickIdx = idx
					m.lastClickAt = now
					m.clampPathScroll()
				}
			}
		}
	case viewBrowser:
		if click && msg.Y == 1 {
			if tab := m.areaTabs().hit(msg.X); tab > 0 {
				m.searchActive = false
				m.searchInput.Blur()
				m.setArea(tab)
				return m, nil
			}
		}
		if msg.Button == tea.MouseButtonWheelUp {
			if m.cursor > 0 {
				m.cursor--
				m.clampBrowserScroll()
			}
			return m, nil
		}
		if msg.Button == tea.MouseButtonWheelDown {
			if m.cursor < len(m.rows)-1 {
				m.cursor++
				m.clampBrowserScroll()
			}
			return m, nil
		}
		if click && msg.X > 0 && msg.X <= m.browserListWidth() {
			rowY := msg.Y - listFirstRow
			if rowY >= 0 && rowY < m.listViewportHeight() {
				idx := m.scrollOffset + rowY
				if idx >= 0 && idx < len(m.rows) {
					m.searchActive = false
					m.searchInput.Blur()
					now := time.Now()
					if idx == m.lastClickIdx && now.Sub(m.lastClickAt) < 450*time.Millisecond {
						m.cursor = idx
						m.lastClickIdx = -1
						return m.triggerBrowserEnter()
					}
					m.cursor = idx
					m.lastClickIdx = idx
					m.lastClickAt = now
					m.clampBrowserScroll()
				}
			}
		}
	case viewLabsAutomation:
		if m.automation.sudoIntent != "" {
			return m, nil
		}
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
			// Clicking the "[a] Auto 1-clic: ..." banner at Y=3 (when scrolled to top) launches [a].
			if msg.Y == 3 && m.automation.view.YOffset == 0 && !m.automation.enumInputActive {
				return m.triggerAutomationAuto()
			}
		}
		var cmd tea.Cmd
		m.automation.view, cmd = m.automation.view.Update(msg)
		return m, cmd
	case viewLabsMachines:
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft && msg.Y == 1 {
			m.labsSearchActive = false
			m.labsSearch.Blur()
			if scope, ok := m.detectLabsCatClick(msg.X); ok {
				m.labsScope = scope
				m.labsCursor = 0
				m.rebuildLabsMachines()
				return m, nil
			}
		}
		if msg.Button == tea.MouseButtonWheelUp && m.labsCursor > 0 {
			m.labsCursor--
			m.clampLabsScroll()
			return m, nil
		}
		if msg.Button == tea.MouseButtonWheelDown && m.labsCursor < len(m.labsFiltered)-1 {
			m.labsCursor++
			m.clampLabsScroll()
			return m, nil
		}
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft &&
			m.wuEditingStep == 0 && !m.labsLoading && msg.X > 0 && msg.X <= m.labsMachinesListWidth() {
			// Rows start at Y=5 (subnav + cat tabs + box border + search + separator)
			rowY := msg.Y - 5
			vh := m.labsListHeight()
			if rowY >= 0 && rowY < vh {
				idx := m.labsScroll + rowY
				if idx >= 0 && idx < len(m.labsFiltered) {
					m.labsCursor = idx
					m.clampLabsScroll()
					return m.openLabsAutomation(m.labsFiltered[idx])
				}
			}
		}
	case viewLabsWriteups:
		if msg.Button == tea.MouseButtonWheelUp && m.wuCursor > 0 {
			m.wuCursor--
			m.rebuildWriteupsList()
			return m, nil
		}
		if msg.Button == tea.MouseButtonWheelDown && m.wuCursor < len(m.wuList)-1 {
			m.wuCursor++
			m.rebuildWriteupsList()
			return m, nil
		}
	case viewStats:
		if m.statsReady {
			var cmd tea.Cmd
			m.statsView, cmd = m.statsView.Update(msg)
			return m, cmd
		}
	}
	return m, nil
}
