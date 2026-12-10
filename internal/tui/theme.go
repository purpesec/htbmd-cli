package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/purpesec/htbmd-cli/internal/academy"
)

const AsciiBanner = `  ██╗  ██╗████████╗██████╗ ██████╗ ███╗   ███╗██████╗
  ██║  ██║╚══██╔══╝██╔══██╗╚════██╗████╗ ████║██╔══██╗
  ███████║   ██║   ██████╔╝ █████╔╝██╔████╔██║██║  ██║
  ██╔══██║   ██║   ██╔══██╗██╔═══╝ ██║╚██╔╝██║██║  ██║
  ██║  ██║   ██║   ██████╔╝███████╗██║ ╚═╝ ██║██████╔╝
  ╚═╝  ╚═╝   ╚═╝   ╚═════╝ ╚══════╝╚═╝     ╚═╝╚═════╝`

// RenderBanner returns the styled two-tone ANSI-Shadow HTB2MD logo.
func RenderBanner() string {
	c2 := stCyan.Bold(true)
	lines := []string{
		"  " + stHTB.Render("██╗  ██╗████████╗██████╗ ") + c2.Render("██████╗ ") + stHTB.Render("███╗   ███╗██████╗ "),
		"  " + stHTB.Render("██║  ██║╚══██╔══╝██╔══██╗") + c2.Render("╚════██╗") + stHTB.Render("████╗ ████║██╔══██╗"),
		"  " + stHTB.Render("███████║   ██║   ██████╔╝") + c2.Render(" █████╔╝") + stHTB.Render("██╔████╔██║██║  ██║"),
		"  " + stHTB.Render("██╔══██║   ██║   ██╔══██╗") + c2.Render("██╔═══╝ ") + stHTB.Render("██║╚██╔╝██║██║  ██║"),
		"  " + stHTB.Render("██║  ██║   ██║   ██████╔╝") + c2.Render("███████╗") + stHTB.Render("██║ ╚═╝ ██║██████╔╝"),
		"  " + stHTB.Render("╚═╝  ╚═╝   ╚═╝   ╚═════╝ ") + c2.Render("╚══════╝") + stHTB.Render("╚═╝     ╚═╝╚═════╝ "),
	}
	return strings.Join(lines, "\n")
}

// RenderSubtitle returns the console tagline with "by purpe" branding.
func RenderSubtitle(section string) string {
	return "  " + stText.Render(section) + stDim.Render("  ·  by ") + stPurple.Bold(true).Render("purpe")
}

var (
	colHTB    = lipgloss.Color("#9fef00")
	colGreen  = lipgloss.Color("#4ade80")
	colCyan   = lipgloss.Color("#38bdf8")
	colYellow = lipgloss.Color("#facc15")
	colRed    = lipgloss.Color("#f87171")
	colPurple = lipgloss.Color("#c084fc")
	colText   = lipgloss.Color("#e2e8f0")
	colDim    = lipgloss.Color("#64748b")
	colBorder = lipgloss.Color("#334155")
	colRowBg  = lipgloss.Color("#16202a")

	stHTB     = lipgloss.NewStyle().Foreground(colHTB).Bold(true)
	stGreen   = lipgloss.NewStyle().Foreground(colGreen)
	stCyan    = lipgloss.NewStyle().Foreground(colCyan)
	stYellow  = lipgloss.NewStyle().Foreground(colYellow)
	stRed     = lipgloss.NewStyle().Foreground(colRed)
	stPurple  = lipgloss.NewStyle().Foreground(colPurple)
	stText    = lipgloss.NewStyle().Foreground(colText)
	stBold    = lipgloss.NewStyle().Foreground(lipgloss.Color("#ffffff")).Bold(true)
	stDim     = lipgloss.NewStyle().Foreground(colDim)
	stTabOn    = lipgloss.NewStyle().Foreground(lipgloss.Color("#0b1117")).Background(colHTB).Bold(true).Padding(0, 1)
	stSubTabOn = lipgloss.NewStyle().Foreground(colCyan).Background(colRowBg).Bold(true).Padding(0, 1)
	stTabOff   = lipgloss.NewStyle().Foreground(colDim)
	stRowSel  = lipgloss.NewStyle().Background(colRowBg).Foreground(lipgloss.Color("#ffffff")).Bold(true)
	stBox     = lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(colBorder)
	stBoxHTB  = lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(colHTB)
)

func areaStyle(area string) lipgloss.Style {
	switch academy.NormalizeArea(area) {
	case "Offensive":
		return stRed
	case "Defensive":
		return stCyan
	case "General":
		return stGreen
	case "Purple":
		return stPurple
	case "LetsDefend":
		return stCyan.Bold(true)
	default:
		return stDim
	}
}

// difficultyPlain returns a fixed 6-char ASCII difficulty badge (e.g. [VEZY], [EASY], [MED ], [HARD]).
func difficultyPlain(diff string) string {
	switch strings.ToLower(strings.TrimSpace(diff)) {
	case "fundamental", "fundamentals":
		return "[FUND]"
	case "very easy":
		return "[VEZY]"
	case "easy":
		return "[EASY]"
	case "medium":
		return "[MED ]"
	case "hard":
		return "[HARD]"
	case "insane":
		return "[INSN]"
	default:
		return "      "
	}
}

// difficultyStyled returns a colorized fixed 6-char difficulty badge.
func difficultyStyled(diff string) string {
	tag := difficultyPlain(diff)
	switch tag {
	case "[FUND]", "[VEZY]":
		return stCyan.Render(tag)
	case "[EASY]":
		return stGreen.Render(tag)
	case "[MED ]":
		return stYellow.Render(tag)
	case "[HARD]":
		return stRed.Render(tag)
	case "[INSN]":
		return stPurple.Bold(true).Render(tag)
	default:
		return stDim.Render(tag)
	}
}

// ProgressBar renders an ASCII progress bar like [####------].
func ProgressBar(pct float64, width int) string {
	if width < 4 {
		width = 10
	}
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	filled := int((pct/100.0)*float64(width) + 0.5)
	if pct > 0 && filled == 0 {
		filled = 1
	}
	if filled > width {
		filled = width
	}
	return "[" + strings.Repeat("#", filled) + strings.Repeat("-", width-filled) + "]"
}

func Truncate(s string, maxLen int) string {
	if maxLen <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	if maxLen <= 2 {
		return string(runes[:maxLen])
	}
	return string(runes[:maxLen-2]) + ".."
}

func FormatDurationMMSS(d time.Duration) string {
	sec := int(d.Seconds())
	if sec < 0 {
		sec = 0
	}
	return fmt.Sprintf("%02d:%02d", sec/60, sec%60)
}
