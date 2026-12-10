package labs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type recordedCall struct {
	name string
	args []string
	env  []string
	dir  string
}

type fakeExec struct {
	calls   []recordedCall
	respond func(name string, args []string) (string, error)
}

func (f *fakeExec) run(_ context.Context, name string, args []string, env []string, dir string) (string, error) {
	f.calls = append(f.calls, recordedCall{name: name, args: args, env: env, dir: dir})
	if f.respond != nil {
		return f.respond(name, args)
	}
	return "", nil
}

func (f *fakeExec) anyArgs(sub string) bool {
	for _, c := range f.calls {
		if strings.Contains(strings.Join(c.args, " "), sub) {
			return true
		}
	}
	return false
}

func plantFullXML(t *testing.T, scansDir string) {
	t.Helper()
	xmlDir := filepath.Join(scansDir, "xml")
	if err := os.MkdirAll(xmlDir, 0o755); err != nil {
		t.Fatal(err)
	}
	xml := `<nmaprun><host><address addrtype="ipv4" addr="10.0.0.7"/><ports>` +
		`<port protocol="tcp" portid="80"><state state="open"/><service name="http"/></port>` +
		`<port protocol="tcp" portid="443"><state state="open"/><service name="https"/></port>` +
		`</ports></host></nmaprun>`
	if err := os.WriteFile(filepath.Join(xmlDir, "02-full-tcp.xml"), []byte(xml), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestValidateTargetIP(t *testing.T) {
	for _, ip := range []string{"10.129.1.1", " 10.10.14.5 ", "2001:db8::1"} {
		if err := ValidateTargetIP(ip); err != nil {
			t.Fatalf("ValidateTargetIP(%q) = %v", ip, err)
		}
	}
	for _, ip := range []string{"", "no-es-ip", "10.129.1", "http://10.1.1.1"} {
		if err := ValidateTargetIP(ip); err == nil {
			t.Fatalf("ValidateTargetIP(%q) should fail", ip)
		}
	}
}

func TestRunEnumerationNativeKaliNmapPipeline(t *testing.T) {
	ws := t.TempDir()
	scans := filepath.Join(ws, "nmap")
	plantFullXML(t, scans)
	fe := &fakeExec{}
	partialCalls := 0
	res := RunEnumeration(context.Background(), EnumRunOptions{
		WorkspaceDir: ws,
		TargetIP:     "10.0.0.7",
		Host:         kaliHost,
		IsRoot:       func() bool { return false },
		OnPartial:    func() { partialCalls++ },
		LookPath: func(name string) (string, error) {
			if name == "nmap" {
				return "/usr/bin/nmap", nil
			}
			return "", errors.New("nf")
		},
		Exec: fe.run,
	})
	if res.Err != nil {
		t.Fatalf("pipeline failed: %v", res.Err)
	}
	if res.Env != "Kali Linux (nmap)" {
		t.Fatalf("expected Kali Linux (nmap), got %q", res.Env)
	}
	if partialCalls != 1 {
		t.Fatalf("expected OnPartial to fire once after Phase 1, got %d", partialCalls)
	}
	if len(fe.calls) != 2 {
		t.Fatalf("expected fast 2-phase nmap pipeline (2 calls), got %d: %+v", len(fe.calls), fe.calls)
	}
	for _, want := range []string{"-p- --open --min-rate 5000 --max-retries 1 -T4", "xml/02-full-tcp.xml", "-p 80,443", "02-services-tcp.nmap", "xml/02-services-tcp.xml"} {
		if !fe.anyArgs(want) {
			t.Fatalf("missing flag/output %q in calls: %+v", want, fe.calls)
		}
	}
	for _, c := range fe.calls {
		if c.dir != scans {
			t.Fatalf("nmap ran in wrong dir: %q", c.dir)
		}
	}
	if len(res.Commands) != 2 {
		t.Fatalf("expected 2 logged commands, got %v", res.Commands)
	}
	body, err := os.ReadFile(filepath.Join(scans, EnumCommandsLog))
	if err != nil || !strings.Contains(string(body), "02-full-tcp.xml") {
		t.Fatalf("commands log incomplete: %v %s", err, body)
	}
}

func TestRunEnumerationRejectsNonKali(t *testing.T) {
	for _, host := range []HostEnv{
		{GOOS: "windows", PrettyName: "Windows", IsKali: false},
		{GOOS: "linux", DistroID: "ubuntu", PrettyName: "Ubuntu 24.04 LTS", IsKali: false},
		{GOOS: "darwin", PrettyName: "macOS", IsKali: false},
	} {
		ws := t.TempDir()
		fe := &fakeExec{}
		res := RunEnumeration(context.Background(), EnumRunOptions{
			WorkspaceDir: ws,
			TargetIP:     "10.0.0.7",
			Host:         func() HostEnv { return host },
			LookPath:     func(string) (string, error) { return "/usr/bin/nmap", nil },
			Exec:         fe.run,
		})
		if !errors.Is(res.Err, ErrKaliRequired) {
			t.Fatalf("expected ErrKaliRequired on %s, got %v", host.PrettyName, res.Err)
		}
		if len(fe.calls) != 0 {
			t.Fatalf("non-Kali host %s should never invoke commands: %+v", host.PrettyName, fe.calls)
		}
		if _, err := os.Stat(filepath.Join(ws, "nmap")); !os.IsNotExist(err) {
			t.Fatalf("non-Kali host %s should not create nmap dir", host.PrettyName)
		}
	}
}

func TestRunEnumerationCancelled(t *testing.T) {
	ws := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	fe := &fakeExec{}
	res := RunEnumeration(ctx, EnumRunOptions{
		WorkspaceDir: ws,
		TargetIP:     "10.0.0.7",
		Host:         kaliHost,
		Exec:         fe.run,
	})
	if !res.Cancelled {
		t.Fatal("expected cancelled result")
	}
	if len(fe.calls) != 0 {
		t.Fatalf("no commands should run when cancelled: %+v", fe.calls)
	}
}

func TestRunEnumerationNoToolsOnKali(t *testing.T) {
	ws := t.TempDir()
	res := RunEnumeration(context.Background(), EnumRunOptions{
		WorkspaceDir: ws,
		TargetIP:     "10.0.0.7",
		Host:         kaliHost,
		LookPath:     func(string) (string, error) { return "", errors.New("nf") },
		Exec:         (&fakeExec{}).run,
	})
	if !errors.Is(res.Err, errNoTools) {
		t.Fatalf("expected errNoTools, got %v", res.Err)
	}
}

func TestHasEnumerationResultsRequiresMatchingIPAndCleansStaleServices(t *testing.T) {
	ws := t.TempDir()
	scans := filepath.Join(ws, "nmap")
	xmlDir := filepath.Join(scans, "xml")
	svcDir := filepath.Join(scans, "services")
	if err := os.MkdirAll(xmlDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(svcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fullXML := `<nmaprun><host><address addrtype="ipv4" addr="10.129.55.12"/></host></nmaprun>`
	if err := os.WriteFile(filepath.Join(xmlDir, "02-full-tcp.xml"), []byte(fullXML), 0o600); err != nil {
		t.Fatal(err)
	}
	if !HasEnumerationResults(ws, "10.129.55.12") {
		t.Fatal("expected HasEnumerationResults true for matching IP 10.129.55.12")
	}
	if HasEnumerationResults(ws, "10.129.169.17") {
		t.Fatal("expected HasEnumerationResults false when XML belongs to a different IP")
	}

	// Verify stale XMLs from a different IP (e.g. 10.129.169.17) and stale services are removed
	// while matching XMLs (10.129.55.12) remain intact.
	if err := os.WriteFile(filepath.Join(svcDir, "23-telnet.nmap"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(xmlDir, "01-quick-tcp.xml"), []byte(`<nmaprun><host><address addr="10.129.169.17" addrtype="ipv4"/></host></nmaprun>`), 0o600); err != nil {
		t.Fatal(err)
	}
	cleanStaleScanFiles(scans, "10.129.55.12")
	if _, err := os.Stat(filepath.Join(svcDir, "23-telnet.nmap")); !os.IsNotExist(err) {
		t.Fatal("expected stale services/23-telnet.nmap to be removed")
	}
	if _, err := os.Stat(filepath.Join(xmlDir, "01-quick-tcp.xml")); !os.IsNotExist(err) {
		t.Fatal("expected old-IP xml/01-quick-tcp.xml to be removed")
	}
	if _, err := os.Stat(filepath.Join(xmlDir, "02-full-tcp.xml")); err != nil {
		t.Fatal("expected matching-IP 02-full-tcp.xml to remain intact")
	}
}
