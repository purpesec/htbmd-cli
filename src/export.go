package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strings"

	"golang.org/x/net/publicsuffix"
)

type userAgentTransport struct {
	Transport http.RoundTripper
	UserAgent string
}

// API Response Structures for HTB Academy 2.0
type ModuleResponse struct {
	Data ModuleData `json:"data"`
}

type ModuleData struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type SectionsResponse struct {
	Data []SectionGroup `json:"data"`
}

type SectionGroup struct {
	Group    string    `json:"group"`
	Sections []Section `json:"sections"`
}

type Section struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
	Page  int    `json:"page"`
}

type SectionContentResponse struct {
	Data SectionContent `json:"data"`
}

type SectionContent struct {
	Content string `json:"content"`
}

const cdnBase = "https://cdn.services-k8s.prod.aws.htb.systems"
const academyBase = "https://academy.hackthebox.com"

func (ua *userAgentTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", ua.UserAgent)
	}
	return ua.Transport.RoundTrip(req)
}

func newClient(cookies string) (*http.Client, error) {
	sessionCookies, err := parseSessionCookies(cookies)
	if err != nil {
		return nil, err
	}
	// For proxy debugging
	//proxy, _ := url.Parse("http://localhost:8080")
	//transport := &userAgentTransport{
	//	Transport: &http.Transport{
	//		Proxy:           http.ProxyURL(proxy),
	//		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	//	},
	//	UserAgent: "Mozilla/5.0 (X11; Linux x86_64; rv:109.0) Gecko/20100101 Firefox/115.0",
	//}
	transport := &userAgentTransport{
		Transport: http.DefaultTransport,
		UserAgent: "Mozilla/5.0 (X11; Linux x86_64; rv:109.0) Gecko/20100101 Firefox/115.0",
	}
	jar, err := cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
	if err != nil {
		return nil, err
	}

	u, _ := url.Parse(academyBase)
	jar.SetCookies(u, sessionCookies)
	return &http.Client{
		Jar:       jar,
		Transport: transport,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}, nil
}

func parseSessionCookies(raw string) ([]*http.Cookie, error) {
	cookies, err := http.ParseCookie(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid HTB_COOKIES format; use htb_academy_session=<value> in your .env")
	}
	sessionCount := 0
	for _, cookie := range cookies {
		if cookie.Name == "htb_academy_session" {
			if cookie.Value == "" {
				return nil, fmt.Errorf("htb_academy_session is empty; update HTB_COOKIES in your .env")
			}
			sessionCount++
		}
	}
	if sessionCount != 1 {
		return nil, fmt.Errorf("HTB_COOKIES must contain exactly one htb_academy_session cookie")
	}
	return cookies, nil
}

func getModule(module moduleRef, client *http.Client, lang string) (string, []string) {
	// Fetch module metadata to get the title
	moduleTitle := getModuleMetadata(module.id, module.refererURL, client, lang)

	// Fetch all sections for this module
	sections := getModuleSections(module.id, module.refererURL, client, lang)

	// Fetch content for each section
	var pagesContent []string
	for _, section := range sections {
		content := getSectionContent(module.id, section.ID, module.refererURL, client, lang)
		pagesContent = append(pagesContent, content)
	}

	return moduleTitle, pagesContent
}

// withLanguage appends the language query parameter used by HTB Academy's
// on-the-fly translation feature to an API URL. Empty lang keeps the original URL.
func withLanguage(apiUrl string, lang string) string {
	if lang == "" {
		return apiUrl
	}
	return apiUrl + "?language=" + url.QueryEscape(lang)
}

func getAcademyJSON(client *http.Client, apiURL, refererURL, resource string, result any) error {
	req, err := http.NewRequest(http.MethodGet, apiURL, nil)
	if err != nil {
		return err
	}

	req.Header.Set("Accept", "application/json")
	req.Header.Set("Referer", refererURL)

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("could not fetch %s: %w", resource, err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		if err := json.NewDecoder(resp.Body).Decode(result); err != nil {
			return fmt.Errorf("HTB Academy did not return valid JSON for %s: %w", resource, err)
		}
		return nil
	case http.StatusUnauthorized:
		return fmt.Errorf("HTTP 401: HTB Academy rejected the session. Sign in again at academy.hackthebox.com and update HTB_COOKIES in your .env")
	case http.StatusForbidden:
		return fmt.Errorf("HTTP 403: HTB Academy denied access to %s. Confirm that you can open the module with the same account in your browser", resource)
	default:
		return fmt.Errorf("could not fetch %s from HTB Academy (HTTP %d)", resource, resp.StatusCode)
	}
}

func getModuleMetadata(moduleID string, refererUrl string, client *http.Client, lang string) string {
	apiUrl := withLanguage(fmt.Sprintf(academyBase+"/api/v2/modules/%s", moduleID), lang)
	var moduleResp ModuleResponse
	if err := getAcademyJSON(client, apiUrl, refererUrl, "module metadata", &moduleResp); err != nil {
		die(err)
	}

	// Clean the title for use as a filename
	title := moduleResp.Data.Name
	badChars := []string{"/", "\\", "?", "%", "*", ":", "|", "\"", "<", ">"}
	for _, badChar := range badChars {
		title = strings.ReplaceAll(title, badChar, "-")
	}

	return title
}

func getModuleSections(moduleID string, refererUrl string, client *http.Client, lang string) []Section {
	apiUrl := withLanguage(fmt.Sprintf(academyBase+"/api/v3/modules/%s/sections", moduleID), lang)
	var sectionsResp SectionsResponse
	if err := getAcademyJSON(client, apiUrl, refererUrl, "module sections", &sectionsResp); err != nil {
		die(err)
	}

	// Flatten all sections from all groups and sort by page number
	var allSections []Section
	for _, group := range sectionsResp.Data {
		allSections = append(allSections, group.Sections...)
	}

	// Sort sections by page number
	for i := 0; i < len(allSections); i++ {
		for j := i + 1; j < len(allSections); j++ {
			if allSections[i].Page > allSections[j].Page {
				allSections[i], allSections[j] = allSections[j], allSections[i]
			}
		}
	}

	return allSections
}

func getSectionContent(moduleID string, sectionID int, refererUrl string, client *http.Client, lang string) string {
	apiUrl := withLanguage(fmt.Sprintf(academyBase+"/api/v2/modules/%s/sections/%d", moduleID, sectionID), lang)
	var contentResp SectionContentResponse
	if err := getAcademyJSON(client, apiUrl, refererUrl, fmt.Sprintf("section %d", sectionID), &contentResp); err != nil {
		die(err)
	}

	// The content is already in markdown format with \r\n line endings
	// Normalize line endings to \n
	content := strings.ReplaceAll(contentResp.Data.Content, "\r\n", "\n")

	return content
}

// htmlImageMatch holds the positions and attributes of a parsed <img> tag.
type htmlImageMatch struct {
	tagStart int
	tagEnd   int // index past the closing >
	src      string
	alt      string
}

// extractHtmlImageTags scans content for <img> tags outside of fenced code blocks
// and returns their positions and parsed src/alt attributes.
func extractHtmlImageTags(content string) []htmlImageMatch {
	var matches []htmlImageMatch
	inFence := false
	i := 0
	for i < len(content) {
		// Track fenced code blocks (``` fences) so we don't mangle example HTML.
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
	i := start + 1 // skip the opening
	for i < len(content) {
		ch := content[i]
		if ch == '>' {
			return i + 1
		}
		// Enter a quoted attribute value — skip everything until the matching quote.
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

// extractTagAttr pulls the value of a named attribute from a raw HTML tag string.
func extractTagAttr(tag, attr string) string {
	// Try double-quoted: attr="value"
	needle := attr + `="`
	if idx := strings.Index(tag, needle); idx != -1 {
		rest := tag[idx+len(needle):]
		end := strings.Index(rest, `"`)
		if end != -1 {
			return rest[:end]
		}
	}
	// Try single-quoted: attr='value'
	needle = attr + `='`
	if idx := strings.Index(tag, needle); idx != -1 {
		rest := tag[idx+len(needle):]
		end := strings.Index(rest, `'`)
		if end != -1 {
			return rest[:end]
		}
	}
	return ""
}

func fixImageUrls(sections []string) []string {
	var result []string
	for _, section := range sections {
		// Replace relative image paths with absolute URLs
		updatedSection := fixRelativeImageUrls(section)
		// Convert any inline <img> tags to markdown image syntax
		updatedSection = fixHtmlImageTags(updatedSection)
		result = append(result, updatedSection)
	}
	return result
}

// fixHtmlImageTags replaces <img> tags in content with markdown image syntax,
// making relative src paths absolute.
func fixHtmlImageTags(content string) string {
	matches := extractHtmlImageTags(content)
	// Process backwards so earlier offsets stay valid.
	for i := len(matches) - 1; i >= 0; i-- {
		m := matches[i]
		src := m.src
		if !strings.HasPrefix(src, "http") {
			base := academyBase
			if strings.HasPrefix(src, "/content/") {
				base = cdnBase
			}
			src = base + src
		}
		mdImage := fmt.Sprintf("![%s](%s)", m.alt, src)
		content = content[:m.tagStart] + mdImage + content[m.tagEnd:]
	}
	return content
}

func fixRelativeImageUrls(content string) string {
	result := content

	// Find all markdown images: ![alt](path) and make URLs absolute
	searchPos := 0
	for {
		start := strings.Index(result[searchPos:], "![")
		if start == -1 {
			break
		}
		start += searchPos

		// Find the closing ]
		altEnd := strings.Index(result[start:], "](")
		if altEnd == -1 {
			break
		}
		altEnd += start

		// Find the closing )
		pathStart := altEnd + 2
		pathEnd := strings.Index(result[pathStart:], ")")
		if pathEnd == -1 {
			break
		}
		pathEnd += pathStart

		imagePath := result[pathStart:pathEnd]

		// If path is relative, make it absolute.
		// /content/ paths are served from the CDN, everything else from the academy host.
		if !strings.HasPrefix(imagePath, "http") {
			base := academyBase
			if strings.HasPrefix(imagePath, "/content/") {
				base = cdnBase
			}
			newPath := base + imagePath
			result = result[:pathStart] + newPath + result[pathEnd:]
			searchPos = pathStart + len(newPath)
		} else {
			searchPos = pathEnd + 1
		}
	}

	return result
}

func getImagesLocally(sections []string, moduleID string) []string {
	// Create images directory if it doesn't exist
	imgDir := "images"
	if err := os.MkdirAll(imgDir, 0755); err != nil {
		die(err)
	}

	var result []string
	imageCounter := 0

	for _, section := range sections {
		updatedSection, newCounter := replaceImagePathsInSectionWithCounter(section, moduleID, imageCounter)
		imageCounter = newCounter
		result = append(result, updatedSection)
	}

	return result
}

func replaceImagePathsInSectionWithCounter(content string, moduleID string, startCounter int) (string, int) {
	imageCounter := startCounter
	result := content

	// Find all markdown images: ![alt](path)
	// Process them from the end backwards to avoid offset issues
	var imageMatches []struct {
		start     int
		altEnd    int
		pathStart int
		pathEnd   int
		imagePath string
	}

	searchPos := 0
	for {
		start := strings.Index(result[searchPos:], "![")
		if start == -1 {
			break
		}
		start += searchPos

		// Find the closing ]
		altEnd := strings.Index(result[start:], "](")
		if altEnd == -1 {
			break
		}
		altEnd += start

		// Find the closing )
		pathStart := altEnd + 2
		pathEnd := strings.Index(result[pathStart:], ")")
		if pathEnd == -1 {
			break
		}
		pathEnd += pathStart

		imagePath := result[pathStart:pathEnd]

		imageMatches = append(imageMatches, struct {
			start     int
			altEnd    int
			pathStart int
			pathEnd   int
			imagePath string
		}{start, altEnd, pathStart, pathEnd, imagePath})

		searchPos = pathEnd + 1
	}

	// Process markdown images from the end backwards
	for i := len(imageMatches) - 1; i >= 0; i-- {
		match := imageMatches[i]
		imagePath := match.imagePath

		var newPath string
		imageCounter++

		fullUrl := imagePath
		if !strings.HasPrefix(imagePath, "http") {
			fullUrl = academyBase + imagePath
		}

		// Extract original filename from path
		pathParts := strings.Split(imagePath, "/")
		originalName := pathParts[len(pathParts)-1]

		// Create a meaningful filename and download
		newPath = downloadImageToFile(fullUrl, moduleID, imageCounter, originalName)

		// Replace the image path in the result
		result = result[:match.pathStart] + newPath + result[match.pathEnd:]
	}

	// Handle inline <img> tags. Extract, download, and replace with markdown syntax.
	htmlMatches := extractHtmlImageTags(result)
	for i := len(htmlMatches) - 1; i >= 0; i-- {
		m := htmlMatches[i]
		imageCounter++

		fullUrl := m.src
		if !strings.HasPrefix(m.src, "http") {
			fullUrl = academyBase + m.src
		}

		pathParts := strings.Split(m.src, "/")
		originalName := pathParts[len(pathParts)-1]

		localPath := downloadImageToFile(fullUrl, moduleID, imageCounter, originalName)
		mdImage := fmt.Sprintf("![%s](%s)", m.alt, localPath)
		result = result[:m.tagStart] + mdImage + result[m.tagEnd:]
	}

	return result, imageCounter
}

// fetchImageBytes fetches an image from the given URL, falling back to the CDN
// host for paths that return a non-200 response from the academy host.
func fetchImageBytes(fileUrl string) ([]byte, string, error) {
	resp, err := http.Get(fileUrl)
	if err != nil {
		return nil, fileUrl, err
	}
	defer resp.Body.Close()

	// CDN fallback: if the academy host 404s, retry against the CDN.
	if resp.StatusCode != 200 {
		cdnUrl := cdnBase + strings.TrimPrefix(fileUrl, academyBase)
		cdnResp, cdnErr := http.Get(cdnUrl)
		if cdnErr != nil {
			return nil, fileUrl, cdnErr
		}
		defer cdnResp.Body.Close()
		if cdnResp.StatusCode != 200 {
			return nil, fileUrl, fmt.Errorf("failed to fetch image from all available hosts (academy: %d, cdn: %d) for path: %s",
				resp.StatusCode, cdnResp.StatusCode, strings.TrimPrefix(fileUrl, academyBase))
		}
		content, err := io.ReadAll(cdnResp.Body)
		return content, cdnUrl, err
	}

	content, err := io.ReadAll(resp.Body)
	return content, fileUrl, err
}

func downloadImageToFile(fileUrl string, moduleID string, counter int, originalName string) string {
	// Create filename: images/module-{id}-{counter}-{original}.ext
	ext := ""
	if idx := strings.LastIndex(originalName, "."); idx != -1 {
		ext = originalName[idx:]
	}

	fileName := fmt.Sprintf("images/module-%s-%03d%s", moduleID, counter, ext)

	content, _, err := fetchImageBytes(fileUrl)
	if err != nil {
		fmt.Printf("Warning: Failed to download image %s: %v\n", fileUrl, err)
		return fileUrl // Return original URL on failure
	}

	// If extension can't be determined from URL, detect from content
	if ext == "" {
		if isPNG(content) {
			fileName = fileName + ".png"
		} else if isJPEG(content) {
			fileName = fileName + ".jpg"
		} else if isGIF(content) {
			fileName = fileName + ".gif"
		}
	}

	err = os.WriteFile(fileName, content, 0666)
	if err != nil {
		fmt.Printf("Warning: Failed to write image %s: %v\n", fileName, err)
		return fileUrl
	}

	return fileName
}

func isPNG(b []byte) bool {
	return len(b) >= 8 && string(b[0:8]) == "\x89PNG\r\n\x1a\n"
}

func isJPEG(b []byte) bool {
	return len(b) >= 2 && string(b[0:2]) == "\xff\xd8"
}

func isGIF(data []byte) bool {
	if len(data) < 6 {
		return false
	}
	if string(data[:3]) != "GIF" {
		return false
	}
	if string(data[3:6]) != "87a" && string(data[3:6]) != "89a" {
		return false
	}
	return true
}

func die(err error) {
	fmt.Println(err)
	os.Exit(1)
}
