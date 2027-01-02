package testutil

import (
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"
)

const appPackages = "github.com/mkappworks-dev/cloudzilla-app/internal/"

var (
	goroutineHeader = regexp.MustCompile(`^goroutine (\d+) `)
	createdBy       = regexp.MustCompile(`\ncreated by (\S+) in goroutine (\d+)\n\t(\S+):\d+`)
)

// WaitForBackground returns once the work that the app has started so far is over, and the work which that starts. After it
// a test can say that something did not happen. It reads the goroutines instead of concurrency.Wait, which misses
// the rest of a request and would wait for loops that only end with the server.
func WaitForBackground(t *testing.T) {
	t.Helper()
	waiting := map[string]bool{}
	for first, deadline := true, time.Now().Add(20*time.Second); ; first = false {
		running := appGoroutines()
		left := map[string]bool{}
		for _, g := range running {
			if first || waiting[g.id] || waiting[g.parent] {
				left[g.id] = true
			}
		}
		if len(left) == 0 {
			return
		}
		if time.Now().After(deadline) {
			for _, g := range running {
				if left[g.id] {
					t.Logf("still running:\n%s", g.stack)
				}
			}
			t.Fatal("the background work did not end")
		}
		// Ended ones stay: their children name them as the parent.
		for id := range left {
			waiting[id] = true
		}
		time.Sleep(2 * time.Millisecond)
	}
}

type goroutine struct{ id, parent, stack string }

func appGoroutines() (out []goroutine) {
	buf := make([]byte, 1<<20)
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			buf = buf[:n]
			break
		}
		buf = make([]byte, 2*len(buf))
	}
	for _, stack := range strings.Split(string(buf), "\n\n") {
		id := goroutineHeader.FindStringSubmatch(stack)
		by := createdBy.FindStringSubmatch(stack)
		if id == nil || by == nil || strings.HasPrefix(by[1], "testing.") || strings.HasSuffix(by[3], "_test.go") {
			continue
		}
		// The server's goroutine of a request counts while it is in the app: the client can have its answer before the end.
		if !inApp(stack) {
			continue
		}
		// A loop that runs until the server stops.
		if strings.Contains(stack, appPackages+"concurrency.Every(") {
			continue
		}
		out = append(out, goroutine{id[1], by[2], stack})
	}
	return out
}

func inApp(stack string) bool {
	for line := range strings.Lines(stack) {
		line = strings.TrimPrefix(line, "created by ")
		if strings.HasPrefix(line, appPackages) && !strings.HasPrefix(line, appPackages+"testutil.") {
			return true
		}
	}
	return false
}
