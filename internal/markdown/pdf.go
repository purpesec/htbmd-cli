package markdown

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// ErrNoPDFEngine indicates that no supported PDF converter was found on the machine.
var ErrNoPDFEngine = errors.New("no PDF engine found (Linux: sudo apt install -y weasyprint | Windows: Edge/Chrome)")

const pdfCSS = `
@page { size: A4; margin: 16mm 15mm; }
* { box-sizing: border-box; }
body {
  font-family: "Inter", "Segoe UI", "DejaVu Sans", "Liberation Sans", Arial, sans-serif;
  font-size: 10.5pt;
  line-height: 1.55;
  color: #1a202c;
  margin: 0;
  padding: 0;
}
h1, h2, h3, h4, h5, h6 {
  color: #0f172a;
  margin-top: 1.4em;
  margin-bottom: 0.5em;
  line-height: 1.25;
  page-break-after: avoid;
  break-after: avoid;
}
h1 { font-size: 20pt; border-bottom: 2px solid #9fef00; padding-bottom: 6px; }
h2 { font-size: 15pt; border-bottom: 1px solid #e2e8f0; padding-bottom: 4px; }
h3 { font-size: 12.5pt; }
p { margin: 0.6em 0; }
a { color: #0369a1; text-decoration: none; word-break: break-all; }
code {
  font-family: "JetBrains Mono", "Fira Code", "DejaVu Sans Mono", Consolas, monospace;
  font-size: 9pt;
  background: #f1f5f9;
  color: #0f172a;
  padding: 1px 4px;
  border-radius: 3px;
}
pre {
  background: #0f172a;
  color: #e2e8f0;
  padding: 10px 12px;
  border-radius: 6px;
  overflow-x: hidden;
  white-space: pre-wrap;
  word-break: break-word;
  font-size: 8.5pt;
  line-height: 1.45;
  page-break-inside: avoid;
  break-inside: avoid;
  margin: 0.9em 0;
}
pre code { background: transparent; color: inherit; padding: 0; border-radius: 0; font-size: inherit; }
blockquote { margin: 0.8em 0; padding: 6px 12px; border-left: 4px solid #9fef00; background: #f8fafc; color: #334155; }
table { width: 100%; border-collapse: collapse; margin: 1em 0; font-size: 9.2pt; }
th, td { border: 1px solid #cbd5e1; padding: 6px 8px; text-align: left; vertical-align: top; word-break: break-word; }
th { background: #f1f5f9; font-weight: 600; color: #0f172a; }
tr { page-break-inside: avoid; break-inside: avoid; }
ul, ol { margin: 0.5em 0 0.8em 1.4em; padding: 0; }
li { margin: 0.25em 0; }
hr { border: 0; border-top: 1px solid #cbd5e1; margin: 1.4em 0; }
img { max-width: 100%; height: auto; display: block; margin: 12px auto; border: 1px solid #e2e8f0; border-radius: 4px; page-break-inside: avoid; break-inside: avoid; }
`

// DetectPDFEngine returns the name of the first available PDF backend, or "none".
func DetectPDFEngine() string {
	if _, err := exec.LookPath("weasyprint"); err == nil {
		return "weasyprint"
	}
	if name, _ := findHeadlessBrowser(); name != "" {
		return name
	}
	if _, err := exec.LookPath("wkhtmltopdf"); err == nil {
		return "wkhtmltopdf"
	}
	if _, err := exec.LookPath("pandoc"); err == nil {
		for _, eng := range []string{"typst", "xelatex", "lualatex", "pdflatex"} {
			if _, err := exec.LookPath(eng); err == nil {
				return "pandoc+" + eng
			}
		}
	}
	return "none"
}

// FindChromiumBrowser locates a locally installed Chromium-based browser
// (Brave, Edge, Chrome, Chromium, Vivaldi, Opera) for PDF export and browser SSO login.
func FindChromiumBrowser() (string, string) {
	if custom := strings.TrimSpace(os.Getenv("HTB_BROWSER")); custom != "" {
		if _, err := os.Stat(custom); err == nil {
			return strings.TrimSuffix(filepath.Base(custom), filepath.Ext(custom)), custom
		}
		if bin, err := exec.LookPath(custom); err == nil {
			return custom, bin
		}
	}
	names := []string{
		"brave-browser",
		"brave",
		"chromium",
		"chromium-browser",
		"google-chrome",
		"google-chrome-stable",
		"microsoft-edge",
		"msedge",
		"chrome",
		"vivaldi",
	}
	for _, n := range names {
		if bin, err := exec.LookPath(n); err == nil {
			return n, bin
		}
	}
	if runtime.GOOS == "windows" {
		localApp := os.Getenv("LOCALAPPDATA")
		winPaths := []struct {
			name string
			path string
		}{
			{"msedge", `C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`},
			{"msedge", `C:\Program Files\Microsoft\Edge\Application\msedge.exe`},
			{"chrome", `C:\Program Files\Google\Chrome\Application\chrome.exe`},
			{"chrome", `C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`},
			{"brave", `C:\Program Files\BraveSoftware\Brave-Browser\Application\brave.exe`},
			{"brave", `C:\Program Files (x86)\BraveSoftware\Brave-Browser\Application\brave.exe`},
		}
		if localApp != "" {
			winPaths = append(winPaths,
				struct{ name, path string }{"chrome", filepath.Join(localApp, `Google\Chrome\Application\chrome.exe`)},
				struct{ name, path string }{"brave", filepath.Join(localApp, `BraveSoftware\Brave-Browser\Application\brave.exe`)},
				struct{ name, path string }{"msedge", filepath.Join(localApp, `Microsoft\Edge\Application\msedge.exe`)},
				struct{ name, path string }{"vivaldi", filepath.Join(localApp, `Vivaldi\Application\vivaldi.exe`)},
				struct{ name, path string }{"opera", filepath.Join(localApp, `Programs\Opera\opera.exe`)},
			)
		}
		for _, c := range winPaths {
			if _, err := os.Stat(c.path); err == nil {
				return c.name, c.path
			}
		}
	}
	if runtime.GOOS == "darwin" {
		macPaths := []struct {
			name string
			path string
		}{
			{"chrome", "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"},
			{"brave", "/Applications/Brave Browser.app/Contents/MacOS/Brave Browser"},
			{"msedge", "/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge"},
			{"chromium", "/Applications/Chromium.app/Contents/MacOS/Chromium"},
		}
		for _, c := range macPaths {
			if _, err := os.Stat(c.path); err == nil {
				return c.name, c.path
			}
		}
	}
	return "", ""
}

func findHeadlessBrowser() (string, string) {
	return FindChromiumBrowser()
}

// ConvertToPDF converts markdownContent into pdfPath using the best available local engine.
func ConvertToPDF(title, markdownContent, targetDir, pdfPath string) (string, error) {
	return ConvertToPDFContext(context.Background(), title, markdownContent, targetDir, pdfPath)
}

func ConvertToPDFContext(ctx context.Context, title, markdownContent, targetDir, pdfPath string) (string, error) {
	finalPDF, err := filepath.Abs(pdfPath)
	if err != nil {
		return "", err
	}
	absDir, err := filepath.Abs(targetDir)
	if err != nil {
		return "", err
	}

	workDir, err := os.MkdirTemp(filepath.Dir(finalPDF), ".htb-render-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(workDir)
	absPDF := filepath.Join(workDir, "result.pdf")
	lastErr := ErrNoPDFEngine
	render := func(bin string, args ...string) bool {
		if err := os.Remove(absPDF); err != nil && !os.IsNotExist(err) {
			lastErr = err
			return false
		}
		if err := runCommandTimeout(ctx, 120*time.Second, absDir, bin, args...); err != nil {
			lastErr = err
			return false
		}
		if !FileNonEmpty(absPDF) {
			lastErr = fmt.Errorf("%s produced no PDF", filepath.Base(bin))
			return false
		}
		return true
	}
	bodyHTML := renderMarkdownBodyHTML(ctx, markdownContent)
	fullHTML := fmt.Sprintf(`<!DOCTYPE html>
<html lang="es">
<head>
<meta charset="utf-8">
<title>%s</title>
<style>%s</style>
</head>
<body>
%s
</body>
</html>
`, html.EscapeString(title), pdfCSS, bodyHTML)

	tmpFile, err := os.CreateTemp(absDir, ".htb-pdf-*.html")
	if err != nil {
		return "", fmt.Errorf("could not create temporary HTML for PDF: %w", err)
	}
	tmpHTML := tmpFile.Name()
	defer os.Remove(tmpHTML)

	if _, err := tmpFile.WriteString(fullHTML); err != nil {
		tmpFile.Close()
		return "", err
	}
	if err := tmpFile.Close(); err != nil {
		return "", err
	}

	if bin, err := exec.LookPath("weasyprint"); err == nil {
		if render(bin, tmpHTML, absPDF) {
			return "weasyprint", os.Rename(absPDF, finalPDF)
		}
	}

	if name, bin := findHeadlessBrowser(); bin != "" {
		fileURL := pathToFileURL(tmpHTML)
		args := []string{
			"--headless",
			"--disable-gpu",
			"--user-data-dir=" + filepath.Join(workDir, "profile"),
			"--print-to-pdf=" + absPDF,
			"--print-to-pdf-no-header",
		}
		if runtime.GOOS != "windows" {
			args = append(args, "--disable-dev-shm-usage")
		}
		args = append(args, fileURL)
		if render(bin, args...) {
			return name, os.Rename(absPDF, finalPDF)
		}
	}

	if bin, err := exec.LookPath("wkhtmltopdf"); err == nil {
		if render(bin, "--quiet", "--disable-local-file-access", "--allow", filepath.Join(absDir, "images"),
			"--disable-javascript", "--encoding", "utf-8", tmpHTML, absPDF) {
			return "wkhtmltopdf", os.Rename(absPDF, finalPDF)
		}
	}

	if pandocBin, err := exec.LookPath("pandoc"); err == nil {
		tmpMD, mdErr := os.CreateTemp(absDir, ".htb-pdf-*.md")
		if mdErr != nil {
			return "", mdErr
		}
		tmpMDPath := tmpMD.Name()
		defer os.Remove(tmpMDPath)
		if _, err := tmpMD.WriteString(StripFrontmatter(markdownContent)); err != nil {
			tmpMD.Close()
			return "", err
		}
		if err := tmpMD.Close(); err != nil {
			return "", err
		}
		for _, engine := range []string{"typst", "xelatex", "lualatex", "pdflatex"} {
			if _, eErr := exec.LookPath(engine); eErr != nil {
				continue
			}
			if render(pandocBin, tmpMDPath, "-o", absPDF, "--from=gfm", "--pdf-engine="+engine, "--resource-path="+absDir) {
				return "pandoc+" + engine, os.Rename(absPDF, finalPDF)
			}
		}
	}

	return "", lastErr
}

func renderMarkdownBodyHTML(ctx context.Context, md string) string {
	md = StripFrontmatter(md)
	if pandocBin, err := exec.LookPath("pandoc"); err == nil {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, pandocBin, "--from=gfm", "--to=html5")
		cmd.Stdin = strings.NewReader(md)
		var out bytes.Buffer
		cmd.Stdout = &out
		if err := cmd.Run(); err == nil && out.Len() > 0 {
			return out.String()
		}
	}
	return ToHTML(md)
}

func runCommandTimeout(parent context.Context, timeout time.Duration, workDir, bin string, args ...string) error {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = workDir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return fmt.Errorf("%s failed: %w (%s)", filepath.Base(bin), err, msg)
		}
		return fmt.Errorf("%s failed: %w", filepath.Base(bin), err)
	}
	return nil
}

// FileNonEmpty reports whether p exists as a non-empty regular file.
func FileNonEmpty(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir() && info.Size() > 0
}

func pathToFileURL(absPath string) string {
	slashed := filepath.ToSlash(absPath)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	u := url.URL{Scheme: "file", Path: slashed}
	return u.String()
}

var (
	reOrderedList = regexp.MustCompile(`^\d+\.\s+(.*)$`)
	reTableSep    = regexp.MustCompile(`^\|?(\s*:?-{3,}:?\s*\|)+\s*:?-{3,}:?\s*\|?$`)
	reInlineCode  = regexp.MustCompile("`([^`\n]+)`")
	reImage       = regexp.MustCompile(`!\[([^\]]*)\]\(([^)\s]+)\)`)
	reLink        = regexp.MustCompile(`\[([^\]]+)\]\(([^)\s]+)\)`)
	reBold        = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	reItalic      = regexp.MustCompile(`\*([^*\n]+)\*`)
)

// ToHTML converts GFM Markdown into clean HTML fragments.
func ToHTML(md string) string {
	lines := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	var b strings.Builder

	inCode := false
	codeLang := ""
	var codeBuf []string
	inUL, inOL, inBlockquote := false, false, false
	var paraBuf []string

	flushPara := func() {
		if len(paraBuf) == 0 {
			return
		}
		b.WriteString("<p>")
		b.WriteString(renderInlineMarkdown(strings.Join(paraBuf, " ")))
		b.WriteString("</p>\n")
		paraBuf = nil
	}
	closeLists := func() {
		if inUL {
			b.WriteString("</ul>\n")
			inUL = false
		}
		if inOL {
			b.WriteString("</ol>\n")
			inOL = false
		}
	}
	closeBlockquote := func() {
		if inBlockquote {
			b.WriteString("</blockquote>\n")
			inBlockquote = false
		}
	}

	for i := 0; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)

		if strings.HasPrefix(trimmed, "```") {
			if !inCode {
				flushPara()
				closeLists()
				closeBlockquote()
				inCode = true
				codeLang = strings.TrimSpace(strings.TrimPrefix(trimmed, "```"))
				codeBuf = nil
			} else {
				if codeLang != "" {
					b.WriteString(`<pre><code class="language-` + html.EscapeString(codeLang) + `">`)
				} else {
					b.WriteString("<pre><code>")
				}
				b.WriteString(html.EscapeString(strings.Join(codeBuf, "\n")))
				b.WriteString("</code></pre>\n")
				inCode = false
				codeLang = ""
				codeBuf = nil
			}
			continue
		}
		if inCode {
			codeBuf = append(codeBuf, line)
			continue
		}
		if trimmed == "" {
			flushPara()
			closeLists()
			closeBlockquote()
			continue
		}
		if trimmed == "---" || trimmed == "***" || trimmed == "___" {
			flushPara()
			closeLists()
			closeBlockquote()
			b.WriteString("<hr>\n")
			continue
		}
		if level, headingText, ok := parseHeading(trimmed); ok {
			flushPara()
			closeLists()
			closeBlockquote()
			fmt.Fprintf(&b, "<h%d>%s</h%d>\n", level, renderInlineMarkdown(headingText), level)
			continue
		}
		if strings.Contains(trimmed, "|") && i+1 < len(lines) && reTableSep.MatchString(strings.TrimSpace(lines[i+1])) {
			flushPara()
			closeLists()
			closeBlockquote()
			headers := splitTableRow(trimmed)
			b.WriteString("<table><thead><tr>")
			for _, h := range headers {
				b.WriteString("<th>" + renderInlineMarkdown(h) + "</th>")
			}
			b.WriteString("</tr></thead><tbody>\n")
			i += 2
			for i < len(lines) {
				rowLine := strings.TrimSpace(lines[i])
				if rowLine == "" || !strings.Contains(rowLine, "|") {
					i--
					break
				}
				b.WriteString("<tr>")
				for _, c := range splitTableRow(rowLine) {
					b.WriteString("<td>" + renderInlineMarkdown(c) + "</td>")
				}
				b.WriteString("</tr>\n")
				i++
			}
			b.WriteString("</tbody></table>\n")
			continue
		}
		if strings.HasPrefix(trimmed, ">") {
			flushPara()
			closeLists()
			if !inBlockquote {
				b.WriteString("<blockquote>\n")
				inBlockquote = true
			}
			qt := strings.TrimSpace(strings.TrimPrefix(trimmed, ">"))
			b.WriteString("<p>" + renderInlineMarkdown(qt) + "</p>\n")
			continue
		}
		closeBlockquote()

		if strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ") || strings.HasPrefix(trimmed, "+ ") {
			flushPara()
			if inOL {
				b.WriteString("</ol>\n")
				inOL = false
			}
			if !inUL {
				b.WriteString("<ul>\n")
				inUL = true
			}
			b.WriteString("<li>" + renderInlineMarkdown(strings.TrimSpace(trimmed[2:])) + "</li>\n")
			continue
		}
		if m := reOrderedList.FindStringSubmatch(trimmed); m != nil {
			flushPara()
			if inUL {
				b.WriteString("</ul>\n")
				inUL = false
			}
			if !inOL {
				b.WriteString("<ol>\n")
				inOL = true
			}
			b.WriteString("<li>" + renderInlineMarkdown(strings.TrimSpace(m[1])) + "</li>\n")
			continue
		}

		closeLists()
		paraBuf = append(paraBuf, trimmed)
	}

	if inCode {
		b.WriteString("<pre><code>" + html.EscapeString(strings.Join(codeBuf, "\n")) + "</code></pre>\n")
	}
	flushPara()
	closeLists()
	closeBlockquote()
	return b.String()
}

func parseHeading(trimmed string) (int, string, bool) {
	level := 0
	for level < len(trimmed) && level < 6 && trimmed[level] == '#' {
		level++
	}
	if level == 0 || level >= len(trimmed) || trimmed[level] != ' ' {
		return 0, "", false
	}
	return level, strings.TrimSpace(trimmed[level+1:]), true
}

func splitTableRow(line string) []string {
	line = strings.TrimPrefix(line, "|")
	line = strings.TrimSuffix(line, "|")
	parts := strings.Split(line, "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

func renderInlineMarkdown(text string) string {
	var placeholders []string
	protected := reInlineCode.ReplaceAllStringFunc(text, func(match string) string {
		inner := match[1 : len(match)-1]
		idx := len(placeholders)
		placeholders = append(placeholders, "<code>"+html.EscapeString(inner)+"</code>")
		return fmt.Sprintf("\x00CODE%d\x00", idx)
	})
	protected = reImage.ReplaceAllStringFunc(protected, func(match string) string {
		parts := reImage.FindStringSubmatch(match)
		idx := len(placeholders)
		placeholders = append(placeholders, fmt.Sprintf(`<img src="%s" alt="%s">`, html.EscapeString(parts[2]), html.EscapeString(parts[1])))
		return fmt.Sprintf("\x00CODE%d\x00", idx)
	})
	protected = reLink.ReplaceAllStringFunc(protected, func(match string) string {
		parts := reLink.FindStringSubmatch(match)
		idx := len(placeholders)
		placeholders = append(placeholders, fmt.Sprintf(`<a href="%s">%s</a>`, html.EscapeString(parts[2]), html.EscapeString(parts[1])))
		return fmt.Sprintf("\x00CODE%d\x00", idx)
	})

	escaped := html.EscapeString(protected)
	escaped = reBold.ReplaceAllString(escaped, "<strong>$1</strong>")
	escaped = reItalic.ReplaceAllString(escaped, "<em>$1</em>")
	// Links may contain earlier placeholders (e.g. inline code in the label).
	for i := len(placeholders) - 1; i >= 0; i-- {
		escaped = strings.ReplaceAll(escaped, fmt.Sprintf("\x00CODE%d\x00", i), placeholders[i])
	}
	return escaped
}
