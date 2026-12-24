package components

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestPRListRow_RendersHrefAndMeta(t *testing.T) {
	d := PRListRowData{
		OwnerName: "alice", RepoName: "myrepo",
		Number:   7,
		Title:    "Add dark mode",
		Author:   "bob",
		State:    "open",
		OpenedAt: "2 days ago",
	}
	var buf bytes.Buffer
	if err := PRListRow(d).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := buf.String()

	if !strings.Contains(out, "/alice/myrepo/pulls/7") {
		t.Errorf("expected href with /alice/myrepo/pulls/7, got: %s", out)
	}
	for _, want := range []string{"Add dark mode", "#7", "bob", "2 days ago"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in output, got: %s", want, out)
		}
	}
}

func TestPRListRow_StateBadge(t *testing.T) {
	cases := []struct {
		state    string
		wantText string
	}{
		{"open", "Open"},
		{"draft", "Draft"},
		{"merged", "Merged"},
		{"closed", "Closed"},
	}
	for _, tc := range cases {
		d := PRListRowData{
			OwnerName: "o", RepoName: "r", Number: 1,
			Title: "t", Author: "a", State: tc.state, OpenedAt: "now",
		}
		var buf bytes.Buffer
		if err := PRListRow(d).Render(context.Background(), &buf); err != nil {
			t.Fatalf("state=%s render: %v", tc.state, err)
		}
		if !strings.Contains(buf.String(), tc.wantText) {
			t.Errorf("state=%s: expected badge text %q in output, got: %s", tc.state, tc.wantText, buf.String())
		}
	}
}
