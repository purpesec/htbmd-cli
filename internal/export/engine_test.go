package export

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/markdown"
)

func TestMixedBatch(t *testing.T) {
	batch := NewBatch([]academy.ModuleRef{{ID: "01"}, {ID: "1"}, {ID: "2"}, {ID: "3"}, {ID: "4"}}, 20)
	if batch.Total() != 4 || batch.Workers() != 4 {
		t.Fatal("incorrect batch size")
	}
	dir := t.TempDir()
	md := markdown.PrependFrontmatter("content", markdown.FrontmatterMeta{ModuleID: "1", URL: academy.BaseURL + "/app/module/1"})
	if err := os.WriteFile(filepath.Join(dir, "course.md"), []byte(md), 0600); err != nil {
		t.Fatal(err)
	}
	download := func(ctx context.Context, ref academy.ModuleRef, opts academy.ExportOptions) (academy.ExportResult, error) {
		opts.OnStage(ref.ID, "meta")
		switch ref.ID {
		case "1":
			return academy.ExportResult{AutoUnlocked: true}, nil
		case "2":
			return academy.ExportResult{SkippedExists: true}, nil
		case "3":
			return academy.ExportResult{}, &academy.ErrModuleLockedPaid{ModuleID: ref.ID, Cubes: 50}
		default:
			return academy.ExportResult{}, errors.New("unavailable")
		}
	}
	var done, stages int
	kinds := map[string]Kind{}
	s, err := batch.run(t.Context(), academy.ExportOptions{OutputRoot: dir}, download, func(ev Event) {
		if ev.Kind == Stage {
			stages++
			return
		}
		done++
		kinds[ev.Result.ModuleID] = ev.Kind
		if ev.Progress.Done != done {
			t.Errorf("out of order event %v", ev)
		}
	})
	if err != nil || s.IndexErr != nil || s.IndexPath == "" || s.Progress != (Progress{Done: 4, Exported: 1, Unlocked: 1, Paid: 1, Failed: 1, Existing: 1}) {
		t.Fatalf("unexpected summary %+v err=%v", s, err)
	}
	if stages != 4 || done != 4 || kinds["1"] != Exported || kinds["2"] != Existing || kinds["3"] != Paid || kinds["4"] != Failed {
		t.Fatalf("unexpected events %v", kinds)
	}
}

func TestRejectedSessionStopsQueue(t *testing.T) {
	batch := NewBatch([]academy.ModuleRef{{ID: "1"}, {ID: "2"}}, 0)
	s, err := batch.run(t.Context(), academy.ExportOptions{}, func(context.Context, academy.ModuleRef, academy.ExportOptions) (academy.ExportResult, error) {
		return academy.ExportResult{}, fmt.Errorf("fetch: %w", academy.ErrUnauthorized)
	}, nil)
	if !errors.Is(err, academy.ErrUnauthorized) || s.Done != 1 || s.Failed != 1 {
		t.Fatalf("unexpected %+v, err=%v", s, err)
	}
}

func TestCancelInFlightRequests(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 2 {
			cancel()
		}
		select {
		case <-r.Context().Done():
		case <-time.After(6 * time.Second):
			t.Error("HTTP request not cancelled")
		}
	}))
	defer srv.Close()
	client := srv.Client()
	client.Transport = rewriteTransport{base: client.Transport, host: srv.Listener.Addr().String()}
	batch := NewBatch([]academy.ModuleRef{{ID: "1"}, {ID: "2"}, {ID: "3"}}, 2)
	s, err := batch.Run(ctx, client, academy.ExportOptions{}, nil)
	if !errors.Is(err, context.Canceled) || requests.Load() != 2 || s.Done != 2 {
		t.Fatalf("requests=%d summary=%+v err=%v", requests.Load(), s, err)
	}
}

type rewriteTransport struct {
	base http.RoundTripper
	host string
}

func (rt rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	local := req.Clone(req.Context())
	local.URL.Scheme, local.URL.Host = "http", rt.host
	return rt.base.RoundTrip(local)
}

func TestPathPlan(t *testing.T) {
	price := 100
	plan := PlanPath(academy.PathSummary{ModuleIDs: []int{3, 1, 2}}, []academy.Module{
		{ID: 1, State: "locked", CostCubes: &price},
		{ID: 2, Slug: "example", Unlocked: true},
	})
	if plan.Skipped != 1 || len(plan.Refs) != 2 || plan.Refs[0].ID != "3" || plan.Refs[1].Slug != "example" {
		t.Fatalf("unexpected plan: %+v", plan)
	}
}
