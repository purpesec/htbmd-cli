package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

func main() {
	options := getArguments()
	catalogClient := newCatalogueClient()
	if options.listModules || options.findModules != "" {
		modules, err := fetchCatalogue(catalogClient)
		if err != nil {
			die(err)
		}
		results := findModules(modules, options.findModules)
		if options.catalogueCosts && len(results) != 0 {
			if err := addCatalogueCosts(catalogClient, results); err != nil && !options.catalogueJSON {
				fmt.Fprintln(os.Stderr, "Module costs unavailable:", err)
			}
		}
		if options.catalogueJSON {
			if err := json.NewEncoder(os.Stdout).Encode(results); err != nil {
				die(err)
			}
			return
		}
		if len(results) == 0 {
			fmt.Printf("No modules found for %q.\n", options.findModules)
			return
		}
		for _, module := range results {
			if options.catalogueCosts {
				label := "-"
				if module.CostCubes != nil {
					label = fmt.Sprintf("%d", *module.CostCubes)
				}
				fmt.Printf("%s\t%s\t%s\n", module.Name, module.PreviewURL, label)
			} else {
				fmt.Printf("%s\t%s\n", module.Name, module.PreviewURL)
			}
		}
		return
	}

	if options.outputDir != "" {
		if err := os.Chdir(options.outputDir); err != nil {
			die(fmt.Errorf("could not open export directory: %w", err))
		}
	}
	session, err := newClient(options.cookies)
	if err != nil {
		die(err)
	}
	module, err := resolveModule(catalogClient, strings.TrimSpace(options.moduleUrl))
	if err != nil {
		die(err)
	}
	fmt.Println("Downloading requested module...")
	title, content := getModule(module, session, options.lang)

	if options.localImages {
		fmt.Println("Downloading module images...")
		content = getImagesLocally(content, module.id)
	} else {
		// Fix image URLs to be absolute
		content = fixImageUrls(content)
	}

	markdownContent := cleanMarkdown(content)

	err = os.WriteFile(title+".md", []byte(markdownContent), 0666)
	if err != nil {
		die(err)
	}
	fmt.Println("Finished downloading module!")
}

func cleanMarkdown(sections []string) string {
	var markdown string
	for _, content := range sections {
		markdown += content + "\n\n\n"
	}

	// Strip some content for proper code blocks.
	markdown = strings.ReplaceAll(markdown, "shell-session", "shell")
	markdown = strings.ReplaceAll(markdown, "powershell-session", "powershell")
	markdown = strings.ReplaceAll(markdown, "cmd-session", "shell")
	// Remove bash prompts - handle both with and without leading space
	markdown = strings.ReplaceAll(markdown, " [!bash!]$ ", " ")
	markdown = strings.ReplaceAll(markdown, "[!bash!]$ ", "")

	// Fix malformed code block closures (remove leading/trailing spaces from lines with only backticks)
	markdown = fixCodeBlockFences(markdown)

	return markdown
}

func fixCodeBlockFences(content string) string {
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		// If the line is only backticks (with optional language identifier)
		if strings.HasPrefix(trimmed, "```") {
			lines[i] = trimmed
		}
	}
	return strings.Join(lines, "\n")
}
