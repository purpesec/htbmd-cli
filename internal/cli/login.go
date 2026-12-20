package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/purpesec/htbmd-cli/internal/auth"
	"github.com/purpesec/htbmd-cli/internal/config"
	"github.com/purpesec/htbmd-cli/internal/service"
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
		if errors.Is(err, auth.ErrNoDisplay) {
			fmt.Fprintln(os.Stderr, "Sin sesión gráfica. Abre en tu navegador local:")
			fmt.Fprintln(os.Stderr, "Academy:", auth.AcademyLoginURL)
			fmt.Fprintln(os.Stderr, "Labs:", auth.LabsSettingsURL)
			fmt.Fprintln(os.Stderr, "SSH no comparte la sesión del navegador. Usa -config en el servidor para completar el acceso manual.")
			return 1
		}
		fmt.Fprintf(os.Stderr, "[!] Login failed: %v\n", err)
		return 1
	}

	savedPath, err := config.Save(service.WithLogin(settings, res))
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
