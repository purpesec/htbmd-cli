package parallel

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
)

func TestBoundedWorkAndFailureCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fail := errors.New("failed request")
		release := make(chan struct{})
		done := make(chan error, 1)
		var started, stopped atomic.Int32
		go func() {
			done <- For(t.Context(), 10000, 4, func(ctx context.Context, i int) error {
				started.Add(1)
				defer stopped.Add(1)
				if i == 0 {
					<-release
					return fail
				}
				<-ctx.Done()
				return ctx.Err()
			})
		}()
		synctest.Wait()
		if n := started.Load(); n != 4 {
			t.Errorf("started %d requests before any finished", n)
		}
		close(release)
		if err := <-done; !errors.Is(err, fail) {
			t.Fatalf("first error lost: %v", err)
		}
		if started.Load() != 4 || stopped.Load() != 4 {
			t.Fatalf("unexpected worker lifecycle: started=%d stopped=%d", started.Load(), stopped.Load())
		}
	})
}

func TestEachIndexProcessedOnce(t *testing.T) {
	calls := make([]atomic.Int32, 501)
	err := For(t.Context(), len(calls), 10, func(ctx context.Context, i int) error {
		calls[i].Add(1)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := range calls {
		if n := calls[i].Load(); n != 1 {
			t.Fatalf("index %d processed %d times", i, n)
		}
	}
}
