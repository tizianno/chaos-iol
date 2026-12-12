package engine

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"

	"golang.org/x/sync/errgroup"
)

// runIndexed runs fn(0) to fn(n-1) with at most limit goroutines at a time and
// waits for all of them. Each call writes only to its own slot, so the order
// in which they finish never changes the result.
//
// A panic does not cross goroutines and would kill the whole process, so every
// worker recovers it, logs the stack to stderr, and returns an error. The log
// carries the task number and the stack only, never portfolio data.
func runIndexed(ctx context.Context, logger *slog.Logger, n, limit int, fn func(i int) error) error {
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(max(1, min(limit, n)))
	for i := range n {
		g.Go(func() (err error) {
			defer func() {
				if r := recover(); r != nil {
					logger.Error("worker panicked", "task", i, "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
					err = fmt.Errorf("internal error: worker %d panicked", i)
				}
			}()
			if cerr := gctx.Err(); cerr != nil {
				return cerr
			}
			return fn(i)
		})
	}
	return g.Wait()
}
