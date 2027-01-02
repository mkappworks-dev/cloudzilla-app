package concurrency

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"
)

// A WaitGroup can't serve here: Go may be called while Wait is already waiting, which WaitGroup forbids.
var tracked struct {
	sync.Mutex
	running int
	idle    []chan struct{}
}

// Recovers panics: a panicking fire-and-forget side effect must not kill the process.
func Go(label string, fn func()) {
	tracked.Lock()
	tracked.running++
	tracked.Unlock()
	go func() {
		defer finish()
		defer Recover(label)
		fn()
	}()
}

// Recover works only as a deferred call itself: recover does nothing one call deeper.
func Recover(label string, attrs ...any) {
	if r := recover(); r != nil {
		slog.With(attrs...).Error("goroutine panic", "label", label, "panic", r, "stack", string(debug.Stack()))
	}
}

func finish() {
	tracked.Lock()
	defer tracked.Unlock()
	tracked.running--
	if tracked.running == 0 {
		for _, ch := range tracked.idle {
			close(ch)
		}
		tracked.idle = nil
	}
}

func Wait(ctx context.Context) error {
	tracked.Lock()
	if tracked.running == 0 {
		tracked.Unlock()
		return nil
	}
	ch := make(chan struct{})
	tracked.idle = append(tracked.idle, ch)
	tracked.Unlock()

	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		tracked.Lock()
		n := tracked.running
		tracked.Unlock()
		return fmt.Errorf("%d goroutines still running: %w", n, ctx.Err())
	}
}

// A run that overlaps a tick delays the next run rather than stacking another.
func Every(ctx context.Context, first, interval time.Duration, fn func(context.Context)) {
	timer := time.NewTimer(first)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			fn(ctx)
			timer.Reset(interval)
		}
	}
}
