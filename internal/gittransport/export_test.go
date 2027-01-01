package gittransport

import (
	"bytes"
	"context"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
)

func ResolvePack(pack []byte, maxHeld, maxRebuilt int64) (stored []plumbing.Hash, rebuilt int64, err error) {
	scan := newPackScanner(PackLimits{ObjectBytes: 1 << 40})
	defer scan.Close()
	if _, err := scan.Write(pack); err != nil {
		return nil, 0, err
	}
	res := newPackResolver(context.Background(), bytes.NewReader(pack), scan, 0)
	res.maxHeld, res.maxRebuilt = maxHeld, maxRebuilt
	res.store = func(e *packEntry, _ []byte) error {
		stored = append(stored, e.hash)
		return nil
	}
	err = res.run()
	return stored, res.rebuilt, err
}

func HoldLargeObjectSlot() (release func()) {
	_ = largeObjects.take(context.Background())
	return largeObjects.end
}

func SetTurnLength(d time.Duration) (restore func()) {
	old := largeObjects.length
	largeObjects.length = d
	return func() { largeObjects.length = old }
}

func TakeTurn(ctx context.Context) error { return largeObjects.take(ctx) }
func EndTurn()                           { largeObjects.end() }

func EnterTurns(ctx context.Context, account int64) (leave func(), err error) {
	return largeObjects.enter(ctx, account)
}

func WaitingAccounts() int {
	largeObjects.mu.Lock()
	defer largeObjects.mu.Unlock()
	return len(largeObjects.accounts)
}
