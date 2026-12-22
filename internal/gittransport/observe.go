package gittransport

import (
	"io"
	"sync/atomic"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
)

type ByteCounter struct {
	r io.ReadCloser
	n int64
}

func NewByteCounter(r io.ReadCloser) *ByteCounter {
	return &ByteCounter{r: r}
}

func (c *ByteCounter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		atomic.AddInt64(&c.n, int64(n))
	}
	return n, err
}

func (c *ByteCounter) Close() error { return c.r.Close() }

// Safe to call concurrently with Read.
func (c *ByteCounter) Bytes() int64 { return atomic.LoadInt64(&c.n) }

func CountRefStatus(status *packp.ReportStatus) (ok, failed int) {
	if status == nil {
		return 0, 0
	}
	for _, cs := range status.CommandStatuses {
		if cs.Error() == nil {
			ok++
		} else {
			failed++
		}
	}
	return ok, failed
}

// A NewServer session reports a per-ref failure (a vet refusal, a moved ref, a storer error) only in status, not as a
// ReceivePack error, so callers must filter before running push side effects.
func AppliedCommands(status *packp.ReportStatus, commands []*packp.Command) []*packp.Command {
	if status == nil {
		return commands
	}
	failed := make(map[plumbing.ReferenceName]struct{})
	for _, cs := range status.CommandStatuses {
		if cs.Error() != nil {
			failed[cs.ReferenceName] = struct{}{}
		}
	}
	if len(failed) == 0 {
		return commands
	}
	applied := make([]*packp.Command, 0, len(commands))
	for _, c := range commands {
		if _, bad := failed[c.Name]; !bad {
			applied = append(applied, c)
		}
	}
	return applied
}

type CountingWriter struct {
	w io.Writer
	n int64
}

func NewCountingWriter(w io.Writer) *CountingWriter { return &CountingWriter{w: w} }

func (c *CountingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	if n > 0 {
		atomic.AddInt64(&c.n, int64(n))
	}
	return n, err
}

// Safe to call concurrently with Write.
func (c *CountingWriter) Bytes() int64 { return atomic.LoadInt64(&c.n) }
