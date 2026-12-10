package labs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// ErrSearchSploitMissing indicates that the local exploitdb package is not installed.
var ErrSearchSploitMissing = errors.New("searchsploit no está instalado; instálalo en Kali con: sudo apt install exploitdb")

// ExploitHit is one Exploit-DB entry returned by `searchsploit --json`.
type ExploitHit struct {
	EDBID    string
	Title    string
	Type     string
	Platform string
	Port     string
	Verified bool
	Codes    string
}

// ServiceExploits groups the Exploit-DB matches for one observed Nmap service.
type ServiceExploits struct {
	Port     uint16
	Protocol string
	Name     string
	Version  string
	Query    string
	Hits     []ExploitHit
	Note     string
	Err      string
}

type searchSploitRunner func(ctx context.Context, bin string, args ...string) ([]byte, error)

var versionMajorMinorRe = regexp.MustCompile(`(\d+)\.(\d+)`)

// genericServiceNames are too broad for a title search on their own; for these
// the product embedded in the Nmap version string is used instead.
var genericServiceNames = map[string]bool{
	"":             true,
	"http":         true,
	"https":        true,
	"ssl":          true,
	"http-alt":     true,
	"http-proxy":   true,
	"ftp":          true,
	"ssh":          true,
	"smtp":         true,
	"dns":          true,
	"domain":       true,
	"tcpwrapped":   true,
	"unknown":      true,
	"msrpc":        true,
	"rpcbind":      true,
	"microsoft-ds": true,
	"netbios-ssn":  true,
}

// SearchExploits runs searchsploit for every observed service, merging the
// version-specific and broad (name/product) queries before ranking them by
// port match and verified status. Queries are cached in memory so repeated
// services (same name/version on several ports) only execute once.
func SearchExploits(ctx context.Context, services []ObservedService) ([]ServiceExploits, error) {
	return searchExploitsWith(ctx, services, exec.LookPath, runSearchSploit)
}

func searchExploitsWith(ctx context.Context, services []ObservedService, lookPath func(string) (string, error), run searchSploitRunner) ([]ServiceExploits, error) {
	bin, err := lookPath("searchsploit")
	if err != nil || strings.TrimSpace(bin) == "" {
		return nil, ErrSearchSploitMissing
	}

	cache := make(map[string][]ExploitHit)
	results := make([]ServiceExploits, 0, len(services))
	for _, svc := range services {
		if ctx.Err() != nil {
			return results, ctx.Err()
		}
		out := ServiceExploits{
			Port:     svc.Port,
			Protocol: svc.Protocol,
			Name:     svc.Name,
			Version:  svc.Version,
		}
		queries := searchQueries(svc)
		if len(queries) == 0 {
			out.Note = "servicio sin identificador para searchsploit"
			results = append(results, out)
			continue
		}
		var (
			merged  []ExploitHit
			used    []string
			seenEDB = make(map[string]bool)
		)
		for _, query := range queries {
			hits, cached := cache[query]
			if !cached {
				raw, runErr := run(ctx, bin, "-t", "-j", "--disable-colour", query)
				if runErr != nil {
					if ctx.Err() != nil {
						return results, ctx.Err()
					}
					out.Err = runErr.Error()
					break
				}
				hits, err = parseSearchSploitJSON(raw)
				if err != nil {
					out.Err = "JSON de searchsploit inválido: " + err.Error()
					break
				}
				cache[query] = hits
			}
			if len(hits) == 0 {
				continue
			}
			used = append(used, query)
			for _, hit := range hits {
				key := hit.EDBID
				if key == "" {
					key = hit.Title
				}
				if seenEDB[key] {
					continue
				}
				seenEDB[key] = true
				merged = append(merged, hit)
			}
		}
		out.Query = strings.Join(used, " + ")
		out.Hits = rankExploitHits(merged, svc.Port)
		results = append(results, out)
	}
	return results, ctx.Err()
}

func runSearchSploit(ctx context.Context, bin string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = err.Error()
		}
		return nil, errors.New(detail)
	}
	return stdout.Bytes(), nil
}

type searchSploitDocument struct {
	Results []struct {
		Title    string `json:"Title"`
		EDBID    string `json:"EDB-ID"`
		Type     string `json:"Type"`
		Platform string `json:"Platform"`
		Port     string `json:"Port"`
		Verified string `json:"Verified"`
		Codes    string `json:"Codes"`
	} `json:"RESULTS_EXPLOIT"`
}

func parseSearchSploitJSON(raw []byte) ([]ExploitHit, error) {
	start := bytes.IndexByte(raw, '{')
	if start < 0 {
		return nil, errors.New("respuesta vacía")
	}
	var doc searchSploitDocument
	if err := json.Unmarshal(raw[start:], &doc); err != nil {
		return nil, err
	}
	hits := make([]ExploitHit, 0, len(doc.Results))
	for _, row := range doc.Results {
		if strings.TrimSpace(row.EDBID) == "" && strings.TrimSpace(row.Title) == "" {
			continue
		}
		hits = append(hits, ExploitHit{
			EDBID:    strings.TrimSpace(row.EDBID),
			Title:    plainText(row.Title),
			Type:     plainText(row.Type),
			Platform: plainText(row.Platform),
			Port:     strings.TrimSpace(row.Port),
			Verified: strings.TrimSpace(row.Verified) == "1",
			Codes:    plainText(row.Codes),
		})
	}
	return hits, nil
}

// searchQueries builds candidate queries from most to least specific. All of
// them are executed and merged, because a version-specific title search can
// miss exploits that only mention the product/service name.
func searchQueries(svc ObservedService) []string {
	name := strings.ToLower(strings.TrimSpace(svc.Name))
	version := strings.TrimSpace(svc.Version)
	number := versionMajorMinor(version)

	var queries []string
	add := func(q string) {
		q = strings.TrimSpace(q)
		if q == "" {
			return
		}
		for _, existing := range queries {
			if strings.EqualFold(existing, q) {
				return
			}
		}
		queries = append(queries, q)
	}

	if genericServiceNames[name] {
		product := productWords(version)
		if product != "" && number != "" {
			add(product + " " + number)
		}
		add(product)
		return queries
	}

	if number != "" {
		add(name + " " + number)
	}
	add(name)
	return queries
}

func versionMajorMinor(version string) string {
	m := versionMajorMinorRe.FindStringSubmatch(version)
	if m == nil {
		return ""
	}
	return m[1] + "." + m[2]
}

// productWords extracts the product name from an Nmap version string, e.g.
// "Apache httpd 2.4.41 ((Ubuntu))" -> "Apache httpd".
func productWords(version string) string {
	var words []string
	for _, field := range strings.Fields(version) {
		word := strings.TrimFunc(field, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		})
		if word == "" {
			continue
		}
		if strings.IndexFunc(word, unicode.IsDigit) >= 0 {
			break
		}
		words = append(words, word)
		if len(words) == 3 {
			break
		}
	}
	return strings.Join(words, " ")
}

func rankExploitHits(hits []ExploitHit, port uint16) []ExploitHit {
	ranked := append([]ExploitHit(nil), hits...)
	portText := strconv.Itoa(int(port))
	score := func(hit ExploitHit) int {
		score := 0
		if hit.Port == portText {
			score += 4
		}
		if hit.Verified {
			score += 2
		}
		if strings.EqualFold(hit.Type, "remote") {
			score++
		}
		return score
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		si, sj := score(ranked[i]), score(ranked[j])
		if si != sj {
			return si > sj
		}
		return edbIDNumber(ranked[i].EDBID) > edbIDNumber(ranked[j].EDBID)
	})
	return ranked
}

func edbIDNumber(id string) int {
	n, err := strconv.Atoi(strings.TrimSpace(id))
	if err != nil {
		return 0
	}
	return n
}

// FormatExploitSummary is a compact one-line summary for logs/tests.
func FormatExploitSummary(results []ServiceExploits) string {
	services, hits := 0, 0
	for _, res := range results {
		if len(res.Hits) > 0 {
			services++
			hits += len(res.Hits)
		}
	}
	if services == 1 {
		return fmt.Sprintf("1 servicio con exploits (%d EDB)", hits)
	}
	return fmt.Sprintf("%d servicios con exploits (%d EDB)", services, hits)
}
