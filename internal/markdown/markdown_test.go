package markdown

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPDFEngineFailureKeepsPreviousFile(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("isolated Linux PATH")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("HTB_BROWSER", "")
	path := filepath.Join(dir, "module.pdf")
	if err := os.WriteFile(path, []byte("previous"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "weasyprint"), []byte("#!/bin/sh\necho partial > \"$2\"\necho example-failure >&2\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	_, err := ConvertToPDF("test", "test", dir, path)
	if err == nil || errors.Is(err, ErrNoPDFEngine) || !strings.Contains(err.Error(), "example-failure") {
		t.Fatalf("lost engine error: %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "previous" {
		t.Fatal("replaced a valid PDF after renderer failure")
	}
}

func TestUnavailableImageIsReported(t *testing.T) {
	s := httptest.NewServer(http.NotFoundHandler())
	defer s.Close()
	if _, _, err := ProcessImagesForVariants([]string{"![img](" + s.URL + "/missing.png)"}, "1", t.TempDir(), true, true); err == nil {
		t.Fatal("missing image reported as embedded")
	}
}

func TestInlineCodeInsideLink(t *testing.T) {
	if got := ToHTML("[`value`](https://example.org)"); !strings.Contains(got, "<code>value</code>") || strings.ContainsRune(got, 0) {
		t.Fatalf("unexpected HTML %q", got)
	}
}

func TestHTMLUnderlinesAndThematicBreaks(t *testing.T) {
	md := "Título\r\n======\r\n\r\nSección `A`\r\n-----\r\n\r\nTexto\r\n\r\n-----\r\n- - -\r\n****\r\n_\t_ _"
	want := "<h1>Título</h1>\n<h2>Sección <code>A</code></h2>\n<p>Texto</p>\n" + strings.Repeat("<hr>\n", 4)
	if got := ToHTML(md); got != want {
		t.Fatalf("unexpected heading or rule:\n%s", got)
	}
}

func TestHTMLKeepsLiteralDashes(t *testing.T) {
	md := "```text\nSalida\n-----\n```\n\n`-----` y ----- en texto\n\n- elemento\n\n--\n\n-*-"
	want := "<pre><code class=\"language-text\">Salida\n-----</code></pre>\n" +
		"<p><code>-----</code> y ----- en texto</p>\n<ul>\n<li>elemento</li>\n</ul>\n<p>--</p>\n<p>-*-</p>\n"
	if got := ToHTML(md); got != want {
		t.Fatalf("literal dashes were changed:\n%s", got)
	}
}

func TestSafeImageExtensionAndFencedProtection(t *testing.T) {
	if ext := SafeImageExtension("https://cdn.example/img.png?token=abc#frag"); ext != ".png" {
		t.Fatalf("got ext %q, want .png", ext)
	}
	if ext := SafeImageExtension("https://cdn.example/img.exe?x=1"); ext != "" {
		t.Fatalf("got unexpected ext %q", ext)
	}

	md := "```md\n![example](/relative/in-code.png)\n```\n![real](/content/ok.png)\n![storage](/storage/modules/143/kerb.png)"
	got := FixRelativeImageURLs(md)
	if !strings.Contains(got, "![example](/relative/in-code.png)") {
		t.Fatalf("fenced code block was modified: %s", got)
	}
	if !strings.Contains(got, "![real]("+CDNBase+"/content/ok.png)") {
		t.Fatalf("real image outside fence was not updated: %s", got)
	}
	if !strings.Contains(got, "![storage]("+CDNBase+"/content/modules/143/kerb.png)") {
		t.Fatalf("storage image was not mapped to CDN /content/: %s", got)
	}
}

func TestVariantsAndHTMLRender(t *testing.T) {
	pngBytes := []byte("\x89PNG\r\n\x1a\nfake-png-payload")
	imgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(pngBytes)
	}))
	defer imgSrv.Close()

	tmpDir := t.TempDir()
	sections := []string{"# Título\n\n![diagram](" + imgSrv.URL + "/pic.png?v=1)\n\n| A | B |\n|---|---|\n| 1 | `ok` |"}
	localSecs, embedSecs, err := ProcessImagesForVariants(sections, "290", tmpDir, true, true)
	if err != nil {
		t.Fatalf("ProcessImagesForVariants failed: %v", err)
	}
	if !strings.Contains(localSecs[0], "![diagram](images/module-290-001.png)") {
		t.Fatalf("local variant missing relative image path: %s", localSecs[0])
	}
	if !strings.Contains(embedSecs[0], "![diagram](data:image/png;base64,") {
		t.Fatalf("embedded variant missing base64 data URI: %s", embedSecs[0])
	}
	if _, err := os.Stat(filepath.Join(tmpDir, "images", "module-290-001.png")); err != nil {
		t.Fatalf("local image file not written: %v", err)
	}

	rendered := ToHTML(embedSecs[0])
	for _, want := range []string{"<h1>Título</h1>", `<img src="data:image/png;base64,`, "<table>", "<code>ok</code>"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("ToHTML missing %q in:\n%s", want, rendered)
		}
	}
}
