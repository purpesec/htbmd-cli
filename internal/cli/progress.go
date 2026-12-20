package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/config"
	"github.com/purpesec/htbmd-cli/internal/labs"
	"github.com/purpesec/htbmd-cli/internal/tui"
)

func runProgressCLI(settings config.Settings, scope string, asJSON bool) int {
	mode := strings.ToLower(strings.TrimSpace(scope))
	if mode != "academy" && mode != "labs" && mode != "all" {
		fmt.Fprintf(os.Stderr, "Error: -progress must be 'academy', 'labs', or 'all' (got %q)\n", scope)
		return 2
	}

	type combinedReport struct {
		Academy *academy.ProgressReport `json:"academy,omitempty"`
		Labs    *labs.ProgressReport    `json:"labs,omitempty"`
	}
	var out combinedReport
	exitCode := 0

	if mode == "academy" || mode == "all" {
		if strings.TrimSpace(settings.Cookies) == "" {
			fmt.Fprintln(os.Stderr, "Error: HTB_COOKIES required for Academy progress. Run `htbmd -config`.")
			exitCode = 1
		} else {
			client, err := academy.NewClient(settings.Cookies)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error initializing Academy client: %v\n", err)
				exitCode = 1
			} else {
				rep, err := academy.FetchProgress(client)
				if err != nil {
					fmt.Fprintf(os.Stderr, "Error fetching Academy progress: %v\n", err)
					exitCode = 1
				} else {
					out.Academy = &rep
					if !asJSON {
						tui.RenderAcademyDashboard(os.Stdout, rep, settings.OutputDir)
					}
				}
			}
		}
	}

	if mode == "labs" || mode == "all" {
		if strings.TrimSpace(settings.LabsToken) == "" {
			if mode == "labs" {
				fmt.Fprintln(os.Stderr, "Error: HTB_LABS_TOKEN not configured. Generate an App Token at https://app.hackthebox.com/profile/settings and run `htbmd -config`.")
				exitCode = 1
			} else if !asJSON {
				fmt.Fprintln(os.Stdout, "\n[i] HTB Labs token not configured (run `htbmd -config` option [9] to enable Labs telemetry).")
			}
		} else {
			lClient, err := labs.NewClient(settings.LabsToken)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error initializing HTB Labs client: %v\n", err)
				exitCode = 1
			} else {
				rep, err := labs.FetchProgress(lClient)
				if err != nil {
					fmt.Fprintf(os.Stderr, "Error fetching HTB Labs progress: %v\n", err)
					exitCode = 1
				} else {
					out.Labs = &rep
					if !asJSON {
						tui.RenderLabsDashboard(os.Stdout, rep)
					}
				}
			}
		}
	}

	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(out)
	}
	return exitCode
}
