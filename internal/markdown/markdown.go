package markdown

import (
	"strings"
)

// Clean joins module sections and normalizes code fences and HTB shell prompts.
func Clean(sections []string) string {
	var b strings.Builder
	for _, content := range sections {
		b.WriteString(content)
		b.WriteString("\n\n\n")
	}
	result := b.String()
	result = strings.ReplaceAll(result, "shell-session", "shell")
	result = strings.ReplaceAll(result, "powershell-session", "powershell")
	result = strings.ReplaceAll(result, "cmd-session", "shell")
	result = strings.ReplaceAll(result, " [!bash!]$ ", " ")
	result = strings.ReplaceAll(result, "[!bash!]$ ", "")
	return fixCodeBlockFences(result)
}

func fixCodeBlockFences(content string) string {
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			lines[i] = trimmed
		}
	}
	return strings.Join(lines, "\n")
}
