// Package parallel runs independent, indexed work with bounded concurrency.
package parallel

import (
	"context"
	"sync"
	"sync/atomic"
)

// For runs at most limit workers. The first error stops scheduling new work
// and cancels outstanding calls. All workers exit before For returns.
func For(parent context.Context, count, limit int, work func(context.Context, int) error) error {
	if count <= 0 || parent.Err() != nil {
		return parent.Err()
	}
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(count, max(1, limit)) {
		wg.Go(func() {
			for ctx.Err() == nil {
				index := int(next.Add(1) - 1)
				if index >= count {
					return
				}
				if err := work(ctx, index); err != nil {
					cancel(err)
					return
				}
			}
		})
	}
	wg.Wait()
	return context.Cause(ctx)
}
