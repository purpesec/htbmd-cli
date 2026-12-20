package tui

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/labs"
	"github.com/purpesec/htbmd-cli/internal/markdown"
)

type ansiPalette struct {
	rst, htb, grn, cyn, yel, red, pur, dim, bld string
}

func getPalette() ansiPalette {
	if os.Getenv("NO_COLOR") != "" {
		return ansiPalette{}
	}
	return ansiPalette{
		rst: "\033[0m",
		htb: "\033[1;38;5;154m",
		grn: "\033[38;5;114m",
		cyn: "\033[38;5;81m",
		yel: "\033[38;5;221m",
		red: "\033[38;5;203m",
		pur: "\033[38;5;177m",
		dim: "\033[38;5;242m",
		bld: "\033[1;38;5;255m",
	}
}

// RenderAcademyDashboard writes the colored ASCII HTB Academy progress telemetry.
func RenderAcademyDashboard(w io.Writer, r academy.ProgressReport, outputRoot string) {
	renderAcademyDashboard(w, r, newDownloadSnapshot(outputRoot))
}

func renderAcademyDashboard(w io.Writer, r academy.ProgressReport, snapshot downloadSnapshot) {
	p := getPalette()
	sep := strings.Repeat("=", 74)
	var localMap map[string]markdown.LocalArtifacts
	if len(r.ModulesInProgress) > 0 || len(r.CompletedModules) > 0 {
		localMap = snapshot()
	}

	fmt.Fprintf(w, "\n%s%s%s\n", p.dim, sep, p.rst)
	fmt.Fprintf(w, "  %s[+] HTB ACADEMY // TELEMETRY & PROGRESS%s\n", p.htb, p.rst)
	fmt.Fprintf(w, "%s%s%s\n", p.dim, sep, p.rst)

	plan := r.User.Plan
	if plan == "" {
		plan = "Free"
	}
	fmt.Fprintf(w, "  %sUSER    :%s %s%s%s (%s)     %sCUBES   :%s %s%d%s\n",
		p.dim, p.rst, p.bld, r.User.Name, p.rst, plan, p.dim, p.rst, p.htb, r.User.Cubes, p.rst)
	fmt.Fprintf(w, "  %sLEVEL   :%s Lv.%d %s     %sVOUCHERS:%s %d\n",
		p.dim, p.rst, r.User.Level, r.User.LevelTitle, p.dim, p.rst, r.User.ExamVouchers)

	levelTotal := r.User.LevelXP + r.User.XPUntilNextLevel
	xpPct := 0.0
	if levelTotal > 0 {
		xpPct = float64(r.User.LevelXP) * 100.0 / float64(levelTotal)
	}
	fmt.Fprintf(w, "  %sXP      :%s %s%s%s %d / %d XP %s(%d XP to Lv.%d)%s\n",
		p.dim, p.rst, p.htb, ProgressBar(xpPct, 20), p.rst,
		r.User.LevelXP, levelTotal, p.dim, r.User.XPUntilNextLevel, r.User.Level+1, p.rst)
	fmt.Fprintf(w, "  %sMODULES :%s %d total | %d unlocked | %s%d in progress%s | %s%d completed%s\n",
		p.dim, p.rst, r.TotalModules, r.UnlockedModules,
		p.yel, r.InProgressCount, p.rst, p.grn, r.CompletedCount, p.rst)

	if len(r.Categories) > 0 {
		fmt.Fprintf(w, "\n  %s[ CATEGORIES ]%s\n", p.cyn, p.rst)
		for _, c := range r.Categories {
			fmt.Fprintf(w, "  %-11s %s%s%s %5.1f%%  %s(%d / %d completed)%s\n",
				c.Name, p.htb, ProgressBar(c.CompletionPercentage, 22), p.rst,
				c.CompletionPercentage, p.dim, c.Completed, c.Total, p.rst)
		}
	}

	var activePaths []academy.PathSummary
	for _, pt := range r.Paths {
		if pt.Enrolled || pt.Progress > 0 {
			activePaths = append(activePaths, pt)
		}
	}
	if len(activePaths) > 0 {
		fmt.Fprintf(w, "\n  %s[ ENROLLED & ACTIVE PATHS ]%s\n", p.cyn, p.rst)
		for _, pt := range activePaths {
			marker := " "
			if pt.Enrolled {
				marker = "*"
			}
			cert := "----"
			if pt.CertAcronym != "" {
				cert = pt.CertAcronym
			}
			fmt.Fprintf(w, "  %s%s%s [%-4s] %-34s %s%s%s %5.1f%% %s(%2d mods)%s\n",
				p.htb, marker, p.rst, cert, Truncate(pt.Title, 34), p.htb, ProgressBar(pt.Progress, 16), p.rst,
				pt.Progress, p.dim, pt.ModulesCount, p.rst)
		}
		fmt.Fprintf(w, "  %s(* = enrolled path)%s\n", p.dim, p.rst)
	}

	if len(r.ModulesInProgress) > 0 {
		fmt.Fprintf(w, "\n  %s[ MODULES IN PROGRESS (%d) ]%s\n", p.cyn, len(r.ModulesInProgress), p.rst)
		limit := min(len(r.ModulesInProgress), 20)
		for _, m := range r.ModulesInProgress[:limit] {
			localTag := ""
			if localMap[m.Slug].Any() {
				localTag = " " + p.htb + "[LOCAL]" + p.rst
			}
			secInfo := ""
			if m.SectionsCount > 0 {
				secInfo = fmt.Sprintf("(%d/%d)", m.CompletedSections, m.SectionsCount)
			}
			fmt.Fprintf(w, "  %s#%3d%s %s %-34s %s%s%s %3d%% %s%-7s%s%s\n",
				p.dim, m.ID, p.rst, academy.AreaShortTag(m.Area), Truncate(m.Name, 34),
				p.yel, ProgressBar(float64(m.Progress), 14), p.rst,
				m.Progress, p.dim, secInfo, p.rst, localTag)
		}
	} else {
		fmt.Fprintf(w, "\n  %s[ MODULES IN PROGRESS ]%s\n  %sNo modules with partial progress yet.%s\n", p.cyn, p.rst, p.dim, p.rst)
	}

	if len(r.CompletedModules) > 0 {
		fmt.Fprintf(w, "\n  %s[ COMPLETED MODULES (%d) ]%s\n", p.cyn, len(r.CompletedModules), p.rst)
		limit := min(len(r.CompletedModules), 15)
		for _, m := range r.CompletedModules[:limit] {
			localTag := ""
			if localMap[m.Slug].Any() {
				localTag = " " + p.htb + "[LOCAL]" + p.rst
			}
			fmt.Fprintf(w, "  %s[+]%s #%3d %s %s%s\n", p.grn, p.rst, m.ID, academy.AreaShortTag(m.Area), m.Name, localTag)
		}
	}

	for _, warn := range r.Warnings {
		fmt.Fprintf(w, "\n  %s[!] %s%s\n", p.yel, warn, p.rst)
	}
}

// RenderLabsDashboard writes the colored ASCII HTB Labs v4 progress telemetry.
func RenderLabsDashboard(w io.Writer, r labs.ProgressReport) {
	p := getPalette()
	sep := strings.Repeat("=", 74)

	fmt.Fprintf(w, "\n%s%s%s\n", p.dim, sep, p.rst)
	fmt.Fprintf(w, "  %s[+] HTB LABS // PROFILE, OWNS & ACTIVITY%s\n", p.htb, p.rst)
	fmt.Fprintf(w, "%s%s%s\n", p.dim, sep, p.rst)

	pr := r.Profile
	rankStr := pr.Rank
	if rankStr == "" {
		rankStr = "Unranked"
	}
	if pr.NextRank != "" {
		rankStr = fmt.Sprintf("%s -> %s", rankStr, pr.NextRank)
	}
	rankingTxt := "-"
	if pr.Ranking > 0 {
		rankingTxt = fmt.Sprintf("#%d", pr.Ranking)
	}
	teamSuffix := ""
	if pr.TeamName != "" {
		teamSuffix = fmt.Sprintf("  |  Team: %s", pr.TeamName)
	}

	fmt.Fprintf(w, "  %sUSER    :%s %s%s%s (%s)%s\n", p.dim, p.rst, p.bld, pr.Name, p.rst, pr.Subscription, teamSuffix)
	fmt.Fprintf(w, "  %sRANK    :%s %s     %sGLOBAL :%s %s%s%s     %sPOINTS:%s %s%d%s\n",
		p.dim, p.rst, rankStr, p.dim, p.rst, p.htb, rankingTxt, p.rst, p.dim, p.rst, p.htb, pr.Points, p.rst)
	fmt.Fprintf(w, "  %sPROG    :%s %s%s%s %5.1f%%\n",
		p.dim, p.rst, p.htb, ProgressBar(pr.CurrentRankProgress, 20), p.rst, pr.CurrentRankProgress)
	fmt.Fprintf(w, "  %sOWNS    :%s User %s%d%s | Root %s%d%s | Bloods %s%d/%d%s | Respect %d\n",
		p.dim, p.rst, p.grn, pr.UserOwns, p.rst, p.htb, pr.SystemOwns, p.rst,
		p.red, pr.UserBloods, pr.SystemBloods, p.rst, pr.Respects)

	if len(r.MachinesOS) > 0 {
		fmt.Fprintf(w, "\n  %s[ MACHINES BY OS ]%s\n", p.cyn, p.rst)
		for _, osStat := range r.MachinesOS {
			fmt.Fprintf(w, "  %-11s %s%s%s %5.1f%%  %s(%d / %d owned)%s\n",
				osStat.Name, p.htb, ProgressBar(osStat.Percentage, 22), p.rst,
				osStat.Percentage, p.dim, osStat.Owned, osStat.Total, p.rst)
		}
	}
	if len(r.Challenges) > 0 {
		var active []labs.ChallengeCat
		totalSolved, totalAll := 0, 0
		for _, ch := range r.Challenges {
			totalSolved += ch.Solved
			totalAll += ch.Total
			if ch.Solved > 0 {
				active = append(active, ch)
			}
		}
		fmt.Fprintf(w, "\n  %s[ CHALLENGES ]%s %s(%d / %d flags solved)%s\n", p.cyn, p.rst, p.dim, totalSolved, totalAll, p.rst)
		show := active
		if len(show) == 0 {
			show = r.Challenges[:min(len(r.Challenges), 6)]
		}
		for _, ch := range show {
			fmt.Fprintf(w, "  %-14s %s%s%s %5.1f%%  %s(%d / %d solved)%s\n",
				ch.Category, p.cyn, ProgressBar(ch.Percentage, 20), p.rst,
				ch.Percentage, p.dim, ch.Solved, ch.Total, p.rst)
		}
	}
	if len(r.Sherlocks) > 0 {
		var active []labs.ChallengeCat
		totalSolved, totalAll := 0, 0
		for _, sh := range r.Sherlocks {
			totalSolved += sh.Solved
			totalAll += sh.Total
			if sh.Solved > 0 {
				active = append(active, sh)
			}
		}
		fmt.Fprintf(w, "\n  %s[ SHERLOCKS (BLUE TEAM / DFIR) ]%s %s(%d / %d flags solved)%s\n", p.cyn, p.rst, p.dim, totalSolved, totalAll, p.rst)
		show := active
		if len(show) == 0 {
			show = r.Sherlocks[:min(len(r.Sherlocks), 5)]
		}
		for _, sh := range show {
			fmt.Fprintf(w, "  %-14s %s%s%s %5.1f%%  %s(%d / %d solved)%s\n",
				sh.Category, p.htb, ProgressBar(sh.Percentage, 20), p.rst,
				sh.Percentage, p.dim, sh.Solved, sh.Total, p.rst)
		}
	}
	if len(r.ProLabs) > 0 {
		var started []labs.ProLabEntry
		for _, pl := range r.ProLabs {
			if pl.OwnedFlags > 0 || pl.Percentage > 0 {
				started = append(started, pl)
			}
		}
		fmt.Fprintf(w, "\n  %s[ PRO LABS ]%s %s(%d / %d started)%s\n", p.cyn, p.rst, p.dim, len(started), len(r.ProLabs), p.rst)
		if len(started) == 0 {
			fmt.Fprintf(w, "  %sNo Pro Labs started yet.%s\n", p.dim, p.rst)
		} else {
			for _, pl := range started {
				fmt.Fprintf(w, "  %-16s %s%s%s %5.1f%%  %s(%d / %d flags)%s\n",
					pl.Name, p.pur, ProgressBar(pl.Percentage, 20), p.rst,
					pl.Percentage, p.dim, pl.OwnedFlags, pl.TotalFlags, p.rst)
			}
		}
	}
	if len(r.Activity) > 0 {
		fmt.Fprintf(w, "\n  %s[ RECENT ACTIVITY ]%s\n", p.cyn, p.rst)
		for _, act := range r.Activity {
			tag := act.Type
			if tag == "" {
				tag = strings.ToUpper(act.Object)
			}
			pts := ""
			if act.Points > 0 {
				pts = fmt.Sprintf(" (+%d pts)", act.Points)
			}
			fmt.Fprintf(w, "  %s%-10s%s %s[%-6s]%s %-28s %s%s%s\n",
				p.dim, act.Date, p.rst, p.htb, tag, p.rst, act.Name, p.dim, act.Object+pts, p.rst)
		}
	}
	for _, warn := range r.Warnings {
		fmt.Fprintf(w, "\n  %s[!] %s%s\n", p.yel, warn, p.rst)
	}
}
