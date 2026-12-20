package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/purpesec/htbmd-cli/internal/academy"
)

type batchTransport struct{ calls atomic.Int32 }

func (b *batchTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Path != "/api/v2/modules/1" {
		return nil, fmt.Errorf("unexpected request: %s", req.URL.Path)
	}
	b.calls.Add(1)
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader(`{"data":{"id":1,"name":"One","state":"locked","cubes_to_unlock":10}}`)),
	}, nil
}

func TestBatchResolutionFailures(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	transport := &batchTransport{}
	client := &http.Client{Transport: transport}
	opts := academy.ExportOptions{OutputRoot: t.TempDir()}
	input := filepath.Join(t.TempDir(), "batch.txt")
	if err := os.WriteFile(input, []byte("1\n"+strings.Repeat("2", 70000)), 0600); err != nil {
		t.Fatal(err)
	}
	if code := runBatchCLI(client, client, "", input, opts, 2); code != 1 || transport.calls.Load() != 0 {
		t.Fatalf("started an unreadable batch: code=%d calls=%d", code, transport.calls.Load())
	}
	const batch = "01,1,https://academy.hackthebox.com/app/module/1,https://example.org/invalid"
	if code := runBatchCLI(client, client, batch, "", opts, 2); code != 1 || transport.calls.Load() != 1 {
		t.Fatalf("expected nonzero status and one unique request: code=%d calls=%d", code, transport.calls.Load())
	}
}
