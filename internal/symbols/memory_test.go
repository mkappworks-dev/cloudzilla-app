package symbols

import (
	"context"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"testing"
	"time"

	ts "github.com/odvcencio/gotreesitter"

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
	golang := grammars["go"]
	pool, timeout := golang.pool, parseTimeout
	t.Cleanup(func() { golang.pool, parseTimeout = pool, timeout })
	parseTimeout = 5 * time.Minute
	patient := parsers(pool().Language())
	golang.pool = func() *ts.ParserPool { return patient }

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
	golang := grammars["go"]
	pool, timeout, memory := golang.pool, parseTimeout, parseMemory
	t.Cleanup(func() { golang.pool, parseTimeout, parseMemory = pool, timeout, memory })
	parseTimeout = 5 * time.Minute

	calls := func(n int) []byte { return []byte("package a\n\nfunc f() {\n" + strings.Repeat("a.b()\n", n) + "}\n") }
	for _, tc := range []struct {
		name  string
		limit int64
		step  int
	}{
		{"files parsed alone", memory, 1 << 13},
		{"small files, parsed a second time", memory / 8, 1 << 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parseMemory = tc.limit
			limited := parsers(pool().Language())
			golang.pool = func() *ts.ParserPool { return limited }
			largest := 2 * tc.step
			for {
				runtime.GC()
				runtime.GC()
				release()
				if _, err := Parse(context.Background(), "a.go", calls(largest+tc.step)); err != nil {
					break
				}
				largest += tc.step
			}
			size := len(calls(largest))
			t.Logf("the largest file that fits has %d KB", size>>10)
			if alone := size > aloneBytes; alone != (tc.limit == memory) {
				t.Fatalf("parsed alone: %v", alone)
			}
			for _, before := range []int{2 * tc.step, largest, largest + tc.step} {
				for _, n := range []int{tc.step, 2 * tc.step, largest} {
					if _, err := Parse(context.Background(), "a.go", calls(before)); err != nil && before <= largest {
						t.Fatal(err)
					}
					if _, err := Parse(context.Background(), "a.go", calls(n)); err != nil {
						t.Errorf("%d KB after %d KB: %v", n*6>>10, before*6>>10, err)
					}
				}
			}
		})
	}
}
