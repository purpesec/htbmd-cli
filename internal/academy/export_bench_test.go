package academy

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// Exercise the real HTTP, Markdown and atomic output paths without external
// services. A single image-heavy section stresses repeated string replacements.
func BenchmarkExportEmbedded(b *testing.B) {
	const images = 24
	payload := make([]byte, 128<<10)
	copy(payload, "\x89PNG\r\n\x1a\n")
	var body strings.Builder
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	for i := range images {
		if i%2 == 0 {
			fmt.Fprintf(&body, "![diagram](%s/images/%d.png)\n", srv.URL, i)
		} else {
			fmt.Fprintf(&body, "<img src=\"%s/images/%d.png\" alt=\"diagram\">\n", srv.URL, i)
		}
	}
	content, err := json.Marshal(body.String())
	if err != nil {
		b.Fatal(err)
	}
	mux.HandleFunc("/images/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
		_, _ = w.Write(payload)
	})
	mux.HandleFunc("/api/v2/modules/1", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":{"id":1,"name":"Example","state":"unlocked"}}`)
	})
	mux.HandleFunc("/api/v3/modules/1/sections", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[{"sections":[{"id":2}]}]}`)
	})
	mux.HandleFunc("/api/v2/modules/1/sections/2", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"data":{"content":%s}}`, content)
	})
	opts := ExportOptions{OutputRoot: b.TempDir(), LocalImages: true, EmbedImages: true}
	var result ExportResult
	b.ReportAllocs()
	b.SetBytes(images * int64(len(payload)))
	for b.Loop() {
		result, err = ExportModuleWithBase(srv.Client(), srv.URL, ModuleRef{ID: "1"}, opts)
		if err != nil {
			b.Fatal(err)
		}
	}
	if f, err := os.Stat(result.EmbeddedPath); err != nil || f.Size() < images*int64(len(payload))*4/3 {
		b.Fatalf("incomplete embedded document: %v, %v", f, err)
	}
}
