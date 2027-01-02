package components

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func TestDiffFileTree_BuildsTreeAndRendersStats(t *testing.T) {
	items := []DiffFileTreeItem{
		{Path: "main.go", Anchor: "diff-0", Added: 12, Deleted: 3},
		{Path: "internal/util.go", Anchor: "diff-1", Added: 0, Deleted: 8},
		{Path: "internal/view/pages/pulls.templ", Anchor: "diff-2", Added: 58, Deleted: 4},
	}

	root := buildDiffTree(items)
	if root.findDir("internal") == nil {
		t.Fatal("expected 'internal' directory node")
	}
	if root.findDir("internal").findDir("view") == nil {
		t.Fatal("expected nested 'internal/view' directory node")
	}

	var buf bytes.Buffer
	if err := DiffFileTree(items).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := buf.String()
	for _, s := range []string{"main.go", "util.go", "pulls.templ", "internal", "+12", "-3", "-8", "+58", "-4"} {
		if !strings.Contains(out, s) {
			t.Errorf("missing %q", s)
		}
	}
	if strings.Contains(out, "+0") {
		t.Errorf("unexpected +0 in output (zero additions should be suppressed)")
	}
}

func TestDiffTreeItems_NameTheKindOfChangeAndTheCardsAnchor(t *testing.T) {
	items := DiffTreeItems([]service.FileDiff{
		{OldPath: "a.go", NewPath: "a.go", Added: 3, Deleted: 1},
		{OldPath: "new.txt", NewPath: "new.txt", IsNew: true},
		{OldPath: "gone.txt", NewPath: "gone.txt", IsDelete: true},
		{OldPath: "old.md", NewPath: "new.md"},
	})
	for i, want := range []DiffFileTreeItem{
		{Path: "a.go", Anchor: "diff-0", Added: 3, Deleted: 1, Kind: "modified"},
		{Path: "new.txt", Anchor: "diff-1", Kind: "added"},
		{Path: "gone.txt", Anchor: "diff-2", Kind: "deleted"},
		{Path: "new.md", Anchor: "diff-3", Kind: "renamed"},
	} {
		if items[i] != want {
			t.Errorf("item %d = %+v, want %+v", i, items[i], want)
		}
	}
}
