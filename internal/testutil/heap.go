package testutil

import (
	"runtime"
	"runtime/metrics"
	"time"
)

func HeapPeak(f func()) (growth int64) {
	heap := func() int64 {
		s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
		metrics.Read(s)
		return int64(s[0].Value.Uint64())
	}
	runtime.GC()
	start := heap()
	stop, peak := make(chan struct{}), make(chan int64)
	go func() {
		high := start
		for {
			select {
			case <-stop:
				peak <- high
				return
			case <-time.After(time.Millisecond):
				high = max(high, heap())
			}
		}
	}()
	f()
	close(stop)
	return <-peak - start
}
