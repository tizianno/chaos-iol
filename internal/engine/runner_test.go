package engine

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
)

// A panic in a worker would kill the whole process. The runner must turn it
// into an error, log the stack, and still run the other tasks.
func TestRunIndexed_RecoversWorkerPanic(t *testing.T) {
	t.Parallel()

	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	var done atomic.Int32
	err := runIndexed(context.Background(), logger, 4, 2, func(i int) error {
		if i == 2 {
			panic("boom")
		}
		done.Add(1)
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "panicked") {
		t.Errorf("runIndexed() error = %v; want a worker panic error", err)
	}
	if !strings.Contains(logs.String(), "worker panicked") || !strings.Contains(logs.String(), "stack=") {
		t.Errorf("runIndexed() log = %q; want the panic and its stack", logs.String())
	}
	if done.Load() == 0 {
		t.Error("runIndexed() ran no other task; want the rest to still run")
	}
}

func TestRunIndexed_CancelledContextRunsNothing(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var ran atomic.Int32
	err := runIndexed(ctx, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), 5, 2, func(int) error {
		ran.Add(1)
		return nil
	})
	if err == nil || ran.Load() != 0 {
		t.Errorf("runIndexed() with a cancelled context = error %v, ran %d tasks; want an error and 0 tasks", err, ran.Load())
	}
}
