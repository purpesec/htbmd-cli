package cli

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/purpesec/htbmd-cli/internal/auth"
	"github.com/purpesec/htbmd-cli/internal/config"
)

func runBrowserLoginCLI(settings config.Settings) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	res, err := auth.BrowserLogin(ctx, auth.Options{
		OnStatus: func(s string) {
			fmt.Printf("[*] %s\n", s)
		},
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "[!] Login failed: %v\n", err)
		return 1
	}

	settings.Cookies = res.AcademyCookies
	settings.LabsToken = res.LabsToken
	savedPath, err := config.Save(settings)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[!] Could not save config: %v\n", err)
		return 1
	}

	fmt.Printf("[+] Academy session saved for @%s\n", res.AcademyUser)
	if res.LabsToken != "" {
		fmt.Printf("[+] HTB Labs SSO token saved for @%s\n", res.LabsUser)
	} else if res.LabsNote != "" {
		fmt.Printf("[i] %s\n", res.LabsNote)
	}
	fmt.Printf("[+] Config saved to: %s\n", savedPath)
	return 0
}
