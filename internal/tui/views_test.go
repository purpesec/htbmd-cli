package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/purpesec/htbmd-cli/internal/config"
)

func TestRenderDownloadSingleModuleReadableNoWrap(t *testing.T) {
	m := newModel(config.Defaults(), false, false)
	m.width = 104
	m.height = 28
	m.screen = viewDownload
	m.dlTitle = "AI Data Attacks"
	m.dlTotal = 1
	m.dlDone = 1
	m.dlExported = 1
	m.dlUnlocked = 1
	m.dlWorkers = 1
	m.dlStartedAt = time.Now().Add(-12 * time.Second)
	m.dlFinishedAt = time.Now()
	m.dlRunning = false
	m.dlRows = []dlLogRow{
		{
			kind:       "OK",
			idx:        1,
			moduleID:   "302",
			area:       "Offensive",
			title:      "AI Data Attacks",
			sections:   25,
			hasEmb:     true,
			hasPDF:     true,
			unlocked:   true,
			outputDir:  `C:\Users\anthg\HTB-Academy\Offensive\ai-data-attacks`,
			durSeconds: 12.6,
		},
	}

	out := m.renderDownload()
	for _, want := range []string{
		"DESCARGA COMPLETADA",
		"ESTADO",
		"MODULO",
		"SECC",
		"ARCHIVOS",
		"TIEMPO",
		"AI Data Attacks",
		"Archivos guardados:",
		"AI Data Attacks.md",
		"AI Data Attacks-embedded.md",
		"AI Data Attacks.pdf",
		"Abrir carpeta",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("renderDownload missing %q\nOutput:\n%s", want, out)
		}
	}
}
