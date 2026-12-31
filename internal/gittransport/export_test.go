package gittransport

import (
	"bytes"
	"context"

	"github.com/go-git/go-git/v5/plumbing"
)

func ResolvePack(pack []byte, maxHeld, maxRebuilt int64) (stored []plumbing.Hash, rebuilt int64, err error) {
	scan := newPackScanner(PackLimits{ObjectBytes: 1 << 40})
	defer scan.Close()
	if _, err := scan.Write(pack); err != nil {
		return nil, 0, err
	}
	res := newPackResolver(context.Background(), bytes.NewReader(pack), scan)
	res.maxHeld, res.maxRebuilt = maxHeld, maxRebuilt
	res.store = func(e *packEntry, _ []byte) error {
		stored = append(stored, e.hash)
		return nil
	}
	err = res.run()
	return stored, res.rebuilt, err
}

func HoldLargeObjectSlot() (release func()) {
	largeObjectSlot <- struct{}{}
	return func() { <-largeObjectSlot }
}
