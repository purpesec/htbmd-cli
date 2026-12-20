package tui

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func openFolder(dir string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("explorer.exe", filepath.Clean(dir)).Start()
	case "darwin":
		return exec.Command("open", dir).Start()
	default:
		if _, err := exec.LookPath("termux-open"); err == nil {
			return exec.Command("termux-open", dir).Start()
		}
		return exec.Command("xdg-open", dir).Start()
	}
}

func openTarget(target string) error {
	isURL := strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://")
	switch runtime.GOOS {
	case "windows":
		if isURL {
			if err := exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", target).Start(); err == nil {
				return nil
			}
		}
		return exec.Command("cmd", "/c", "start", "", target).Start()
	case "darwin":
		return exec.Command("open", target).Start()
	default:
		if isURL {
			if _, err := exec.LookPath("termux-open-url"); err == nil {
				return exec.Command("termux-open-url", target).Start()
			}
			if _, err := exec.LookPath("wslview"); err == nil {
				return exec.Command("wslview", target).Start()
			}
			if _, err := exec.LookPath("rundll32.exe"); err == nil {
				return exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", target).Start()
			}
		}
		if _, err := exec.LookPath("termux-open"); err == nil {
			return exec.Command("termux-open", target).Start()
		}
		return exec.Command("xdg-open", target).Start()
	}
}
