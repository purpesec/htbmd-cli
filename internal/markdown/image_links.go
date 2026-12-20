package markdown

import "strings"

type htmlImageMatch struct {
	tagStart int
	tagEnd   int
	src      string
	alt      string
}

type mdImageMatch struct {
	start     int
	altEnd    int
	pathStart int
	pathEnd   int
	imagePath string
}

func extractMarkdownImages(content string) []mdImageMatch {
	var matches []mdImageMatch
	inFence := false
	i := 0
	for i < len(content) {
		if i+2 < len(content) && content[i:i+3] == "```" {
			inFence = !inFence
			i += 3
			continue
		}
		if inFence {
			i++
			continue
		}
		if i+1 < len(content) && content[i] == '!' && content[i+1] == '[' {
			altEndRel := strings.Index(content[i:], "](")
			if altEndRel == -1 {
				i += 2
				continue
			}
			altEnd := i + altEndRel
			if strings.ContainsRune(content[i:altEnd], '\n') {
				i += 2
				continue
			}
			pathStart := altEnd + 2
			pathEndRel := strings.IndexByte(content[pathStart:], ')')
			if pathEndRel == -1 {
				i += 2
				continue
			}
			pathEnd := pathStart + pathEndRel
			if strings.ContainsRune(content[pathStart:pathEnd], '\n') {
				i += 2
				continue
			}
			matches = append(matches, mdImageMatch{
				start:     i,
				altEnd:    altEnd,
				pathStart: pathStart,
				pathEnd:   pathEnd,
				imagePath: content[pathStart:pathEnd],
			})
			i = pathEnd + 1
			continue
		}
		i++
	}
	return matches
}

func extractHTMLImageTags(content string) []htmlImageMatch {
	var matches []htmlImageMatch
	inFence := false
	i := 0
	for i < len(content) {
		if i+2 < len(content) && content[i:i+3] == "```" {
			inFence = !inFence
			i += 3
			continue
		}
		if inFence {
			i++
			continue
		}
		if !strings.HasPrefix(content[i:], "<img") {
			i++
			continue
		}
		tagStart := i
		tagEnd := findTagEnd(content, i)
		if tagEnd == -1 {
			break
		}
		tag := content[tagStart:tagEnd]
		src := extractTagAttr(tag, "src")
		alt := extractTagAttr(tag, "alt")
		if src != "" {
			matches = append(matches, htmlImageMatch{tagStart, tagEnd, src, alt})
		}
		i = tagEnd
	}
	return matches
}

func findTagEnd(content string, start int) int {
	i := start + 1
	for i < len(content) {
		ch := content[i]
		if ch == '>' {
			return i + 1
		}
		if ch == '"' || ch == '\'' {
			quote := ch
			i++
			for i < len(content) && content[i] != quote {
				i++
			}
		}
		i++
	}
	return -1
}

func extractTagAttr(tag, attr string) string {
	for _, q := range []string{`"`, `'`} {
		needle := attr + "=" + q
		if idx := strings.Index(tag, needle); idx != -1 {
			rest := tag[idx+len(needle):]
			if end := strings.Index(rest, q); end != -1 {
				return rest[:end]
			}
		}
	}
	return ""
}

// ResolveImageURL rewrites HTB Academy 2.0 relative and /storage/ image paths to CDN /content/.
func ResolveImageURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, AcademyBase+"/storage/") {
		return CDNBase + "/content/" + strings.TrimPrefix(raw, AcademyBase+"/storage/")
	}
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		return raw
	}
	if strings.HasPrefix(raw, "/storage/") {
		return CDNBase + "/content/" + strings.TrimPrefix(raw, "/storage/")
	}
	if strings.HasPrefix(raw, "/content/") {
		return CDNBase + raw
	}
	if strings.HasPrefix(raw, "/") {
		return AcademyBase + raw
	}
	return AcademyBase + "/" + raw
}

// FixImageURLs rewrites relative and inline <img> image references to absolute URLs.
func FixImageURLs(sections []string) []string {
	result := make([]string, 0, len(sections))
	for _, sec := range sections {
		updated := FixRelativeImageURLs(sec)
		updated = fixHTMLImageTags(updated)
		result = append(result, updated)
	}
	return result
}

// FixRelativeImageURLs rewrites ![alt](relative) URLs outside fenced code blocks.
func FixRelativeImageURLs(content string) string {
	var b strings.Builder
	pos := 0
	for _, m := range extractMarkdownImages(content) {
		if strings.HasPrefix(m.imagePath, "http://") || strings.HasPrefix(m.imagePath, "https://") {
			continue
		}
		b.WriteString(content[pos:m.pathStart])
		b.WriteString(ResolveImageURL(m.imagePath))
		pos = m.pathEnd
	}
	if pos == 0 {
		return content
	}
	b.WriteString(content[pos:])
	return b.String()
}

func fixHTMLImageTags(content string) string {
	matches := extractHTMLImageTags(content)
	if len(matches) == 0 {
		return content
	}
	var b strings.Builder
	b.Grow(len(content))
	pos := 0
	for _, m := range matches {
		b.WriteString(content[pos:m.tagStart])
		b.WriteString("![")
		b.WriteString(m.alt)
		b.WriteString("](")
		b.WriteString(ResolveImageURL(m.src))
		b.WriteByte(')')
		pos = m.tagEnd
	}
	b.WriteString(content[pos:])
	return b.String()
}
