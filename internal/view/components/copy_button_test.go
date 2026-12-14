package components

import "testing"

func TestCopyButton(t *testing.T) {
	out := render(t, CopyButton("clone-url", "Copy clone URL"))
	assertHas(t, out,
		`aria-label="Copy clone URL"`,
		`getElementById(`,
		`clone-url`,
		`x-data="{ copied: false }"`,
		// A live region beside the button: the icon swap alone tells a screen reader nothing.
		`role="status" aria-live="polite"`,
		`x-text="copied ? 'Copied' : ''"`,
	)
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
