package markdown

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
