package ssh

import (
	"io"
	"sync/atomic"
	"time"

	"github.com/gliderlabs/ssh"
)

type readWatch struct {
	r       io.Reader
	reading atomic.Bool
}

func (w *readWatch) Read(p []byte) (int, error) {
	w.reading.Store(true)
	defer w.reading.Store(false)
	return w.r.Read(p)
}

// keepAlive sends nothing while the server waits for the client, so that a silent client still times out.
func keepAlive(session ssh.Session, client *readWatch, every time.Duration) (stop func()) {
	done := make(chan struct{})
	go func() {
		tick := time.NewTicker(every)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-session.Context().Done():
				return
			case <-tick.C:
				if !client.reading.Load() {
					_, _ = session.SendRequest("keepalive@openssh.com", false, nil)
				}
			}
		}
	}()
	return func() { close(done) }
}
