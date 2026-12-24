package components

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
)

func render(t *testing.T, c templ.Component) string {
	t.Helper()
	var buf bytes.Buffer
	if err := c.Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	return buf.String()
}

func assertHas(t *testing.T, out string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in %s", w, out)
		}
	}
}

func assertLacks(t *testing.T, out string, unwanted ...string) {
	t.Helper()
	for _, u := range unwanted {
		if strings.Contains(out, u) {
			t.Errorf("unexpected %q in %s", u, out)
		}
	}
}

func TestIssueListRow(t *testing.T) {
	d := IssueListRowData{
		Href: "/alice/app/issues/4", Repo: "alice/app", Number: 4, Title: "Crash <on> load",
		Author: "bob", State: "open", Private: true, At: time.Now().Add(-48 * time.Hour), AtVerb: "closed",
	}
	assertHas(t, render(t, IssueListRow(d)),
		`href="/alice/app/issues/4"`, "alice/app", "#4", ">bob<", "closed 2 days ago", `<time datetime="`, `aria-label="Private"`,
		"Crash &lt;on&gt; load", "Open")

	d.Private, d.State = false, "closed"
	out := render(t, IssueListRow(d))
	assertHas(t, out, "Closed")
	assertLacks(t, out, `aria-label="Private"`)
}

func TestRepoListRow(t *testing.T) {
	d := RepoListRowData{
		Owner: "alice", Name: "app", Description: "does things", Private: true, Template: true,
		Role: "Owner", RoleClass: "text-x", Language: "Go", LangColor: "#00ADD8", Time: "Updated 2h ago",
		Topics: []string{"cli"}, ShowStats: true, Stars: 3, Forks: 1, Commits: 12,
	}
	assertHas(t, render(t, RepoListRow(d)),
		`href="/alice/app"`, "does things", "Private", "Template", "Owner", "Go", "Updated 2h ago", "cli",
		`title="3 stars"`, `title="1 fork"`, `title="12 commits"`)

	out := render(t, RepoListRow(RepoListRowData{Owner: "alice", Name: "app"}))
	assertHas(t, out, "Public")
	assertLacks(t, out, "Private", "Template", "Archived", `title="0 stars"`, "commit")
}

func TestPersonListRow(t *testing.T) {
	assertHas(t, render(t, PersonListRow(PersonListRowData{Name: "brave-software", Subtitle: "Brave Software", Badge: "Owner"})),
		`href="/brave-software"`, "Brave Software", "Owner")
	assertLacks(t, render(t, PersonListRow(PersonListRowData{Name: "brave-software"})), "<p ")
}

func TestSelectableRows_FillCoversTheCheckbox(t *testing.T) {
	for name, out := range map[string]string{
		"issue": render(t, IssueTableRow(IssueTableRowData{Repo: "o/r", Number: 1, Title: "t", State: "open", SelectID: 7})),
		"pull":  render(t, PullTableRow(PullTableRowData{OwnerName: "o", RepoName: "r", Number: 1, Title: "t", State: "open", SelectID: 7})),
	} {
		li := out[:strings.Index(out, ">")]
		a := out[strings.Index(out, "<a "):]
		a = a[:strings.Index(a, ">")]
		if !strings.Contains(li, "hover:bg-accent") {
			t.Errorf("%s: a selectable row draws its hover on the <li>, so it covers the checkbox: %s", name, li)
		}
		if strings.Contains(a, "hover:bg-accent") {
			t.Errorf("%s: the link must not draw a second fill beside the checkbox: %s", name, a)
		}
	}
}
