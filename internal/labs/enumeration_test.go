package labs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleReport = `<?xml version="1.0"?>
<nmaprun><host>
 <address addr="192.0.2.10" addrtype="ipv4"/>
 <address addr="2001:db8::10" addrtype="ipv6"/>
 <ports>
  <port protocol="tcp" portid="8080"><state state="open"/><service name="http" product="Example" version="1.0"/></port>
  <port protocol="udp" portid="53"><state state="open|filtered"/></port>
 </ports>
</host></nmaprun>`

func writeFixture(t *testing.T, dir, relPath, content string) {
	t.Helper()
	file := filepath.Join(dir, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLocalEnumerationAndMarkdown(t *testing.T) {
	mc := Machine{Name: "Example"}
	ws, err := CreateMachineWorkspace(nil, t.TempDir(), mc)
	if err != nil {
		t.Fatal(err)
	}
	template, err := os.ReadFile(ws.WriteupMD)
	if err != nil || !strings.Contains(string(template), "("+EnumerationFile+")") {
		t.Fatalf("new writeup lacks the report link: %v", err)
	}
	writeFixture(t, ws.Dir, "writeup.md", "My existing notes")
	writeFixture(t, ws.Dir, "nmap/first report.xml", sampleReport)
	writeFixture(t, ws.Dir, "results/test/scans/tcp8080/report.xml", sampleReport)
	writeFixture(t, ws.Dir, "scans/incomplete.xml", "<nmaprun><host>")
	writeFixture(t, ws.Dir, "scans/extra.txt", "evidence")
	writeFixture(t, ws.Dir, "loot/not-a-report.xml", sampleReport)
	result, err := ReadEnumeration(ws.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Services) != 2 || len(result.Services[0].Sources) != 2 ||
		result.Services[0].Port != 8080 || result.Services[0].Version != "Example 1.0" {
		t.Fatalf("incorrect services: %+v", result.Services)
	}
	if len(result.Evidence) != 4 || len(result.Warnings) != 1 || !strings.Contains(result.Warnings[0], "incomplete.xml") {
		t.Fatalf("incorrect evidence or warnings: %+v", result)
	}
	report := filepath.Join(ws.Dir, EnumerationFile)
	for i := 0; i < 2; i++ {
		if err := WriteEnumeration(ws.Dir, mc.Name, result); err != nil {
			t.Fatal(err)
		}
	}
	body, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(body), "| 192.0.2.10 | 8080/tcp |") != 1 ||
		!strings.Contains(string(body), "(<scans/extra.txt>)") ||
		strings.Contains(string(body), "first%20report.xml") {
		t.Fatalf("invalid report: %s", body)
	}
	notes, err := os.ReadFile(ws.WriteupMD)
	if err != nil || string(notes) != "My existing notes" {
		t.Fatalf("writeup changed: %v", err)
	}

	writeFixture(t, ws.Dir, EnumerationFile, "Manually written enumeration")
	if err := WriteEnumeration(ws.Dir, mc.Name, result); err == nil {
		t.Fatal("expected existing report to be preserved")
	}
	body, err = os.ReadFile(report)
	if err != nil || string(body) != "Manually written enumeration" {
		t.Fatal("manual report changed")
	}
}
