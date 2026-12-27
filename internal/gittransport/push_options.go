package gittransport

import (
	"bytes"
	"errors"
	"io"
	"strings"

	"github.com/go-git/go-git/v5/plumbing/format/pktline"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/capability"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/sideband"
)

// go-git's server knows neither: it can't read push options, and it has no way to send a message with the status.
var ownCapabilities = []capability.Capability{capability.PushOptions, capability.Sideband64k}

const (
	maxPushOptions      = 32
	maxPushOptionLength = 1024
)

var ErrPushOptions = errors.New("too many push options, or one that is too long")

// ReadPushOptions must run on a decoded request before anything reads its pack: the options come first in the stream.
func ReadPushOptions(req *packp.ReferenceUpdateRequest) ([]string, error) {
	if !req.Capabilities.Supports(capability.PushOptions) || req.Packfile == nil {
		return nil, nil
	}
	var options []string
	lines := pktline.NewScanner(req.Packfile)
	for lines.Scan() {
		line := lines.Bytes()
		if len(line) == 0 {
			return options, nil
		}
		if len(options) == maxPushOptions || len(line) > maxPushOptionLength {
			return nil, ErrPushOptions
		}
		options = append(options, strings.TrimSuffix(string(line), "\n"))
	}
	if err := lines.Err(); err != nil {
		return nil, err
	}
	return nil, io.ErrUnexpectedEOF
}

// WriteStatus sends the status if the client asked for it, and the messages if it can show them.
func WriteStatus(w io.Writer, caps *capability.List, status *packp.ReportStatus, messages []string) error {
	report := status != nil && caps.Supports(capability.ReportStatus)
	if !caps.Supports(capability.Sideband64k) {
		if !report {
			return nil
		}
		return status.Encode(w)
	}
	mux := sideband.NewMuxer(sideband.Sideband64k, w)
	for _, m := range messages {
		if _, err := mux.WriteChannel(sideband.ProgressMessage, []byte(m+"\n")); err != nil {
			return err
		}
	}
	if report {
		var buf bytes.Buffer
		if err := status.Encode(&buf); err != nil {
			return err
		}
		if _, err := mux.Write(buf.Bytes()); err != nil {
			return err
		}
	}
	return pktline.NewEncoder(w).Flush()
}
