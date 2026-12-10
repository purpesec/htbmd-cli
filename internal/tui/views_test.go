package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/purpesec/htbmd-cli/internal/config"
	"github.com/purpesec/htbmd-cli/internal/labs"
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

func TestRenderOfficialHTBWriteupsInLabsAndTab(t *testing.T) {
	m := newModel(config.Defaults(), false, true)
	m.width = 120
	m.height = 35
	m.labsMachines = []labs.Machine{
		{ID: 394, Name: "Meow", OS: "Linux", Difficulty: "Very Easy", IsStartingPoint: true, Tier: "Tier 0", TierNum: 0, Retired: true},
		{ID: 1024, Name: "Spindle", OS: "Linux", Difficulty: "Easy", Retired: false},
	}
	m.rebuildLabsMachines()
	m.rebuildWriteupsList()

	m.screen = viewLabsMachines
	machinesOut := m.renderLabsMachines()
	for _, want := range []string{"[HTB]", "HTB Oficial (PDF/Web)", "app.hackthebox.com/machines/Meow"} {
		if !strings.Contains(machinesOut, want) {
			t.Fatalf("renderLabsMachines missing %q\nOutput:\n%s", want, machinesOut)
		}
	}

	m.screen = viewLabsWriteups
	wuOut := m.renderLabsWriteups()
	for _, want := range []string{"1 writeups", "[HTB]", "Meow"} {
		if !strings.Contains(wuOut, want) {
			t.Fatalf("renderLabsWriteups missing %q\nOutput:\n%s", want, wuOut)
		}
	}
	if strings.Contains(wuOut, "Spindle") {
		t.Fatalf("active machine Spindle should not appear in official writeups tab\nOutput:\n%s", wuOut)
	}
}
