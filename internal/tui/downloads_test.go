package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/export"
)

func TestCancelDownloadDuringResolution(t *testing.T) {
	m := newTestSettingsModel(t)
	m.settings.Cookies = "htb_academy_session=fixture"
	m.screen = viewPaths
	next, _ := m.startExport("Example", func(ctx context.Context) export.Plan {
		<-ctx.Done()
		return export.Plan{}
	})
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	timeout := time.After(2 * time.Second)
	for m.dlRunning {
		select {
		case ev, ok := <-m.dlCh:
			if !ok {
				t.Fatal("missing final event")
			}
			next, _ = m.Update(ev)
			m = next.(Model)
		case <-timeout:
			t.Fatal("cancellation left the download screen running")
		}
	}
	if !strings.Contains(m.View(), "DESCARGA CANCELADA") {
		t.Fatal("cancellation reported as success")
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if next.(Model).screen != viewPaths {
		t.Fatal("did not return to paths")
	}
}

func TestDownloadSessionExpiredAfterPartialSuccess(t *testing.T) {
	m := newTestSettingsModel(t)
	m.screen, m.dlRunning, m.dlTotal = viewDownload, true, 4
	for _, ev := range []export.Event{
		{Kind: export.Exported, Result: academy.ExportResult{ModuleID: "1"}, Progress: export.Progress{Done: 1, Exported: 1}},
		{Kind: export.Failed, Result: academy.ExportResult{ModuleID: "2"}, Err: academy.ErrUnauthorized, Progress: export.Progress{Done: 2, Exported: 1, Failed: 1}},
	} {
		next, _ := m.Update(dlEventMsg{event: ev})
		m = next.(Model)
	}
	next, _ := m.Update(dlEventMsg{finished: true, err: academy.ErrUnauthorized})
	m = next.(Model)
	if out := m.View(); !strings.Contains(out, "2/4 (50%)") || !strings.Contains(out, "SESIÓN CADUCADA") {
		t.Fatalf("incorrect partial summary:\n%s", out)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if next.(Model).screen != viewConfig {
		t.Fatal("expected session renewal")
	}
}
