package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/purpesec/htbmd-cli/internal/config"
	"github.com/purpesec/htbmd-cli/internal/service"
	"github.com/purpesec/htbmd-cli/internal/tui"
)

func runProgressCLI(settings config.Settings, scope string, asJSON bool) int {
	mode := strings.ToLower(strings.TrimSpace(scope))
	if mode != "academy" && mode != "labs" && mode != "all" {
		fmt.Fprintf(os.Stderr, "Error: -progress must be 'academy', 'labs', or 'all' (got %q)\n", scope)
		return 2
	}

	out := service.LoadProgress(settings, mode)
	exitCode := 0
	switch {
	case errors.Is(out.AcademyErr, service.ErrMissingCookie):
		fmt.Fprintln(os.Stderr, "Error: HTB_COOKIES required for Academy progress. Run `htbmd -config`.")
		exitCode = 1
	case out.AcademyErr != nil:
		fmt.Fprintln(os.Stderr, "Error", out.AcademyErr)
		exitCode = 1
	case out.Academy != nil && !asJSON:
		tui.RenderAcademyDashboard(os.Stdout, *out.Academy, settings.OutputDir)
	}

	switch {
	case errors.Is(out.LabsErr, service.ErrMissingToken):
		if mode == "labs" {
			fmt.Fprintln(os.Stderr, "Error: HTB_LABS_TOKEN not configured. Generate an App Token at https://app.hackthebox.com/profile/settings and run `htbmd -config`.")
			exitCode = 1
		} else if !asJSON {
			fmt.Fprintln(os.Stdout, "\n[i] HTB Labs token not configured (run `htbmd -config` option [9] to enable Labs telemetry).")
		}
	case out.LabsErr != nil:
		fmt.Fprintln(os.Stderr, "Error", out.LabsErr)
		exitCode = 1
	case out.Labs != nil && !asJSON:
		tui.RenderLabsDashboard(os.Stdout, *out.Labs)
	}

	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(out); err != nil {
			fmt.Fprintln(os.Stderr, "Error writing progress:", err)
			return 1
		}
	}
	return exitCode
}
