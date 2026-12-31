package devreload

import (
	"testing"
	"time"
)

// Lets a test widen the window past the scheduling stalls of a loaded CI runner.
func (h *Hub) SetDebounce(d time.Duration) { h.debounce = d }

// Unlike Watch in a goroutine, dir is already being watched when this returns.
func (h *Hub) StartWatch(t *testing.T, dir string) {
	t.Helper()
	watcher, err := watchTree(dir)
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	go func() { _ = h.reloadOnChange(stop, watcher) }()
}
