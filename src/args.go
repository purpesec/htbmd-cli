package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Args struct {
	moduleUrl      string
	cookies        string
	lang           string
	localImages    bool
	outputDir      string
	listModules    bool
	findModules    string
	catalogueJSON  bool
	catalogueCosts bool
}

// getArguments parses the command line flags, falling back to values from a
// .env file (./.env or $HOME/.config/htbacademy2md/.env). Explicitly provided
// flags always take precedence over .env values.
func getArguments() Args {
	var mFlag = flag.String("m", "", "Academy module URL, public preview URL, or exact module name.")
	var listFlag = flag.Bool("list", false, "List modules from the public Academy catalogue (no cookies required).")
	var findFlag = flag.String("find", "", "Find modules in the public catalogue by name (no cookies required).")
	var jsonFlag = flag.Bool("json", false, "Output catalogue results as JSON (with -list or -find).")
	var costsFlag = flag.Bool("costs", false, "Look up public module unlock costs (with -list or -find).")
	var cFlag = flag.String("c", "", "Academy Cookies for authorization. Falls back to HTB_COOKIES in .env.")
	var langFlag = flag.String("lang", "", "Language code for translated content (e.g. es, fr, de, ja). Empty = original English content.")
	var imgFlag = flag.Bool("local_images", false, "Save images locally rather than referencing the URL location.")
	var envFlag = flag.String("env", "", "Path to an .env file with default values (default: ./.env or ~/.config/htbacademy2md/.env).")
	var outputFlag = flag.String("output", "", "Existing directory in which to save the export (default: current directory).")
	flag.Parse()

	// Remember which flags were explicitly set on the command line.
	setFlags := map[string]bool{}
	flag.Visit(func(f *flag.Flag) { setFlags[f.Name] = true })

	arg := Args{
		moduleUrl:      *mFlag,
		cookies:        *cFlag,
		lang:           *langFlag,
		localImages:    *imgFlag,
		outputDir:      *outputFlag,
		listModules:    *listFlag,
		findModules:    strings.TrimSpace(*findFlag),
		catalogueJSON:  *jsonFlag,
		catalogueCosts: *costsFlag,
	}

	if setFlags["find"] && arg.findModules == "" {
		die(fmt.Errorf("-find requires a non-empty search term"))
	}
	if arg.listModules || arg.findModules != "" {
		if setFlags["m"] || (arg.listModules && arg.findModules != "") {
			die(fmt.Errorf("use only one of -m, -list, and -find"))
		}
		return arg
	}
	if arg.catalogueJSON {
		die(fmt.Errorf("-json requires -list or -find"))
	}
	if arg.catalogueCosts {
		die(fmt.Errorf("-costs requires -list or -find"))
	}

	env := loadEnv(*envFlag)

	if !setFlags["c"] {
		if v := env["HTB_COOKIES"]; v != "" {
			arg.cookies = v
		}
	}
	if !setFlags["lang"] {
		if v := env["HTB_LANG"]; v != "" {
			arg.lang = v
		}
	}
	if !setFlags["local_images"] {
		if v := env["HTB_LOCAL_IMAGES"]; v != "" {
			arg.localImages = parseBool(v)
		}
	}

	if arg.moduleUrl == "" || arg.cookies == "" {
		fmt.Println("Export requires -m and HTB Academy cookies. Use -h for help or -find to search the catalogue.")
		fmt.Println("Tip: you can store your cookies and defaults in a .env file (see .env.example).")
		os.Exit(1)
	}

	return arg
}

// loadEnv reads a simple KEY=VALUE file. When path is empty it looks for
// ./.env first and then $HOME/.config/htbacademy2md/.env. Missing files are
// not an error; an explicitly provided path that cannot be read is.
func loadEnv(path string) map[string]string {
	if path != "" {
		env, err := parseEnvFile(path)
		if err != nil {
			die(fmt.Errorf("could not read env file %s: %w", path, err))
		}
		return env
	}

	candidates := []string{".env"}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(home, ".config", "htbacademy2md", ".env"))
	}

	for _, candidate := range candidates {
		if env, err := parseEnvFile(candidate); err == nil {
			return env
		}
	}

	return map[string]string{}
}

// parseEnvFile reads KEY=VALUE pairs, ignoring blank lines and lines starting
// with '#'. Matching surrounding single or double quotes are stripped.
func parseEnvFile(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	env := map[string]string{}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024) // cookie values can be long
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		key, value, found := strings.Cut(line, "=")
		if !found {
			fmt.Printf("Warning: ignoring malformed line %d in %s\n", lineNo, path)
			continue
		}

		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if len(value) >= 2 {
			first, last := value[0], value[len(value)-1]
			if (first == '"' && last == '"') || (first == '\'' && last == '\'') {
				value = value[1 : len(value)-1]
			}
		}

		env[key] = value
	}

	return env, scanner.Err()
}

// parseBool accepts the usual truthy strings used in config files.
func parseBool(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "y", "on":
		return true
	}
	return false
}
