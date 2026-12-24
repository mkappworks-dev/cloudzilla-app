// Package devreload is wired up only by a dev build, but carries no build tag itself so that it can be tested.
package devreload

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// One Tailwind build emits several filesystem events.
const defaultDebounce = 100 * time.Millisecond

// Keeps intermediaries from closing an idle stream.
const keepalive = 20 * time.Second

// Most of the delay between the new server listening and the page refreshing. EventSource defaults to several seconds.
const retryAfter = 500 * time.Millisecond

type Hub struct {
	instanceID string
	closed     chan struct{}
	closeOnce  sync.Once
	debounce   time.Duration

	mu      sync.Mutex
	subs    map[chan struct{}]struct{}
	reloads int
}

func New(instanceID string) *Hub {
	return &Hub{
		instanceID: instanceID,
		closed:     make(chan struct{}),
		debounce:   defaultDebounce,
		subs:       map[chan struct{}]struct{}{},
	}
}

// A stream never finishes by itself, and http.Server.Shutdown waits for in-flight requests, so without this an open tab
// holds each restart open until the reloader's kill_delay expires.
func (h *Hub) Close() {
	h.closeOnce.Do(func() { close(h.closed) })
}

// The hello event carries the current version: the client reloads when it differs from the one its page was loaded with,
// so a restart, or an edit made while the page had no stream, refreshes it exactly once and never before the new server
// is listening.
func (h *Hub) Events(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	head := w.Header()
	head.Set("Content-Type", "text/event-stream")
	head.Set("Cache-Control", "no-store")
	head.Set("Connection", "keep-alive")

	ch, version := h.subscribe()
	defer h.unsubscribe(ch)

	send := func(format string, args ...any) bool {
		if _, err := fmt.Fprintf(w, format, args...); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	if !send("retry: %d\n\nevent: hello\ndata: %s\n\n",
		retryAfter.Milliseconds(), version) {
		return
	}

	ticker := time.NewTicker(keepalive)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-h.closed:
			return
		case <-ch:
			if !send("event: reload\ndata: 1\n\n") {
				return
			}
		case <-ticker.C:
			if !send("event: ping\ndata: 1\n\n") {
				return
			}
		}
	}
}

func (h *Hub) Reload() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.reloads++
	for ch := range h.subs {
		// Each subscriber holds one slot, so a tab that has stopped reading neither blocks this loop nor queues a
		// refresh per event.
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (h *Hub) Watch(stop <-chan struct{}, dir string) error {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer func() { _ = watcher.Close() }()

	// fsnotify does not recurse, so every directory is added by hand.
	err = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case !d.IsDir():
			return nil
		}
		return watcher.Add(path)
	})
	if err != nil {
		return err
	}

	var pending *time.Timer
	fired := make(chan struct{}, 1)
	for {
		select {
		case <-stop:
			return nil
		case event, ok := <-watcher.Events:
			if !ok {
				return nil
			}
			if event.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Rename|fsnotify.Remove) == 0 {
				continue
			}
			if event.Op&fsnotify.Create != 0 {
				if info, err := os.Stat(event.Name); err == nil && info.IsDir() {
					_ = watcher.Add(event.Name)
				}
			}
			if pending != nil {
				pending.Stop()
			}
			pending = time.AfterFunc(h.debounce, func() {
				select {
				case fired <- struct{}{}:
				default:
				}
			})
		case <-fired:
			h.Reload()
		case err, ok := <-watcher.Errors:
			if !ok {
				return nil
			}
			return err
		}
	}
}

// The version is read under the lock that adds the subscriber, so each edit arrives either in hello or as a reload event,
// never as both.
func (h *Hub) subscribe() (chan struct{}, string) {
	ch := make(chan struct{}, 1)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.subs[ch] = struct{}{}
	return ch, h.versionLocked()
}

func (h *Hub) versionLocked() string {
	return fmt.Sprintf("%s.%d", h.instanceID, h.reloads)
}

func (h *Hub) unsubscribe(ch chan struct{}) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.subs, ch)
}

func (h *Hub) Script(w http.ResponseWriter, _ *http.Request) {
	h.mu.Lock()
	version := h.versionLocked()
	h.mu.Unlock()
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = fmt.Fprintf(w, clientJS, version)
}

// The version is stamped into the script, not kept in sessionStorage: a tab opened in the background needs a baseline
// before its first stream, and a page restored from the back/forward cache needs its own, not the tab's latest.
//
// Only a visible page holds a stream. Over HTTP/1.1 a browser allows six connections per origin across all its tabs, so
// one stream per open tab leaves the seventh unable to load.
const clientJS = `(function () {
	var loaded = %q;
	var source = null;
	function disconnect() {
		if (source) source.close();
		source = null;
	}
	function sync() {
		if (document.hidden) return disconnect();
		if (source) return;
		source = new EventSource('/_dev/reload');
		source.addEventListener('hello', function (event) {
			if (event.data !== loaded) location.reload();
		});
		source.addEventListener('reload', function () {
			location.reload();
		});
	}
	document.addEventListener('visibilitychange', sync);
	window.addEventListener('pagehide', disconnect);
	window.addEventListener('pageshow', sync);
	sync();
})();
`

func InstanceID() string {
	return fmt.Sprintf("%d", time.Now().UnixNano())
}
