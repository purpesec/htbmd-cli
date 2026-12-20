package markdown

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestMixedImageOrderAndDeduplication(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, r.URL.Path)
	}))
	defer srv.Close()
	fence := "```md\n![example](" + srv.URL + "/skip.png)\n```"
	sections := []string{
		`<img src="` + srv.URL + `/a.png" alt="Á"> ![B](` + srv.URL + `/b.jpg)` + "\n" + fence,
		"![C](" + srv.URL + "/a.png)",
	}
	dir := t.TempDir()
	local, embedded, err := ProcessImagesForVariants(sections, "8", dir, true, true)
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Fatalf("expected exactly one fetch per image; got %d", calls.Load())
	}
	if local[0] != "![Á](images/module-8-002.png) ![B](images/module-8-001.jpg)\n"+fence ||
		local[1] != "![C](images/module-8-002.png)" {
		t.Fatalf("changed file numbering or order: %q", local)
	}
	a := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("/a.png"))
	b := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString([]byte("/b.jpg"))
	if embedded[0] != "![Á]("+a+") ![B]("+b+")\n"+fence || embedded[1] != "![C]("+a+")" {
		t.Fatalf("invalid embedded images: %q", embedded)
	}
}

func TestDocumentFragmentsAndPDFSource(t *testing.T) {
	header := PrependFrontmatter("", FrontmatterMeta{Title: "Example", ModuleID: "8"})
	large := strings.Repeat("ab", 100000)
	sections := []string{"  ```shell-session  \n[!bash!]$ example\n  ``` ", large, "end"}
	want := "```shell\nexample\n```\n\n\n" + large + "\n\n\nend\n\n\n"
	path := filepath.Join(t.TempDir(), "module.md")
	for _, pdf := range []bool{true, false} {
		source, err := WriteDocument(path, header, sections, pdf)
		if err != nil {
			t.Fatal(err)
		}
		if (pdf && source != want) || (!pdf && source != "") {
			t.Fatalf("unexpected PDF source for pdf=%t", pdf)
		}
		data, err := os.ReadFile(path)
		if err != nil || string(data) != header+want || StripFrontmatter(string(data)) != want {
			t.Fatalf("incorrect document header, fences or section boundaries: %v", err)
		}
	}
}

func TestScanLocalDownloadsIgnoresEmptyAndUnrelatedFiles(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "General", "example")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"a.md": "", "a.pdf": "", "b.MD": "second", "b-embedded.md": "image", "other.txt": "x",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	got := ScanLocalDownloads(root)["example"]
	if !got.MD || !got.Embedded || got.PDF {
		t.Fatalf("unexpected local formats: %+v", got)
	}
}
