package handler

import (
	"net/http"
	"time"
)

// liftDeadlines lets a transfer outlast server.read_timeout and server.write_timeout, which suit a page, not a clone
// or a 5 GiB layer. Call it after the access checks, so a refused request still runs under the server's deadlines.
// A writer that has no deadlines to lift, such as a test recorder, is fine.
func liftDeadlines(w http.ResponseWriter) {
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Time{})
	_ = rc.SetWriteDeadline(time.Time{})
}
