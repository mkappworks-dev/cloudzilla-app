package concurrency

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func waitForAll(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := Wait(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestMerged_CallsDuringARunMakeOneMore(t *testing.T) {
	var m Merged
	var runs, others atomic.Int32
	started, release := make(chan struct{}, 100), make(chan struct{})
	fn := func() {
		runs.Add(1)
		started <- struct{}{}
		<-release
	}
	m.Go("test.merged", 1, fn)
	<-started
	for range 50 {
		m.Go("test.merged", 1, fn)
	}
	m.Go("test.merged", 2, func() { others.Add(1) })
	close(release)
	waitForAll(t)
	if runs.Load() != 2 || others.Load() != 1 {
		t.Errorf("ran %d times, and the other key %d times", runs.Load(), others.Load())
	}
	m.Go("test.merged", 1, fn)
	waitForAll(t)
	if runs.Load() != 3 {
		t.Errorf("a call after the last run ran nothing")
	}
}

func TestMerged_APanicDoesNotBlockTheKey(t *testing.T) {
	var m Merged
	m.Go("test.merged", 1, func() { panic("boom") })
	waitForAll(t)
	ran := false
	m.Go("test.merged", 1, func() { ran = true })
	waitForAll(t)
	if !ran {
		t.Error("the key is still taken")
	}
}
