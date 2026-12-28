package symbols

import (
	"context"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestMemoryOfHostileFilesInParallel(t *testing.T) {
	if testing.Short() || raceSlowdown > 1 {
		t.Skip("slow")
	}
	defer debug.SetGCPercent(debug.SetGCPercent(20))
	paths := []string{"a.go", "a.java", "a.rs", "a.ts", "a.py", "a.rb", "a.c", "a.js"}
	for _, p := range paths {
		if _, err := Parse(context.Background(), p, []byte("a")); err != nil && !Skipped(err) {
			t.Fatal(err)
		}
	}
	release()
	src := []byte(strings.Repeat("a.b", MaxBytes/3))
	peak := testutil.HeapPeak(func() {
		var wg sync.WaitGroup
		for _, p := range paths {
			wg.Go(func() {
				if _, err := Parse(context.Background(), p, src); err != nil && !Skipped(err) {
					t.Errorf("%s: %v", p, err)
				}
			})
		}
		wg.Wait()
	})
	t.Logf("%d hostile files at once added %d MB", len(paths), peak>>20)
	if peak > 250<<20 {
		t.Errorf("the heap grew by %d MB", peak>>20)
	}
}

func TestReleaseEmptiesTheParserPools(t *testing.T) {
	src := []byte("package a\n\nfunc f() {\n" + strings.Repeat("a.b()\n", 1<<14) + "}\n")
	parse := func() {
		if _, err := Parse(context.Background(), "a.go", src); err != nil {
			t.Fatal(err)
		}
	}
	live := func() int64 {
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return int64(m.HeapAlloc)
	}
	parse()
	release()
	before := live()
	parse()
	held := live() - before
	release()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	left := int64(m.HeapAlloc) - before
	t.Logf("held %d KB, %d KB after release", held>>10, left>>10)
	if left > held/2 {
		t.Errorf("release left %d of %d KB", left>>10, held>>10)
	}
}

func TestEarlierFilesDontUseUpTheLimit(t *testing.T) {
	if testing.Short() || raceSlowdown > 1 {
		t.Skip("slow")
	}
	calls := func(n int) []byte { return []byte("package a\n\nfunc f() {\n" + strings.Repeat("a.b()\n", n) + "}\n") }
	largest := 1 << 14
	for {
		runtime.GC()
		runtime.GC()
		release()
		if _, err := Parse(context.Background(), "a.go", calls(largest+1<<13)); err != nil {
			break
		}
		largest += 1 << 13
	}
	t.Logf("the largest file that fits has %d KB", len(calls(largest))>>10)
	for _, before := range []int{1 << 14, largest, largest + 1<<13} {
		for _, n := range []int{1 << 13, 1 << 14, largest} {
			if _, err := Parse(context.Background(), "a.go", calls(before)); err != nil && before <= largest {
				t.Fatal(err)
			}
			if _, err := Parse(context.Background(), "a.go", calls(n)); err != nil {
				t.Errorf("%d KB after %d KB: %v", n*6>>10, before*6>>10, err)
			}
		}
	}
}
