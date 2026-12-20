package markdown

import (
	"fmt"
	"html"
	"regexp"
	"strings"
)

var (
	reOrderedList = regexp.MustCompile(`^\d+\.\s+(.*)$`)
	reSetext      = regexp.MustCompile(`^(=+|-+)$`)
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
		// A solid underline directly below a paragraph makes it a heading.
		// A blank line flushes the paragraph, leaving a standalone rule.
		if len(paraBuf) > 0 && reSetext.MatchString(trimmed) {
			level := 2
			if trimmed[0] == '=' {
				level = 1
			}
			fmt.Fprintf(&b, "<h%d>%s</h%d>\n", level, renderInlineMarkdown(strings.Join(paraBuf, " ")), level)
			paraBuf = nil
			continue
		}
		if isThematicBreak(trimmed) {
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

func isThematicBreak(line string) bool {
	if len(line) < 3 || (line[0] != '-' && line[0] != '*' && line[0] != '_') {
		return false
	}
	count := 0
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case line[0]:
			count++
		case ' ', '\t':
		default:
			return false
		}
	}
	return count >= 3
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
