package service

import (
	"context"
	"errors"
	"sync"
)

// Comparing a large diff may take some 200 MB. A merge slot must never be held while taking one of
// these: a request may take them in the other order.
var diffSlots = make(chan struct{}, 2)

type diffHoldKey struct{}

type diffHold struct {
	mu          sync.Mutex
	taken, over bool
}

var errDiffSlotOver = errors.New("diff slot already released")

// HoldDiffSlot returns a context whose diffs share one slot, taken by the first one that is large and kept until free or
// FreeDiffSlot is called. Under a context that already has one, both results do nothing.
func HoldDiffSlot(ctx context.Context) (held context.Context, free func()) {
	if ctx.Value(diffHoldKey{}) != nil {
		return ctx, func() {}
	}
	held = context.WithValue(ctx, diffHoldKey{}, &diffHold{})
	return held, func() { FreeDiffSlot(held) }
}

// FreeDiffSlot gives back the slot of a context from HoldDiffSlot, which can't take another.
func FreeDiffSlot(ctx context.Context) {
	h, ok := ctx.Value(diffHoldKey{}).(*diffHold)
	if !ok {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.taken && !h.over {
		<-diffSlots
	}
	h.over = true
}

// takeDiffSlot waits until the request behind ctx, which must come from HoldDiffSlot, has a slot.
func takeDiffSlot(ctx context.Context) error {
	h := ctx.Value(diffHoldKey{}).(*diffHold)
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case h.over:
		return errDiffSlotOver
	case h.taken:
		return nil
	}
	select {
	case diffSlots <- struct{}{}:
		h.taken = true
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
