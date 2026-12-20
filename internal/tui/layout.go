package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func (m Model) tooSmall() bool {
	return m.width < 40 || m.height < 12
}

// Measure terminal cells, not bytes or runes. A title or notice must never
// add a row and move the click targets below it.
func clip(text string, width int) string {
	if width <= 0 {
		return ""
	}
	if strings.ContainsAny(text, "\r\n\t") {
		text = strings.Join(strings.Fields(text), " ")
	}
	return ansi.Truncate(text, width, "…")
}

func cell(text string, width int) string {
	text = clip(text, width)
	return text + strings.Repeat(" ", max(0, width-lipgloss.Width(text)))
}

func edges(left, right string, width int) string {
	space := width - lipgloss.Width(right)
	if right == "" || space <= 1 {
		return clip(left, width)
	}
	return cell(left, space-1) + " " + right
}

func rule(width int) string {
	return stDim.Render(strings.Repeat("─", max(0, width)))
}

// Keep complete key/action pairs on screen, in priority order.
func shortcuts(width int, hints ...string) string {
	line := ""
	for _, hint := range hints {
		key, action, _ := strings.Cut(hint, " ")
		sep := ""
		if line != "" {
			sep = "   "
		}
		if lipgloss.Width(line)+len(sep)+lipgloss.Width(hint) > width {
			continue
		}
		line += sep + stHTB.Render(key) + " " + stDim.Render(action)
	}
	return line
}

type tabBar struct {
	text  string
	spans [][2]int
}

func (b tabBar) hit(x int) int {
	for i, span := range b.spans {
		if x >= span[0] && x < span[1] {
			return i + 1
		}
	}
	return 0
}

// Spans include the visible delimiters. Selected tabs stay identifiable
// without ANSI colors and have the same width as inactive tabs.
func tabs(prefix string, labels []string, active int, style lipgloss.Style) tabBar {
	b := tabBar{text: prefix}
	for i, label := range labels {
		if b.text != "" {
			b.text += " "
		}
		start := lipgloss.Width(b.text)
		if i+1 == active {
			b.text += style.Render("[" + label + "]")
		} else {
			b.text += stTabOff.Render(" " + label + " ")
		}
		b.spans = append(b.spans, [2]int{start, lipgloss.Width(b.text)})
	}
	return b
}

func (m Model) navigation(labs bool, active int) tabBar {
	name := stHTB.Render("HTB ACADEMY")
	labels, short := []string{"Módulos", "Paths", "Áreas", "Progreso"}, []string{"Mód", "Paths", "Áreas", "Prog"}
	style := stTabOn
	if labs {
		name = stCyan.Bold(true).Render("HTB LABS")
		labels, short = []string{"Máquinas", "Writeups", "Progreso"}, []string{"Máq", "Notas", "Prog"}
		style = style.Background(colCyan)
	}
	for i := range labels {
		labels[i] = fmt.Sprintf("%d %s", i+1, labels[i])
		short[i] = fmt.Sprintf("%d %s", i+1, short[i])
	}
	for _, prefix := range []string{name, ""} {
		b := tabs(prefix, labels, active, style)
		if lipgloss.Width(b.text) <= m.width {
			return b
		}
	}
	return tabs("", short, active, style)
}

func (m Model) renderNav(labs bool, active int, extra string) string {
	bar := m.navigation(labs, active).text
	if lipgloss.Width(bar)+lipgloss.Width(extra)+1 <= m.width {
		return edges(bar, extra, m.width)
	}
	return bar
}

func (m Model) renderDownloadSubnav(active int, extra string) string {
	return m.renderNav(false, active, extra)
}

func (m Model) renderLabsSubnav(active int, extra string) string {
	return m.renderNav(true, active, extra)
}
