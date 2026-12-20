package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunOfflineDiagnostics(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	for _, tc := range []struct {
		name               string
		args               []string
		code               int
		stdout, diagnostic string
	}{
		{"version", []string{"-version"}, 0, "htbmd fixture\n", ""},
		{"invalid scope", []string{"-progress", "invalid"}, 2, "", "-progress must be"},
		{"missing credentials", []string{"-progress", "all", "-json"}, 1, "{}\n", "HTB_COOKIES"},
		{"missing token", []string{"-progress", "labs", "-json"}, 1, "{}\n", "HTB_LABS_TOKEN"},
		{"missing session", []string{"-batch", "1,2"}, 1, "", "HTB_COOKIES"},
		{"invalid cookie", []string{"-m", "1", "-c", "htb_academy_session="}, 1, "", "Error parsing HTB session"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			oldOut, oldErr := os.Stdout, os.Stderr
			defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()
			capture := func(name string) *os.File {
				f, err := os.Create(filepath.Join(t.TempDir(), name))
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { f.Close() })
				return f
			}
			os.Stdout, os.Stderr = capture("stdout"), capture("stderr")
			code := Run(tc.args, "fixture")
			out, err := os.ReadFile(os.Stdout.Name())
			if err != nil {
				t.Fatal(err)
			}
			diag, err := os.ReadFile(os.Stderr.Name())
			if err != nil {
				t.Fatal(err)
			}
			if code != tc.code || string(out) != tc.stdout || !strings.Contains(string(diag), tc.diagnostic) {
				t.Fatalf("exit=%d stdout=%q stderr=%q", code, out, diag)
			}
		})
	}
}
