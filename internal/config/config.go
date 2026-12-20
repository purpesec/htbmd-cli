package config

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/purpesec/htbmd-cli/internal/storage"
)

// Settings holds all persisted and runtime user preferences for htbmd.
type Settings struct {
	EnvPath     string
	Cookies     string
	LabsToken   string
	Lang        string
	LocalImages bool
	EmbedImages bool
	GeneratePDF bool
	OutputDir   string
	Workers     int
	// Runtime export overrides; never persisted.
	AutoUnlock      bool
	RefreshExisting bool
	FlatOutput      bool
	// Automatically discovered project files are read-only. Only -env opts
	// into modifying one; never persist inherited credentials into a project.
	localOverride bool
}

// SupportedLanguages lists HTB Academy's supported translation codes.
var SupportedLanguages = []struct {
	Code  string
	Label string
}{
	{"es", "Español (es)"},
	{"", "Inglés original (en)"},
	{"fr", "Francés (fr)"},
	{"ja", "Japonés (ja)"},
	{"hi", "Hindi (hi)"},
	{"ar", "Árabe (ar)"},
	{"zh", "Chino (zh)"},
	{"el", "Griego (el)"},
}

// Defaults returns standard settings before loading any .env file.
func Defaults() Settings {
	return Settings{
		Lang:        "es",
		LocalImages: true,
		EmbedImages: true,
		GeneratePDF: true,
		OutputDir:   DefaultOutputDir(),
		Workers:     3,
	}
}

// ConfigDir returns ~/.config/htbacademy2md on Linux/macOS/Windows.
func ConfigDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ".htbmd"
	}
	return filepath.Join(home, ".config", "htbacademy2md")
}

// DefaultEnvPath returns the canonical global .env path.
func DefaultEnvPath() string {
	return filepath.Join(ConfigDir(), ".env")
}

// DefaultOutputDir returns ~/HTB-Academy (or ./HTB-Academy if home is unavailable).
func DefaultOutputDir() string {
	if envDir := strings.TrimSpace(os.Getenv("HTB_OUTPUT_DIR")); envDir != "" {
		return ExpandHome(envDir)
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "HTB-Academy"
	}
	return filepath.Join(home, "HTB-Academy")
}

// ExpandHome replaces a leading "~/" or "~\" with the user's home directory.
func ExpandHome(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		return filepath.Join(home, p[2:])
	}
	return p
}

// ShortenHome replaces the user's home directory prefix with "~" for clean display.
func ShortenHome(p string) string {
	if p == "" {
		return "."
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	if p == home {
		return "~"
	}
	if strings.HasPrefix(p, home+string(os.PathSeparator)) {
		return "~" + filepath.ToSlash(p[len(home):])
	}
	return p
}

func normalizeOutputDir(raw string) string {
	return normalizeOutputDirForOS(runtime.GOOS, raw, func(p string) bool {
		info, err := os.Stat(p)
		return err == nil && info.IsDir()
	})
}

func normalizeOutputDirForOS(goos, raw string, dirExists func(string) bool) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if goos != "windows" && len(trimmed) >= 3 &&
		((trimmed[0] >= 'A' && trimmed[0] <= 'Z') || (trimmed[0] >= 'a' && trimmed[0] <= 'z')) &&
		trimmed[1] == ':' && (trimmed[2] == '\\' || trimmed[2] == '/') {
		drive := strings.ToLower(trimmed[:1])
		rest := strings.ReplaceAll(trimmed[2:], "\\", "/")
		mntDrive := "/mnt/" + drive
		if dirExists != nil && dirExists(mntDrive) {
			return mntDrive + rest
		}
		return DefaultOutputDir()
	}
	return ExpandHome(trimmed)
}

// Load reads settings from explicitEnvPath if set, otherwise searches ./.env
// and ~/.config/htbacademy2md/.env. Missing default files are not an error.
func Load(explicitEnvPath string) (Settings, error) {
	s := Defaults()

	if explicitEnvPath != "" {
		p := ExpandHome(explicitEnvPath)
		vals, err := ParseEnvFile(p)
		if err != nil {
			return s, fmt.Errorf("could not read env file %s: %w", p, err)
		}
		s.EnvPath = p
		applyEnvValues(&s, vals)
		return s, nil
	}

	if vals, err := ParseEnvFile(DefaultEnvPath()); err == nil {
		s.EnvPath = DefaultEnvPath()
		applyEnvValues(&s, vals)
	} else if !os.IsNotExist(err) {
		return s, err
	}
	if vals, err := ParseEnvFile(".env"); err == nil {
		for k := range vals {
			if isSetting(k) {
				local, err := filepath.Abs(".env")
				if err != nil {
					return s, err
				}
				s.EnvPath = local
				s.localOverride = local != DefaultEnvPath()
				// An empty legacy local token inherits the global token.
				if strings.TrimSpace(vals["HTB_LABS_TOKEN"]) == "" {
					delete(vals, "HTB_LABS_TOKEN")
				}
				applyEnvValues(&s, vals)
				break
			}
		}
	} else if !os.IsNotExist(err) {
		return s, err
	}

	return s, nil
}

func isSetting(key string) bool {
	switch key {
	case "HTB_COOKIES", "HTB_LABS_TOKEN", "HTB_LANG", "HTB_LOCAL_IMAGES",
		"HTB_EMBED_IMAGES", "HTB_PDF", "HTB_OUTPUT_DIR", "HTB_WORKERS":
		return true
	}
	return false
}

func applyEnvValues(s *Settings, env map[string]string) {
	if v, ok := env["HTB_COOKIES"]; ok && v != "" {
		s.Cookies = v
	}
	if v, ok := env["HTB_LABS_TOKEN"]; ok {
		s.LabsToken = strings.TrimSpace(v)
	}
	if v, ok := env["HTB_LANG"]; ok {
		s.Lang = strings.TrimSpace(v)
	}
	if v, ok := env["HTB_LOCAL_IMAGES"]; ok && v != "" {
		s.LocalImages = ParseBool(v)
	}
	if v, ok := env["HTB_EMBED_IMAGES"]; ok && v != "" {
		s.EmbedImages = ParseBool(v)
	}
	if v, ok := env["HTB_PDF"]; ok && v != "" {
		s.GeneratePDF = ParseBool(v)
	}
	if v, ok := env["HTB_OUTPUT_DIR"]; ok && v != "" {
		s.OutputDir = normalizeOutputDir(v)
	}
	if v, ok := env["HTB_WORKERS"]; ok && v != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 1 && n <= 8 {
			s.Workers = n
		}
	}
}

// Save writes settings to s.EnvPath (or DefaultEnvPath if empty) with 0600 permissions.
func Save(s Settings) (string, error) {
	if s.localOverride {
		return "", fmt.Errorf("local HTB settings are read-only; use -env .env to edit them explicitly")
	}
	target := s.EnvPath
	if target == "" {
		target = DefaultEnvPath()
	}
	target = ExpandHome(target)
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		return "", fmt.Errorf("could not create config directory: %w", err)
	}

	workers := s.Workers
	if workers < 1 || workers > 8 {
		workers = 3
	}
	outDir := s.OutputDir
	if outDir == "" {
		outDir = DefaultOutputDir()
	}

	for _, v := range []string{s.Cookies, s.LabsToken, s.Lang, outDir} {
		if strings.ContainsAny(v, "\r\n") {
			return "", fmt.Errorf("configuration values must be single-line")
		}
	}
	content := fmt.Sprintf(`HTB_COOKIES="%s"
HTB_LABS_TOKEN="%s"
HTB_LANG=%s
HTB_LOCAL_IMAGES=%t
HTB_EMBED_IMAGES=%t
HTB_PDF=%t
HTB_OUTPUT_DIR="%s"
HTB_WORKERS=%d
`,
		strings.ReplaceAll(s.Cookies, `"`, ""),
		strings.ReplaceAll(s.LabsToken, `"`, ""),
		strings.TrimSpace(s.Lang),
		s.LocalImages,
		s.EmbedImages,
		s.GeneratePDF,
		strings.ReplaceAll(outDir, `"`, ""),
		workers,
	)

	// Preserve unrelated assignments, comments and blank lines in explicit files.
	var kept strings.Builder
	raw, err := os.ReadFile(target)
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	if len(raw) == 0 {
		kept.WriteString("# htbmd — HTB Academy & Labs CLI configuration\n")
	}
	for line := range strings.SplitAfterSeq(string(raw), "\n") {
		key, _, found := strings.Cut(line, "=")
		if !found || !isSetting(strings.TrimSpace(key)) {
			kept.WriteString(line)
		}
	}
	if kept.Len() > 0 && !strings.HasSuffix(kept.String(), "\n") {
		kept.WriteByte('\n')
	}
	kept.WriteString(content)
	if err := storage.WriteFile(target, []byte(kept.String())); err != nil {
		return "", fmt.Errorf("could not write %s: %w", target, err)
	}
	return target, nil
}

// ParseEnvFile parses KEY=VALUE lines, stripping blank lines, # comments, and
// matching surrounding single/double quotes.
func ParseEnvFile(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	env := map[string]string{}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		key = strings.TrimSpace(key)
		value = TrimQuotes(value)
		env[key] = value
	}
	return env, scanner.Err()
}

// TrimQuotes trims whitespace and one pair of matching surrounding quotes.
func TrimQuotes(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 {
		first, last := s[0], s[len(s)-1]
		if (first == '"' && last == '"') || (first == '\'' && last == '\'') {
			s = s[1 : len(s)-1]
		}
	}
	return strings.TrimSpace(s)
}

// ParseBool parses common config truthy values.
func ParseBool(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "y", "si", "s", "on":
		return true
	}
	return false
}

// NormalizeCookieInput accepts raw session cookie values, "htb_academy_session=...",
// "Cookie: ...", "HTB_COOKIES=...", Cookie-Editor JSON exports, or a path to an
// existing .env file.
func NormalizeCookieInput(raw string) (cookies string, loadedEnvPath string, err error) {
	cleaned := TrimQuotes(raw)
	if cleaned == "" {
		return "", "", fmt.Errorf("empty cookie input")
	}

	// 1. Existing .env file path
	expanded := ExpandHome(cleaned)
	if info, statErr := os.Stat(expanded); statErr == nil && !info.IsDir() {
		vals, parseErr := ParseEnvFile(expanded)
		if parseErr != nil {
			return "", "", parseErr
		}
		ck := vals["HTB_COOKIES"]
		if _, vErr := ParseSessionCookies(ck); vErr != nil {
			return "", "", vErr
		}
		return ck, expanded, nil
	}

	// 2. Cookie-Editor JSON object or array
	if strings.HasPrefix(cleaned, "{") || strings.HasPrefix(cleaned, "[") {
		if extracted, ok := extractCookiesFromJSON(cleaned); ok {
			if _, vErr := ParseSessionCookies(extracted); vErr != nil {
				return "", "", vErr
			}
			return extracted, "", nil
		}
	}

	// 3. Plain value or header line
	cleaned = strings.TrimPrefix(cleaned, "HTB_COOKIES=")
	cleaned = strings.TrimPrefix(cleaned, "Cookie:")
	cleaned = strings.TrimPrefix(cleaned, "cookie:")
	cleaned = TrimQuotes(cleaned)
	if !strings.Contains(cleaned, "htb_academy_session=") {
		cleaned = "htb_academy_session=" + cleaned
	}
	if _, vErr := ParseSessionCookies(cleaned); vErr != nil {
		return "", "", vErr
	}
	return cleaned, "", nil
}

func extractCookiesFromJSON(raw string) (string, bool) {
	type jsonCookie struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}
	var list []jsonCookie
	if strings.HasPrefix(raw, "{") {
		var wrapper struct {
			Cookies []jsonCookie `json:"cookies"`
		}
		if err := json.Unmarshal([]byte(raw), &wrapper); err == nil {
			list = wrapper.Cookies
		}
	} else {
		_ = json.Unmarshal([]byte(raw), &list)
	}
	var sess, xsrf string
	for _, c := range list {
		switch c.Name {
		case "htb_academy_session":
			if c.Value != "" {
				sess = c.Value
			}
		case "XSRF-TOKEN":
			if c.Value != "" {
				xsrf = c.Value
			}
		}
	}
	if sess == "" {
		return "", false
	}
	out := "htb_academy_session=" + sess
	if xsrf != "" {
		out += "; XSRF-TOKEN=" + xsrf
	}
	return out, true
}

// ParseSessionCookies validates that HTB_COOKIES contains exactly one non-empty
// htb_academy_session cookie without leaking secret values in errors.
func ParseSessionCookies(raw string) ([]*http.Cookie, error) {
	cookies, err := http.ParseCookie(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid HTB_COOKIES format; use htb_academy_session=<value>")
	}
	sessionCount := 0
	for _, cookie := range cookies {
		if cookie.Name == "htb_academy_session" {
			if cookie.Value == "" {
				return nil, fmt.Errorf("htb_academy_session is empty; update HTB_COOKIES")
			}
			sessionCount++
		}
	}
	if sessionCount != 1 {
		return nil, fmt.Errorf("HTB_COOKIES must contain exactly one htb_academy_session cookie")
	}
	return cookies, nil
}

// NormalizeLabsToken cleans a pasted HTB Labs App Token.
func NormalizeLabsToken(raw string) string {
	s := TrimQuotes(raw)
	s = strings.TrimPrefix(s, "HTB_LABS_TOKEN=")
	s = strings.TrimPrefix(s, "Authorization:")
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "Bearer ")
	return TrimQuotes(s)
}

// MaskCookie returns a safe display summary of HTB_COOKIES.
func MaskCookie(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return "(not set)"
	}
	val := raw
	if idx := strings.Index(val, "htb_academy_session="); idx >= 0 {
		val = val[idx+len("htb_academy_session="):]
	}
	if semi := strings.IndexByte(val, ';'); semi >= 0 {
		val = val[:semi]
	}
	suffix := ""
	if strings.Contains(raw, "XSRF-TOKEN=") {
		suffix = " + XSRF-TOKEN"
	}
	if len(val) > 14 {
		return fmt.Sprintf("htb_academy_session=%s...%s%s", val[:10], val[len(val)-4:], suffix)
	}
	return "htb_academy_session=***" + suffix
}

// MaskToken returns a safe display summary of HTB_LABS_TOKEN.
func MaskToken(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "(optional · not set)"
	}
	if len(raw) > 16 {
		return fmt.Sprintf("%s...%s", raw[:10], raw[len(raw)-4:])
	}
	return "*** (configured)"
}

// LangLabel returns a human-readable label for a language code.
func LangLabel(code string) string {
	for _, l := range SupportedLanguages {
		if l.Code == code {
			return l.Label
		}
	}
	if code == "" {
		return "Inglés original (en)"
	}
	return code
}
