package gittransport_test

import (
	"bytes"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing/format/pktline"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/capability"

	"github.com/mkappworks-dev/cloudzilla-app/internal/gittransport"
)

func optionsRequest(t *testing.T, flush bool, options ...string) *packp.ReferenceUpdateRequest {
	t.Helper()
	var body bytes.Buffer
	enc := pktline.NewEncoder(&body)
	if err := enc.EncodeString(options...); err != nil {
		t.Fatal(err)
	}
	if flush {
		if err := enc.Flush(); err != nil {
			t.Fatal(err)
		}
	}
	body.WriteString("PACK")
	req := packp.NewReferenceUpdateRequest()
	_ = req.Capabilities.Set(capability.PushOptions)
	req.Packfile = io.NopCloser(&body)
	return req
}

func TestReadPushOptions(t *testing.T) {
	req := optionsRequest(t, true, "private\n", "x=1")
	got, err := gittransport.ReadPushOptions(req)
	if err != nil || !slices.Equal(got, []string{"private", "x=1"}) {
		t.Fatalf("options = %q, %v", got, err)
	}
	if rest, _ := io.ReadAll(req.Packfile); string(rest) != "PACK" {
		t.Errorf("the pack starts with %q", rest)
	}

	old := optionsRequest(t, true, "private")
	old.Capabilities = capability.NewList()
	if got, err := gittransport.ReadPushOptions(old); got != nil || err != nil {
		t.Errorf("a client that never sent the capability: %q, %v", got, err)
	}
	if rest, _ := io.ReadAll(old.Packfile); !strings.HasSuffix(string(rest), "0000PACK") || len(rest) < 12 {
		t.Errorf("its stream was read: %q", rest)
	}
}

func TestReadPushOptions_Refuses(t *testing.T) {
	for name, req := range map[string]*packp.ReferenceUpdateRequest{
		"too many": optionsRequest(t, true, slices.Repeat([]string{"o"}, 33)...),
		"too long": optionsRequest(t, true, strings.Repeat("o", 1025)),
	} {
		if _, err := gittransport.ReadPushOptions(req); !errors.Is(err, gittransport.ErrPushOptions) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := gittransport.ReadPushOptions(optionsRequest(t, false, "private")); err == nil {
		t.Error("options without an end are accepted")
	}
}
