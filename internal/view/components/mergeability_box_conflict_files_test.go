package components

import (
	"strings"
	"testing"
)

func TestMergeabilityBox_FoldsALongConflictList(t *testing.T) {
	d := conflictedBoxData()
	d.FilesURL = "/o/r/pulls/7/files"
	d.ConflictPaths = []string{"a.txt", "b.txt", "c.txt", "d.txt"}
	if out := renderMergeBox(t, d); strings.Contains(out, "more files") {
		t.Errorf("a single extra file is shown, not folded: %s", out)
	}
	d.ConflictPaths = append(d.ConflictPaths, "e.txt")
	assertOrder(t, renderMergeBox(t, d), "5 conflicting files", ">c.txt</a>", "<details", "Show 2 more files",
		">d.txt</a>", `href="/o/r/pulls/7/files#file-e.txt"`, "</details>")
}
