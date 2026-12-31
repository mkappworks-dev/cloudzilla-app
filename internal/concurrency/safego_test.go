package concurrency

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestWait_ReturnsOnceTrackedGoroutinesFinish(t *testing.T) {
	release := make(chan struct{})
	Go("test.blocked", func() { <-release })

	short, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := Wait(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want a deadline error while a goroutine runs, got %v", err)
	}

	close(release)
	ctx, cancel2 := context.WithTimeout(context.Background(), time.Second)
	defer cancel2()
	if err := Wait(ctx); err != nil {
		t.Fatalf("want nil once it finished, got %v", err)
	}
}

func TestWait_CountsAPanickedGoroutineAsFinished(t *testing.T) {
	Go("test.panics", func() { panic("boom") })

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := Wait(ctx); err != nil {
		t.Fatalf("Wait: %v", err)
	}
}

func TestEvery_RunsAfterTheFirstDelayThenEachInterval(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var runs atomic.Int32
	done := make(chan struct{})
	go func() {
		Every(ctx, 5*time.Millisecond, 10*time.Millisecond, func(context.Context) {
			if runs.Add(1) == 3 {
				cancel()
			}
		})
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Every did not run three times and stop on cancel")
	}
	if got := runs.Load(); got != 3 {
		t.Errorf("want 3 runs, got %d", got)
	}
}

func TestEvery_CancelledBeforeTheFirstRun_NeverRuns(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ran := false

	Every(ctx, time.Hour, time.Hour, func(context.Context) { ran = true })

	if ran {
		t.Error("fn ran after cancel")
	}
}
