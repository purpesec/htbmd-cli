package tui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func (m Model) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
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
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
			// Home menu items start at Y=13 (banner 6 + subtitle 2 + status 2 + box border 1 + header 2)
			rowY := msg.Y - 13
			if rowY >= 0 && rowY < len(homeMenuItems) {
				m.homeCursor = rowY
				return m.executeHomeChoice(rowY)
			}
		}
	case viewAreas:
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft && msg.Y == 0 {
			if tab := detectDownloadNavClick(msg.X); tab > 0 {
				return m.switchDownloadTab(tab)
			}
		}
		if msg.Button == tea.MouseButtonWheelUp && m.areaCursor > 0 {
			m.areaCursor--
			return m, nil
		}
		if msg.Button == tea.MouseButtonWheelDown && m.areaCursor < len(bulkAreaOrder)-1 {
			m.areaCursor++
			return m, nil
		}
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
			rowY := msg.Y - 5
			if rowY >= 0 && rowY < len(bulkAreaOrder) {
				m.areaCursor = rowY
				return m.startAreaBulkExport(bulkAreaOrder[rowY])
			}
		}
	case viewPaths:
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft && msg.Y == 0 {
			m.pathSearchActive = false
			m.pathSearch.Blur()
			if tab := detectDownloadNavClick(msg.X); tab > 0 {
				return m.switchDownloadTab(tab)
			}
		}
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
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
			rowY := msg.Y - 5
			if rowY >= 0 {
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
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft && msg.Y == 0 {
			m.searchActive = false
			m.searchInput.Blur()
			if tab := detectDownloadNavClick(msg.X); tab > 0 {
				return m.switchDownloadTab(tab)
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
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
			// Rows start at Y=5 (top border + title + tabs + search + separator)
			rowY := msg.Y - 5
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
			if msg.Y == 0 {
				if tab := detectLabsNavClick(msg.X); tab > 0 {
					return m.switchLabsTab(tab)
				}
			}
			// Clicking the "[a] Auto 1-clic: ..." banner at Y=3 (when scrolled to top) launches [a].
			if msg.Y == 3 && m.automation.view.YOffset == 0 && !m.automation.enumInputActive {
				return m.triggerAutomationAuto()
			}
		}
		var cmd tea.Cmd
		m.automation.view, cmd = m.automation.view.Update(msg)
		return m, cmd
	case viewLabsMachines:
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft && msg.Y == 0 {
			m.labsSearchActive = false
			m.labsSearch.Blur()
			if tab := detectLabsNavClick(msg.X); tab > 0 {
				return m.switchLabsTab(tab)
			}
		}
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
			vh := max(6, m.height-11)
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
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft && msg.Y == 0 {
			m.wuSearchActive = false
			m.wuSearch.Blur()
			if tab := detectLabsNavClick(msg.X); tab > 0 {
				return m.switchLabsTab(tab)
			}
		}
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
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft && msg.Y == 0 {
			if m.statsContext == "labs" {
				if tab := detectLabsNavClick(msg.X); tab > 0 {
					return m.switchLabsTab(tab)
				}
			} else {
				if tab := detectDownloadNavClick(msg.X); tab > 0 {
					return m.switchDownloadTab(tab)
				}
			}
		}
		if m.statsReady {
			var cmd tea.Cmd
			m.statsView, cmd = m.statsView.Update(msg)
			return m, cmd
		}
	}
	return m, nil
}
