// Package export coordinates Academy exports independently of the user interface.
package export

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/purpesec/htbmd-cli/internal/academy"
	"github.com/purpesec/htbmd-cli/internal/config"
	"github.com/purpesec/htbmd-cli/internal/markdown"
)

type Kind uint8

const (
	Stage Kind = iota
	Exported
	Existing
	Paid
	Failed
)

// A terminal event includes the progress snapshot after that module.
type Event struct {
	Kind     Kind
	Stage    string
	Result   academy.ExportResult
	Cubes    int
	Err      error
	Duration time.Duration
	Progress Progress
}

type Progress struct {
	Done, Exported, Unlocked, Existing, Paid, Failed int
}

type Summary struct {
	Progress
	IndexPath string
	IndexErr  error
}

type Batch struct {
	targets []academy.ModuleRef
	workers int
}

func NewBatch(refs []academy.ModuleRef, workers int) Batch {
	targets := academy.UniqueRefs(refs)
	return Batch{targets: targets, workers: min(len(targets), 8, max(1, workers))}
}

func (b Batch) Total() int   { return len(b.targets) }
func (b Batch) Workers() int { return b.workers }

func Options(s config.Settings) academy.ExportOptions {
	return academy.ExportOptions{
		Lang: s.Lang, LocalImages: s.LocalImages, EmbedImages: s.EmbedImages,
		GeneratePDF: s.GeneratePDF, AutoUnlock: s.AutoUnlock,
		SkipExisting: !s.RefreshExisting, OutputRoot: s.OutputDir, OrganizeByArea: !s.FlatOutput,
	}
}

// Run serializes callbacks even when modules are processed concurrently.
// Individual failures are counted; cancellation or a rejected session stops the queue.
func (b Batch) Run(ctx context.Context, client *http.Client, opts academy.ExportOptions, emit func(Event)) (Summary, error) {
	return b.run(ctx, opts, func(ctx context.Context, ref academy.ModuleRef, opts academy.ExportOptions) (academy.ExportResult, error) {
		return academy.ExportModuleContext(ctx, client, ref, opts)
	}, emit)
}

type exportFunc func(context.Context, academy.ModuleRef, academy.ExportOptions) (academy.ExportResult, error)

func (b Batch) run(parent context.Context, opts academy.ExportOptions, download exportFunc, emit func(Event)) (Summary, error) {
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	var summary Summary
	var mu sync.Mutex
	report := func(ev Event) {
		mu.Lock()
		defer mu.Unlock()
		if ev.Kind != Stage {
			summary.Done++
		}
		switch ev.Kind {
		case Exported:
			summary.Exported++
			if ev.Result.AutoUnlocked {
				summary.Unlocked++
			}
		case Paid:
			summary.Paid++
		case Existing:
			summary.Existing++
		case Failed:
			summary.Failed++
		}
		ev.Progress = summary.Progress
		if emit != nil {
			emit(ev)
		}
	}
	opts.OnStage = func(id, stage string) {
		report(Event{Kind: Stage, Stage: stage, Result: academy.ExportResult{ModuleID: id}})
	}
	jobs := make(chan academy.ModuleRef)
	var wg sync.WaitGroup
	for range b.workers {
		wg.Go(func() {
			for ref := range jobs {
				if ctx.Err() != nil {
					return
				}
				start := time.Now()
				res, err := download(ctx, ref, opts)
				res.ModuleID = ref.ID
				ev := Event{Kind: Exported, Result: res, Duration: time.Since(start)}
				var paid *academy.ErrModuleLockedPaid
				switch {
				case errors.As(err, &paid):
					ev.Kind, ev.Cubes = Paid, paid.Cubes
					ev.Result.Title, ev.Result.Area = paid.ModuleName, ref.Area
				case err != nil:
					ev.Kind, ev.Err = Failed, err
					if errors.Is(err, academy.ErrUnauthorized) {
						cancel(academy.ErrUnauthorized)
					}
				case res.SkippedExists:
					ev.Kind = Existing
				}
				report(ev)
			}
		})
	}
dispatch:
	for _, ref := range b.targets {
		select {
		case jobs <- ref:
		case <-ctx.Done():
			break dispatch
		}
	}
	close(jobs)
	wg.Wait()
	if summary.Exported > 0 && parent.Err() == nil {
		summary.IndexPath, summary.IndexErr = markdown.RebuildVaultIndex(opts.OutputRoot)
	}
	return summary, context.Cause(ctx)
}
