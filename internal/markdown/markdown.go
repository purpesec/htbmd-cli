package markdown

import (
	"strings"

	"github.com/purpesec/htbmd-cli/internal/storage"
)

// Clean joins module sections and normalizes code fences and HTB shell prompts.
func Clean(sections []string) string {
	return strings.Join(documentParts("", sections), "")
}

// WriteDocument joins the body in memory only if it will be passed to a PDF renderer.
func WriteDocument(path, header string, sections []string, forPDF bool) (string, error) {
	parts := documentParts(header, sections)
	if err := storage.WriteText(path, parts...); err != nil {
		return "", err
	}
	if forPDF {
		return strings.Join(parts[1:], ""), nil
	}
	return "", nil
}

func documentParts(header string, sections []string) []string {
	parts := make([]string, 1, 1+2*len(sections))
	parts[0] = header
	for _, content := range sections {
		content = strings.ReplaceAll(content, "shell-session", "shell")
		content = strings.ReplaceAll(content, "powershell-session", "powershell")
		content = strings.ReplaceAll(content, "cmd-session", "shell")
		content = strings.ReplaceAll(content, " [!bash!]$ ", " ")
		content = strings.ReplaceAll(content, "[!bash!]$ ", "")
		parts = append(parts, fixCodeBlockFences(content), "\n\n\n")
	}
	return parts
}

func fixCodeBlockFences(content string) string {
	if !strings.Contains(content, "```") {
		return content
	}
	var b strings.Builder
	pos, start := 0, 0
	for line := range strings.Lines(content) {
		text := strings.TrimSuffix(line, "\n")
		trimmed := strings.TrimSpace(text)
		if len(text) != len(trimmed) && strings.HasPrefix(trimmed, "```") {
			if b.Len() == 0 {
				b.Grow(len(content))
			}
			b.WriteString(content[start:pos])
			b.WriteString(trimmed)
			start = pos + len(text)
		}
		pos += len(line)
	}
	if start == 0 {
		return content
	}
	b.WriteString(content[start:])
	return b.String()
}
