package components

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCopyButton(t *testing.T) {
	out := render(t, CopyButton("clone-url", "Copy clone URL"))
	assertHas(t, out,
		`aria-label="Copy clone URL"`,
		`getElementById(`,
		`clone-url`,
		`x-data="{ copied: false }"`,
		// A live region beside the button: the icon swap alone tells a screen reader nothing.
		`role="status" aria-live="polite"`,
		`data-msg="Copied clone URL"`,
		`x-text="copied ? $el.dataset.msg : ''"`,
		// The visible confirmation names the action for sighted users; the status span carries what was copied.
		`>Copied</span>`,
	)
}

func TestCopyText(t *testing.T) {
	out := render(t, CopyText("9c8e2a41f0b7", "Copy commit SHA"))
	assertHas(t, out,
		`aria-label="Copy commit SHA"`,
		`czCopy(`,
		`9c8e2a41f0b7`,
		`x-data="{ copied: false }"`,
		`x-show="copied"`,
		`role="status" aria-live="polite"`,
		`data-msg="Copied commit SHA"`,
		`>Copied</span>`,
	)
}

// The noscript stylesheet hides .js-only, so a copy control that needs Alpine never shows without scripts.
func TestCopyControlsHideWithoutScripts(t *testing.T) {
	assertHas(t, render(t, CopyButton("clone-url", "Copy clone URL")), `class="js-only relative`)
	assertHas(t, render(t, CopyText("9c8e2a41f0b7", "Copy commit SHA")), `class="js-only relative`)
}

func TestScriptOnlyEditorPartsHideWithoutScripts(t *testing.T) {
	assertHas(t, render(t, MarkdownEditor("body", "body", "", "Leave a comment", 6)), `class="js-only flex items-center`)
	assertHas(t, render(t, CommentEditorActions()), `Markdown supported<span class="js-only"> · drop or attach images</span>`)
}

func TestBrowseAtCommit(t *testing.T) {
	out := render(t, BrowseAtCommit("/o/r/tree/abc"))
	assertHas(t, out, `href="/o/r/tree/abc"`, `aria-label="Browse files at this commit"`, `group-focus-visible:block`)
}

func TestCopyBlock(t *testing.T) {
	out := render(t, CopyBlock(nil, "cmds", "Copy commands", "font-mono", "git fetch origin\ngit push"))
	assertHas(t, out, `<pre id="cmds"`, "git fetch origin\ngit push", `aria-label="Copy commands"`)
}

func TestListRowsHideStateBadge(t *testing.T) {
	issue := IssueListRowData{Number: 1, Title: "t", Author: "a", State: "open"}
	assertHas(t, render(t, IssueListRow(issue)), "Open")
	issue.HideState = true
	assertLacks(t, render(t, IssueListRow(issue)), "Open")

	pr := PRListRowData{Number: 1, Title: "t", Author: "a", State: "merged"}
	assertHas(t, render(t, PRListRow(pr)), "Merged")
	pr.HideState = true
	assertLacks(t, render(t, PRListRow(pr)), "Merged")
}

func TestRequiredNote(t *testing.T) {
	assertHas(t, render(t, RequiredNote()), `aria-hidden="true">*</span> Required`)
}

// A control that writes to the clipboard itself confirms a copy the browser may have refused; czCopy reports the refusal.
func TestCopyControlsGoThroughCzCopy(t *testing.T) {
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || filepath.Ext(path) != ".templ" {
			return err
		}
		src, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(src), "clipboard.writeText") {
			t.Errorf("%s calls clipboard.writeText; use czCopy from static/copy.js", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
