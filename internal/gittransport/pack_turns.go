package gittransport

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// One pack at a time resolves deltas on or to a large object, to keep memory use predictable. The others wait in the
// order they came, and an account has one pack among them at most.
var largeObjects = packTurns{slot: make(chan struct{}, 1), length: 250 * time.Millisecond}

type packTurns struct {
	slot    chan struct{}
	waiting atomic.Int32
	// How long a pack keeps its turn while others wait, unless reading its bases again took longer.
	length time.Duration

	mu       sync.Mutex
	accounts map[int64]*accountTurn
}

type accountTurn struct {
	slot  chan struct{}
	users int
}

// enter waits until no other pack of account is waiting or has its turn. 0 is nobody's account.
func (t *packTurns) enter(ctx context.Context, account int64) (leave func(), err error) {
	if account == 0 {
		return func() {}, nil
	}
	t.mu.Lock()
	a := t.accounts[account]
	if a == nil {
		if t.accounts == nil {
			t.accounts = map[int64]*accountTurn{}
		}
		a = &accountTurn{slot: make(chan struct{}, 1)}
		t.accounts[account] = a
	}
	a.users++
	t.mu.Unlock()
	forget := func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		if a.users--; a.users == 0 {
			delete(t.accounts, account)
		}
	}
	select {
	case a.slot <- struct{}{}:
		return func() { <-a.slot; forget() }, nil
	case <-ctx.Done():
		forget()
		return nil, ctx.Err()
	}
}

func (t *packTurns) take(ctx context.Context) error {
	t.waiting.Add(1)
	defer t.waiting.Add(-1)
	select {
	case t.slot <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (t *packTurns) end() { <-t.slot }
