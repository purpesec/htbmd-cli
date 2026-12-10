package tui

import (
	"context"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/config"
	"github.com/purpesec/htbmd-cli/internal/labs"
)

func TestVPNPromptStaysInCard(t *testing.T) {
	m := newModel(config.Defaults(), false, true)
	m.screen = viewLabsAutomation
	m.needsSudo = func() bool { return true }
	next, _ := m.runWithSudoIfNeeded("vpn", Model.beginVPNConnect)
	next, _ = next.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("example")})
	view := next.View()
	if !strings.Contains(view, "Contraseña sudo:") || strings.Contains(view, "example") {
		t.Fatal("expected a masked VPN prompt in the card")
	}
	next, cmd := next.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd != nil || next.(Model).automation.sudoIntent != "" {
		t.Fatal("Esc should dismiss authorization without connecting")
	}
}

// applyMsgChain executes a command (possibly a tea.BatchMsg) and feeds the
// resulting messages into the model, mirroring the bubbletea runtime.
func applyMsgChain(t *testing.T, m *Model, msg tea.Msg) {
	t.Helper()
	if b, ok := msg.(tea.BatchMsg); ok {
		for _, c := range b {
			applyMsgChain(t, m, c())
		}
		return
	}
	after, _ := m.Update(msg)
	*m = after.(Model)
}

func TestLabsAutomationMachineNavigation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	m := newModel(config.Defaults(), false, false)
	m.autoStartPipeline = false
	m.screen = viewLabsMachines
	m.labsSearch.SetValue("example")
	m.labsFiltered = []labs.Machine{
		{Name: "Example Tier", IsStartingPoint: true},
		{Name: "Example Regular"},
	}
	after, first := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = after.(Model)
	if m.screen != viewLabsAutomation || first == nil {
		t.Fatal("Enter did not open the machine")
	}
	firstDir := m.automation.dir
	after, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = after.(Model)
	if m.labsCursor != 0 || m.labsSearch.Value() != "example" {
		t.Fatal("Esc lost machine selection or search")
	}
	click := tea.MouseMsg{X: 2, Y: 6, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress}
	outside := click
	outside.X = m.labsMachinesListWidth() + 3
	after, cmd := m.Update(outside)
	if after.(Model).screen != viewLabsMachines || cmd != nil {
		t.Fatal("clicking the sidebar should leave the list open")
	}
	after, second := m.Update(click)
	m = after.(Model)
	if m.screen != viewLabsAutomation || second == nil || m.automation.dir == firstDir {
		t.Fatal("one click did not open the second machine")
	}
	applyMsgChain(t, &m, first())
	if m.automation.loaded {
		t.Fatal("a late result replaced the current machine")
	}
	applyMsgChain(t, &m, second())
	if !m.automation.loaded || m.automation.vpnWarning == "" ||
		!strings.Contains(m.View(), "Sin servicios escaneados") {
		t.Fatalf("offline runtime did not render: %s", m.View())
	}
	if _, err := os.Stat(filepath.Join(home, "HTB-Labs")); !os.IsNotExist(err) {
		t.Fatal("opening a machine must not create ~/HTB-Labs folders")
	}
	reportPath := filepath.Join(m.automation.dir, "nmap", "later.xml")
	if err := os.MkdirAll(filepath.Dir(reportPath), 0o755); err != nil {
		t.Fatal(err)
	}
	content := `<nmaprun><host><address addrtype="ipv4" addr="192.0.2.7"/><ports><port protocol="tcp" portid="80"><state state="open"/><service name="http"/></port></ports></host></nmaprun>`
	if err := os.WriteFile(reportPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	after, refresh := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	m = after.(Model)
	applyMsgChain(t, &m, refresh())
	if !strings.Contains(m.View(), "80/tcp") {
		t.Fatalf("refresh did not render discovered service in TUI: %s", m.View())
	}
}

func TestLabsAutomationEnumerationFlow(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	m := newModel(config.Defaults(), false, false)
	m.autoStartPipeline = false
	m.hostEnv = func() labs.HostEnv {
		return labs.HostEnv{GOOS: "linux", DistroID: "kali", PrettyName: "Kali GNU/Linux Rolling", IsKali: true}
	}
	m.needsSudo = func() bool { return false }
	m.enumRunner = func(ctx context.Context, opts labs.EnumRunOptions) labs.EnumRunResult {
		if opts.OnPhase != nil {
			opts.OnPhase("nmap --top-ports 1000")
		}
		return labs.EnumRunResult{
			IP:       opts.TargetIP,
			Env:      "test (nmap)",
			ScansDir: filepath.Join(opts.WorkspaceDir, "results", opts.TargetIP, "scans"),
			Commands: []string{"nmap --top-ports 1000"},
		}
	}
	m.screen = viewLabsMachines
	m.labsFiltered = []labs.Machine{{Name: "Box"}}
	after, open := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = after.(Model)
	applyMsgChain(t, &m, open())

	// No IP available: [e] asks for the target IP instead of running.
	after, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
	m = after.(Model)
	if !m.automation.enumInputActive || m.automation.enumRunning {
		t.Fatal("[e] without IP should open the IP input")
	}
	// Esc cancels the input.
	after, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = after.(Model)
	if m.automation.enumInputActive {
		t.Fatal("Esc should close the IP input")
	}

	// With a machine IP, [e] starts the enumeration directly.
	m.automation.machine.IP = "10.129.1.1"
	after, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
	m = after.(Model)
	if !m.automation.enumRunning || cmd == nil {
		t.Fatal("[e] with IP should start the enumeration")
	}
	if !strings.Contains(m.View(), "Enumeración") {
		t.Fatalf("running state not rendered: %s", m.View())
	}

	// Enter with a valid IP starts a run and the events finish it.
	m.automation.enumRunning = false
	m.automation.machine.IP = ""
	after, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
	m = after.(Model)
	m.automation.enumInput.SetValue("10.0.0.5")
	after, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = after.(Model)
	if !m.automation.enumRunning || cmd == nil {
		t.Fatal("Enter with valid IP should start the enumeration")
	}
	// Drain phase event, then the done event.
	after, next := m.Update(cmd())
	m = after.(Model)
	if next == nil {
		t.Fatal("expected wait command after phase event")
	}
	after, refreshCmd := m.Update(next())
	m = after.(Model)
	if m.automation.enumRunning {
		t.Fatal("enumeration should be finished")
	}
	if !strings.Contains(m.View(), "Enumeración terminada") {
		t.Fatalf("finish notice not rendered: %s", m.View())
	}
	if refreshCmd == nil {
		t.Fatal("expected refresh command after finish")
	}
	_ = refreshCmd
}

func TestLabsAutomationBlocksNonKaliHosts(t *testing.T) {
	for _, host := range []labs.HostEnv{
		{GOOS: "windows", PrettyName: "Windows", IsKali: false},
		{GOOS: "linux", DistroID: "ubuntu", PrettyName: "Ubuntu 24.04 LTS", IsKali: false},
	} {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		m := newModel(config.Defaults(), false, false)
		m.hostEnv = func() labs.HostEnv { return host }
		m.screen = viewLabsMachines
		m.labsFiltered = []labs.Machine{{Name: "Box"}}
		after, open := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		m = after.(Model)
		applyMsgChain(t, &m, open())

		after, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
		m = after.(Model)
		if m.automation.enumRunning || m.automation.enumInputActive {
			t.Fatalf("non-Kali host %s should not start enumeration or ask for IP", host.PrettyName)
		}
		if !strings.Contains(m.automation.issue, "Kali Linux") || !strings.Contains(m.View(), "Kali Linux") {
			t.Fatalf("expected Kali-only guidance on %s, issue=%q view=%s", host.PrettyName, m.automation.issue, m.View())
		}

		for _, r := range []rune{'a', 'v'} {
			m.automation.issue = ""
			after, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
			m = after.(Model)
			if m.automation.pipelineRunning || !strings.Contains(m.automation.issue, "Kali Linux") {
				t.Fatalf("key [%c] on %s should be blocked cleanly, issue=%q", r, host.PrettyName, m.automation.issue)
			}
		}
	}
}

func TestLabsAutomationFullAutoPipelineVPNAndIPAndEnum(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	m := newModel(config.Defaults(), false, false)
	m.autoStartPipeline = false
	m.hostEnv = func() labs.HostEnv {
		return labs.HostEnv{GOOS: "linux", DistroID: "kali", PrettyName: "Kali GNU/Linux Rolling", IsKali: true}
	}
	m.needsSudo = func() bool { return false }
	m.vpnStarter = func(ctx context.Context, wsDir string, mc labs.Machine, token string, onPhase func(string)) (labs.VPNStatus, error) {
		if onPhase != nil {
			onPhase("Iniciando OpenVPN en segundo plano...")
		}
		return labs.VPNStatus{
			Connected: true,
			Interface: "tun0",
			IPv4:      "10.10.14.23",
			Profile:   "starting-point-us.ovpn",
			Managed:   true,
		}, nil
	}
	m.ipResolver = func(ctx context.Context, token string, mc labs.Machine, onPhase func(string)) (string, error) {
		if onPhase != nil {
			onPhase("Encendiendo instancia...")
		}
		return "10.129.55.12", nil
	}
	var scannedIP string
	m.enumRunner = func(ctx context.Context, opts labs.EnumRunOptions) labs.EnumRunResult {
		scannedIP = opts.TargetIP
		return labs.EnumRunResult{IP: opts.TargetIP, Env: "Kali Linux (nmap)", ScansDir: filepath.Join(opts.WorkspaceDir, "results", opts.TargetIP, "scans")}
	}

	m.screen = viewLabsMachines
	m.labsFiltered = []labs.Machine{{ID: 394, Name: "Meow", IsStartingPoint: true}}
	after, open := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = after.(Model)
	applyMsgChain(t, &m, open())

	after, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	m = after.(Model)
	if !m.automation.pipelineRunning || cmd == nil {
		t.Fatal("expected [a] to start full auto pipeline")
	}

	// Drain pipeline events until done triggers startEnumerationCmd, then drain enumRunner.
	for i := 0; i < 8 && m.automation.pipelineRunning; i++ {
		applyMsgChain(t, &m, waitAutoPipelineEventCmd(m.automation.pipelineCh)())
	}
	for i := 0; i < 8 && m.automation.enumRunning; i++ {
		applyMsgChain(t, &m, waitEnumEventCmd(m.automation.enumCh)())
	}
	if !m.automation.vpnStatus.Connected || m.automation.vpnStatus.IPv4 != "10.10.14.23" {
		t.Fatalf("expected live VPN IPv4, got %+v", m.automation.vpnStatus)
	}
	if m.automation.machine.IP != "10.129.55.12" || scannedIP != "10.129.55.12" {
		t.Fatalf("expected auto enumeration with resolved target IP 10.129.55.12, got machine.IP=%q scanned=%q", m.automation.machine.IP, scannedIP)
	}
	view := m.View()
	if !strings.Contains(view, "10.10.14.23") || !strings.Contains(view, "10.129.55.12") {
		t.Fatalf("expected both VPN IP and target IP in view:\n%s", view)
	}
}

func TestLabsAutomationAutoStartsPipelineOnOpen(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	m := newModel(config.Defaults(), false, false)
	if !m.autoStartPipeline {
		t.Fatal("autoStartPipeline should default to true")
	}
	m.hostEnv = func() labs.HostEnv {
		return labs.HostEnv{GOOS: "linux", DistroID: "kali", PrettyName: "Kali GNU/Linux Rolling", IsKali: true}
	}
	m.needsSudo = func() bool { return false }
	m.vpnStarter = func(ctx context.Context, wsDir string, mc labs.Machine, token string, onPhase func(string)) (labs.VPNStatus, error) {
		if onPhase != nil {
			onPhase("Iniciando OpenVPN en segundo plano...")
		}
		return labs.VPNStatus{Connected: true, Interface: "tun0", IPv4: "10.10.14.23", Profile: "labs-us.ovpn", Managed: true}, nil
	}
	m.ipResolver = func(ctx context.Context, token string, mc labs.Machine, onPhase func(string)) (string, error) {
		if onPhase != nil {
			onPhase("Consultando IP en HTB Labs...")
		}
		return "10.129.55.12", nil
	}
	var scannedIP string
	m.enumRunner = func(ctx context.Context, opts labs.EnumRunOptions) labs.EnumRunResult {
		scannedIP = opts.TargetIP
		return labs.EnumRunResult{IP: opts.TargetIP, Env: "Kali Linux (nmap)", ScansDir: filepath.Join(opts.WorkspaceDir, "results", opts.TargetIP, "scans")}
	}

	m.screen = viewLabsMachines
	m.labsFiltered = []labs.Machine{{ID: 394, Name: "Meow", IsStartingPoint: true}}
	after, open := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = after.(Model)
	applyMsgChain(t, &m, open())

	// The card must start VPN+IP by itself, without pressing [a].
	if !m.automation.pipelineRunning || !m.automation.pipelineAuto {
		t.Fatalf("opening the card should auto-start the pipeline: running=%v auto=%v",
			m.automation.pipelineRunning, m.automation.pipelineAuto)
	}
	for i := 0; i < 8 && m.automation.pipelineRunning; i++ {
		applyMsgChain(t, &m, waitAutoPipelineEventCmd(m.automation.pipelineCh)())
	}
	for i := 0; i < 8 && m.automation.enumRunning; i++ {
		applyMsgChain(t, &m, waitEnumEventCmd(m.automation.enumCh)())
	}
	if !m.automation.vpnStatus.Connected || m.automation.vpnStatus.IPv4 != "10.10.14.23" {
		t.Fatalf("expected background VPN status, got %+v", m.automation.vpnStatus)
	}
	if m.automation.machine.IP != "10.129.55.12" || scannedIP != "10.129.55.12" {
		t.Fatalf("expected auto enumeration of 10.129.55.12, got IP=%q scanned=%q", m.automation.machine.IP, scannedIP)
	}
	view := m.View()
	if !strings.Contains(view, "OBJETIVO") || !strings.Contains(view, "10.129.55.12") || !strings.Contains(view, "10.10.14.23") {
		t.Fatalf("objective box should show VPN and target IP:\n%s", view)
	}
}

func TestLabsAutomationAutoStartSkipsExistingReports(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	m := newModel(config.Defaults(), false, false)
	m.hostEnv = func() labs.HostEnv {
		return labs.HostEnv{GOOS: "linux", DistroID: "kali", PrettyName: "Kali GNU/Linux Rolling", IsKali: true}
	}
	m.needsSudo = func() bool { return false }
	m.vpnStarter = func(ctx context.Context, wsDir string, mc labs.Machine, token string, onPhase func(string)) (labs.VPNStatus, error) {
		return labs.VPNStatus{Connected: true, Interface: "tun0", IPv4: "10.10.14.23", Managed: true}, nil
	}
	const targetIP = "10.129.55.12"
	m.ipResolver = func(ctx context.Context, token string, mc labs.Machine, onPhase func(string)) (string, error) {
		return targetIP, nil
	}
	enumCalled := false
	m.enumRunner = func(ctx context.Context, opts labs.EnumRunOptions) labs.EnumRunResult {
		enumCalled = true
		return labs.EnumRunResult{IP: opts.TargetIP}
	}

	mc := labs.Machine{ID: 394, Name: "Meow", IsStartingPoint: true}
	wsDir := labs.MachineRuntimeDir(mc)
	scans := filepath.Join(wsDir, "nmap", "xml")
	if err := os.MkdirAll(scans, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scans, "02-full-tcp.xml"), []byte(`<nmaprun><host><address addrtype="ipv4" addr="10.129.55.12"/></host></nmaprun>`), 0o600); err != nil {
		t.Fatal(err)
	}

	m.screen = viewLabsMachines
	m.labsFiltered = []labs.Machine{mc}
	after, open := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = after.(Model)
	applyMsgChain(t, &m, open())
	for i := 0; i < 8 && m.automation.pipelineRunning; i++ {
		applyMsgChain(t, &m, waitAutoPipelineEventCmd(m.automation.pipelineCh)())
	}
	if enumCalled {
		t.Fatal("auto-open should not re-scan when reports already exist")
	}
	if !strings.Contains(m.automation.enumNotice, "Ya hay informes") {
		t.Fatalf("expected existing-reports notice, got %q", m.automation.enumNotice)
	}
	if m.automation.machine.IP != targetIP {
		t.Fatalf("target IP should still be resolved and shown, got %q", m.automation.machine.IP)
	}
}

func TestLabsAutomationAutoPipelineFallsBackToManualIPOnSpawnError(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	m := newModel(config.Defaults(), false, false)
	m.autoStartPipeline = false
	m.hostEnv = func() labs.HostEnv {
		return labs.HostEnv{GOOS: "linux", DistroID: "kali", PrettyName: "Kali GNU/Linux Rolling", IsKali: true}
	}
	m.needsSudo = func() bool { return false }
	m.vpnStarter = func(ctx context.Context, wsDir string, mc labs.Machine, token string, onPhase func(string)) (labs.VPNStatus, error) {
		return labs.VPNStatus{Connected: true, Interface: "tun0", IPv4: "10.10.14.23", Managed: true}, nil
	}
	m.ipResolver = func(ctx context.Context, token string, mc labs.Machine, onPhase func(string)) (string, error) {
		return "", os.ErrInvalid
	}

	m.screen = viewLabsMachines
	m.labsFiltered = []labs.Machine{{ID: 394, Name: "Meow", IsStartingPoint: true}}
	after, open := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = after.(Model)
	applyMsgChain(t, &m, open())

	after, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	m = after.(Model)
	for i := 0; i < 6 && cmd != nil && m.automation.pipelineRunning; i++ {
		msg := cmd()
		applyMsgChain(t, &m, msg)
		if m.automation.pipelineRunning {
			cmd = waitAutoPipelineEventCmd(m.automation.pipelineCh)
		}
	}
	if !m.automation.vpnStatus.Connected {
		t.Fatal("expected VPN status preserved after spawn error")
	}
	if !m.automation.enumInputActive {
		t.Fatal("expected manual IP prompt to open when spawn fails after VPN connects")
	}
}

func TestLabsAutomationUppercaseAndMouseClickTriggerAuto(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	m := newModel(config.Defaults(), false, false)
	m.hostEnv = func() labs.HostEnv {
		return labs.HostEnv{GOOS: "linux", DistroID: "kali", PrettyName: "Kali GNU/Linux Rolling", IsKali: true}
	}
	m.needsSudo = func() bool { return false }
	m.vpnStarter = func(ctx context.Context, wsDir string, mc labs.Machine, token string, onPhase func(string)) (labs.VPNStatus, error) {
		return labs.VPNStatus{Connected: true, Interface: "tun0", IPv4: "10.10.14.23", Managed: true}, nil
	}
	m.ipResolver = func(ctx context.Context, token string, mc labs.Machine, onPhase func(string)) (string, error) {
		return "10.129.1.9", nil
	}
	m.enumRunner = func(ctx context.Context, opts labs.EnumRunOptions) labs.EnumRunResult {
		return labs.EnumRunResult{IP: opts.TargetIP, Env: "Kali Linux (nmap)"}
	}

	m.screen = viewLabsMachines
	m.labsFiltered = []labs.Machine{{ID: 394, Name: "Fawn", IsStartingPoint: true}}
	after, open := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = after.(Model)
	applyMsgChain(t, &m, open())

	// Uppercase 'A' (Caps Lock ON) must work identically to 'a'.
	m.automation.pipelineRunning = false
	after, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'A'}})
	m = after.(Model)
	if !m.automation.pipelineRunning || cmd == nil {
		t.Fatal("uppercase [A] should trigger full auto pipeline")
	}
	// Cancel and verify mouse click on Y=3 ("[a] Auto 1-clic...") also triggers it.
	after, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'X'}})
	m = after.(Model)
	m.automation.pipelineRunning = false
	after, cmd = m.Update(tea.MouseMsg{X: 10, Y: 3, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = after.(Model)
	if !m.automation.pipelineRunning || cmd == nil {
		t.Fatal("clicking [a] Auto 1-clic banner at Y=3 should trigger full auto pipeline")
	}
}

func TestLabsAutomationSearchSploitByPort(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	m := newModel(config.Defaults(), false, false)
	m.autoStartPipeline = false
	m.width, m.height = 160, 60
	m.hostEnv = func() labs.HostEnv {
		return labs.HostEnv{GOOS: "linux", DistroID: "kali", PrettyName: "Kali GNU/Linux Rolling", IsKali: true}
	}

	after, open := m.openLabsAutomation(labs.Machine{Name: "Meow"})
	m = after.(Model)
	applyMsgChain(t, &m, open())
	m.automation.loaded = true
	m.automation.report.Services = []labs.ObservedService{{
		Address:  netip.MustParseAddr("10.129.168.104"),
		Protocol: "tcp",
		Port:     6379,
		Name:     "redis",
		Version:  "Redis key-value store 5.0.7",
	}}
	m.updateAutomationContent()

	var searched []labs.ObservedService
	m.exploitSearcher = func(ctx context.Context, services []labs.ObservedService) ([]labs.ServiceExploits, error) {
		searched = append([]labs.ObservedService(nil), services...)
		return []labs.ServiceExploits{{
			Port:     6379,
			Protocol: "tcp",
			Name:     "redis",
			Version:  "Redis key-value store 5.0.7",
			Query:    "redis",
			Hits: []labs.ExploitHit{{
				EDBID:    "47195",
				Title:    "Redis 4.x / 5.x - Unauthenticated Code Execution (Metasploit)",
				Type:     "remote",
				Platform: "linux",
				Port:     "6379",
				Verified: true,
			}},
		}}, nil
	}

	after, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	m = after.(Model)
	if !m.automation.exploitRunning || cmd == nil {
		t.Fatal("[s] should start the SearchSploit lookup")
	}
	applyMsgChain(t, &m, cmd())
	if m.automation.exploitRunning {
		t.Fatal("SearchSploit lookup should be finished")
	}
	if len(searched) != 1 || searched[0].Port != 6379 || searched[0].Name != "redis" {
		t.Fatalf("searchsploit received unexpected services: %+v", searched)
	}
	view := m.View()
	for _, want := range []string{"EXPLOITS · SEARCHSPLOIT", "6379/tcp", "EDB-47195", "q: redis"} {
		if !strings.Contains(view, want) {
			t.Fatalf("SearchSploit results missing %q:\n%s", want, view)
		}
	}

	// Errors from searchsploit are rendered inline.
	m.exploitSearcher = func(ctx context.Context, services []labs.ObservedService) ([]labs.ServiceExploits, error) {
		return nil, labs.ErrSearchSploitMissing
	}
	after, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	m = after.(Model)
	applyMsgChain(t, &m, cmd())
	if !strings.Contains(m.View(), "searchsploit no está instalado") {
		t.Fatalf("missing searchsploit error not rendered:\n%s", m.View())
	}

	// Without observed services the action explains what to do instead of running.
	m.automation.report.Services = nil
	m.automation.exploitResults = nil
	m.automation.exploitNotice = ""
	m.updateAutomationContent()
	after, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	m = after.(Model)
	if cmd != nil || !strings.Contains(m.automation.exploitNotice, "No hay puertos observados") {
		t.Fatalf("expected guidance without services, got cmd=%v notice=%q", cmd, m.automation.exploitNotice)
	}
}

func TestLabsAutomationAutoStartErrorDoesNotTrapKeys(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	m := newModel(config.Defaults(), false, false)
	m.hostEnv = func() labs.HostEnv {
		return labs.HostEnv{GOOS: "linux", DistroID: "kali", PrettyName: "Kali GNU/Linux Rolling", IsKali: true}
	}
	m.needsSudo = func() bool { return false }
	m.vpnStarter = func(ctx context.Context, wsDir string, mc labs.Machine, token string, onPhase func(string)) (labs.VPNStatus, error) {
		return labs.VPNStatus{Connected: true, Interface: "tun0", IPv4: "10.10.14.23", Managed: true}, nil
	}
	m.ipResolver = func(ctx context.Context, token string, mc labs.Machine, onPhase func(string)) (string, error) {
		return "", os.ErrInvalid
	}

	m.screen = viewLabsMachines
	// Deliberately plant a stale cached IP on the machine entry: openLabsAutomation must clear it and query ipResolver.
	var resolvedMachines []string
	origResolver := m.ipResolver
	m.ipResolver = func(ctx context.Context, token string, mc labs.Machine, onPhase func(string)) (string, error) {
		resolvedMachines = append(resolvedMachines, mc.Name)
		return origResolver(ctx, token, mc, onPhase)
	}
	m.labsFiltered = []labs.Machine{{ID: 393, Name: "Fawn", IsStartingPoint: true, IP: "10.129.169.17"}}
	after, open := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = after.(Model)
	if m.automation.machine.IP != "" {
		t.Fatalf("expected stale machine IP to be cleared on open, got %q", m.automation.machine.IP)
	}
	applyMsgChain(t, &m, open())
	for i := 0; i < 6 && m.automation.pipelineRunning; i++ {
		if m.automation.pipelineCh == nil {
			break
		}
		applyMsgChain(t, &m, waitAutoPipelineEventCmd(m.automation.pipelineCh)())
	}
	if len(resolvedMachines) != 1 || resolvedMachines[0] != "Fawn" {
		t.Fatalf("expected ipResolver to be called for Fawn despite cached IP, got %v", resolvedMachines)
	}
	if m.automation.enumInputActive {
		t.Fatal("auto-start failure must NOT trap keyboard focus in enumInputActive")
	}
	// [Esc] must immediately return to the machine list instead of being swallowed by a textinput.
	after, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = after.(Model)
	if m.screen != viewLabsMachines {
		t.Fatalf("expected Esc to return to viewLabsMachines cleanly, screen=%d", m.screen)
	}
}

func TestLabsMachinesAndWriteupsUppercaseKeysAndValidatingSudoEsc(t *testing.T) {
	m := newModel(config.Defaults(), false, false)
	m.labsMachines = []labs.Machine{
		{ID: 394, Name: "Meow", OS: "Linux", Difficulty: "Very Easy", IsStartingPoint: true, Retired: true},
	}
	m.rebuildLabsMachines()
	m.rebuildWriteupsList()

	m.screen = viewLabsMachines
	after, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'D'}})
	m = after.(Model)
	if m.labsDiff != "Very Easy" {
		t.Fatalf("uppercase 'D' failed to cycle difficulty filter, got %q", m.labsDiff)
	}
	after, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'S'}})
	m = after.(Model)
	if m.labsOS != "Linux" {
		t.Fatalf("uppercase 'S' failed to cycle OS filter, got %q", m.labsOS)
	}
	after, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'Q'}})
	m = after.(Model)
	if m.screen != viewHome {
		t.Fatalf("uppercase 'Q' should exit to viewHome, screen=%d", m.screen)
	}

	m.screen = viewLabsAutomation
	m.automation.sudoIntent = "auto"
	m.automation.validatingSudo = true
	after, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = after.(Model)
	if m.automation.validatingSudo || m.automation.sudoIntent != "" {
		t.Fatal("Esc during validatingSudo must cancel sudo wait cleanly")
	}
}

func TestJumpToAcademyModulesReturnsWithEsc(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	m := newModel(config.Defaults(), false, true)
	m.autoStartPipeline = false
	m.syncedOnce = true
	m.allModules = []academy.Module{
		{ID: 19, Name: "Network Enumeration with Nmap", Slug: "network-enumeration-with-nmap", Area: "Offensive"},
		{ID: 112, Name: "Footprinting", Slug: "footprinting", Area: "Offensive"},
	}
	fawn := labs.Machine{ID: 393, Name: "Fawn", IsStartingPoint: true, Retired: true}

	// 1. From [AUTOMATIZACIÓN] (Fawn) -> [m] -> [Esc] returns to Fawn's automation panel.
	m.screen = viewLabsMachines
	m.labsFiltered = []labs.Machine{fawn}
	after, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = after.(Model)
	if m.screen != viewLabsAutomation {
		t.Fatalf("expected viewLabsAutomation, got %d", m.screen)
	}
	after, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'m'}})
	m = after.(Model)
	if m.screen != viewBrowser || m.returnScreen != viewLabsAutomation {
		t.Fatalf("expected viewBrowser with returnScreen=viewLabsAutomation, got screen=%d return=%d", m.screen, m.returnScreen)
	}
	after, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = after.(Model)
	if m.screen != viewLabsAutomation || m.automation.machine.Name != "Fawn" {
		t.Fatalf("Esc from Academy must return to Fawn automation panel, got screen=%d machine=%q", m.screen, m.automation.machine.Name)
	}

	// 2. From [1] Maquinas -> [m] -> [Esc] returns to [1] Maquinas.
	m.screen = viewLabsMachines
	after, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'m'}})
	m = after.(Model)
	if m.screen != viewBrowser || m.returnScreen != viewLabsMachines {
		t.Fatalf("expected viewBrowser with returnScreen=viewLabsMachines, got screen=%d return=%d", m.screen, m.returnScreen)
	}
	after, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = after.(Model)
	if m.screen != viewLabsMachines {
		t.Fatalf("Esc from Academy must return to viewLabsMachines, got screen=%d", m.screen)
	}

	// 3. Normal Academy flow from [Home] -> [2] -> [Esc] returns to [Home].
	m.screen = viewHome
	after, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
	m = after.(Model)
	if m.screen != viewBrowser || m.returnScreen != viewHome {
		t.Fatalf("expected viewBrowser with returnScreen=viewHome, got screen=%d return=%d", m.screen, m.returnScreen)
	}
	after, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = after.(Model)
	if m.screen != viewHome {
		t.Fatalf("Esc from normal Academy view must return to viewHome, got screen=%d", m.screen)
	}
}

func TestStartEnumerationClearsOldIPAndAppliesLivePartial(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	m := newModel(config.Defaults(), false, true)
	m.hostEnv = func() labs.HostEnv {
		return labs.HostEnv{GOOS: "linux", DistroID: "kali", PrettyName: "Kali GNU/Linux Rolling", IsKali: true}
	}
	m.screen = viewLabsAutomation
	m.automation.dir = filepath.Join(home, "runtime", "dancing")
	m.automation.machine = labs.Machine{ID: 395, Name: "Dancing", IP: "10.129.169.147"}
	m.automation.loaded = true
	// Simulate stale services left over in memory from Meow's old IP (10.129.169.17).
	m.automation.report = labs.Enumeration{
		Services: []labs.ObservedService{
			{Address: netip.MustParseAddr("10.129.169.17"), Protocol: "tcp", Port: 23, Name: "telnet"},
		},
	}

	m.enumRunner = func(ctx context.Context, opts labs.EnumRunOptions) labs.EnumRunResult {
		return labs.EnumRunResult{IP: opts.TargetIP}
	}

	cmd := m.startEnumerationCmd("10.129.169.147")
	if cmd == nil {
		t.Fatal("expected enumeration cmd to start")
	}
	if len(m.automation.report.Services) != 0 {
		t.Fatalf("expected stale services from 10.129.169.17 to be cleared immediately, got %+v", m.automation.report.Services)
	}

	// Simulate OnPartial arriving right after Phase 1 before Phase 2 finishes.
	partial := labs.Enumeration{
		Services: []labs.ObservedService{
			{Address: netip.MustParseAddr("10.129.169.147"), Protocol: "tcp", Port: 445, Name: "microsoft-ds"},
		},
	}
	applyMsgChain(t, &m, enumEventMsg{
		dir:     m.automation.dir,
		token:   m.automation.enumToken,
		phase:   "Puertos detectados · identificando versiones...",
		partial: &partial,
	})
	if len(m.automation.report.Services) != 1 || m.automation.report.Services[0].Port != 445 {
		t.Fatalf("expected live partial port 445 to appear immediately, got %+v", m.automation.report.Services)
	}
}
