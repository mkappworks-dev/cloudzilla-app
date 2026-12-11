// Package concurrency holds shared goroutine primitives so handler, ssh, and cmd-server can use one implementation.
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

// Go runs fn in a new goroutine with panic recovery; a panicking fire-and-forget side-effect must not kill the process.
// Wait waits for it.
func Go(label string, fn func()) {
	tracked.Lock()
	tracked.running++
	tracked.Unlock()
	go func() {
		defer finish()
		defer func() {
			if r := recover(); r != nil {
				slog.Error("goroutine panic", "label", label, "panic", r, "stack", string(debug.Stack()))
			}
		}()
		fn()
	}()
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

// Wait blocks until every goroutine started by Go has returned, or ctx ends.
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

// Every calls fn after first, then every interval, until ctx ends. A run that
// overlaps a tick delays the next run rather than stacking another.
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
