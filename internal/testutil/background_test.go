package testutil

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
)

func TestWaitForBackground_WaitsForWorkAndWhatItStarts(t *testing.T) {
	var ended atomic.Int32
	work := func(then func()) func() {
		return func() {
			time.Sleep(30 * time.Millisecond)
			then()
			ended.Add(1)
		}
	}
	concurrency.Go("first", work(func() {
		concurrency.Go("second", work(func() { concurrency.Go("third", work(func() {})) }))
	}))
	WaitForBackground(t)
	if n := ended.Load(); n != 3 {
		t.Errorf("%d of 3 had ended", n)
	}
}
