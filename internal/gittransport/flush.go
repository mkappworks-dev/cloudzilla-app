package gittransport

import (
	"bufio"
	"bytes"

	"github.com/go-git/go-git/v5/plumbing/format/pktline"
)

// IsFlushOnly spots a request that asks for nothing, which go-git rejects as malformed. git sends one over SSH for
// ls-remote and an up-to-date fetch or push, and over HTTP to test its credentials before a push larger than
// http.postBuffer.
func IsFlushOnly(r *bufio.Reader) bool {
	p, err := r.Peek(len(pktline.FlushPkt))
	return err == nil && bytes.Equal(p, pktline.FlushPkt)
}
