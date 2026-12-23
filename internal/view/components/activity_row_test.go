package components

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

func TestActivityRow_PROpened(t *testing.T) {
	var buf bytes.Buffer
	err := ActivityRow(ActivityRowData{
		Kind:     "pr_opened",
		Actor:    "alice",
		RepoName: "acme/foo",
		Ref:      "#42",
		RefURL:   "/acme/foo/pulls/42",
		Title:    "feat: do thing",
		When:     "2h ago",
	}).Render(context.Background(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	s := buf.String()

	for _, want := range []string{
		"alice",
		"/alice",
		"opened",
		"#42",
		"/acme/foo/pulls/42",
		"acme/foo",
		"feat: do thing",
		"2h ago",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in output", want)
		}
	}
}

func TestActivityRow_Push(t *testing.T) {
	var buf bytes.Buffer
	err := ActivityRow(ActivityRowData{
		Kind:        "push",
		Actor:       "malith",
		RepoName:    "acme/foo",
		Branch:      "main",
		CommitTotal: 3,
		Commits: []CommitLine{
			{SHA: "420b44b", Message: "fix: align byline"},
			{SHA: "04992f6", Message: "fix: tighten density"},
		},
		When: "5h ago",
	}).Render(context.Background(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	s := buf.String()

	for _, want := range []string{
		"pushed",
		"3 commits",
		"main",
		"420b44b",
		"fix: align byline",
		"and 2 more commits",
		"acme/foo",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in output", want)
		}
	}
	if strings.Contains(s, "#") {
		t.Errorf("push row should carry no issue ref")
	}
}

func TestActivityRow_Comment(t *testing.T) {
	var buf bytes.Buffer
	err := ActivityRow(ActivityRowData{
		Kind:     "comment",
		Actor:    "daisy",
		RepoName: "acme/foo",
		Ref:      "#327",
		RefURL:   "/acme/foo/pulls/327",
		Quote:    "Worth profiling before merge.",
		When:     "20h ago",
	}).Render(context.Background(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	s := buf.String()

	for _, want := range []string{
		"commented on",
		"#327",
		"/acme/foo/pulls/327",
		"<blockquote",
		"Worth profiling before merge.",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in output", want)
		}
	}
}

func TestActivityRow_Star(t *testing.T) {
	var buf bytes.Buffer
	err := ActivityRow(ActivityRowData{
		Kind:     "star",
		Actor:    "priya",
		RepoName: "acme/bar",
		When:     "2d ago",
	}).Render(context.Background(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	s := buf.String()

	if !strings.Contains(s, "priya") {
		t.Errorf("missing actor in output")
	}
	if !strings.Contains(s, "starred") {
		t.Errorf("missing verb in output")
	}
	if !strings.Contains(s, "acme/bar") {
		t.Errorf("missing repo name in output")
	}
	if strings.Contains(s, " in ") {
		t.Errorf("star row reads \"starred in\"; want \"starred acme/bar\"")
	}
	if strings.Contains(s, `href=""`) {
		t.Errorf("unexpected empty href in output")
	}
	if strings.Contains(s, "#") {
		t.Errorf("unexpected # ref in star row")
	}
}

func TestActivityRow_ActorAvatarUsesSharedInitialsAndUploadedImage(t *testing.T) {
	row := ActivityRowData{Kind: "star", Actor: "siteadmin", RepoName: "acme/foo", When: "1d ago"}
	var buf bytes.Buffer
	if err := ActivityRow(row).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	if s := buf.String(); !strings.Contains(s, ">S</span>") || strings.Contains(s, "<img") {
		t.Errorf("want initials S and no image, got %s", s)
	}

	buf.Reset()
	ctx := WithAvatarKeys(context.Background(), map[string]string{"siteadmin": testKey})
	if err := ActivityRow(row).Render(ctx, &buf); err != nil {
		t.Fatal(err)
	}
	if s := buf.String(); !strings.Contains(s, `src="/`+testKey+`"`) {
		t.Errorf("want the uploaded avatar, got %s", s)
	}
}

func TestActivityRow_GroupedPush(t *testing.T) {
	var buf bytes.Buffer
	err := ActivityRow(ActivityRowData{
		Kind: "push", Actor: "mk", RepoName: "acme/foo", Branch: "main",
		CommitTotal: 5, Grouped: true,
		Commits: []CommitLine{{SHA: "abc1234", Message: "newest title"}},
	}).Render(context.Background(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	s := buf.String()
	if !strings.Contains(s, "5 commits") || !strings.Contains(s, "newest title") {
		t.Errorf("missing count or title in %s", s)
	}
	if !strings.Contains(s, "and 4 more commits") {
		t.Errorf("grouped row should count the commits it leaves out: %s", s)
	}
}

func TestActivityRow_SinglePushSingular(t *testing.T) {
	var buf bytes.Buffer
	if err := ActivityRow(ActivityRowData{Kind: "push", Actor: "mk", Branch: "main", CommitTotal: 1}).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	if s := buf.String(); !strings.Contains(s, "1 commit<") {
		t.Errorf("want singular, got %s", s)
	}
}

func TestActivityRow_CountShownForFoldedRun(t *testing.T) {
	var buf bytes.Buffer
	if err := ActivityRow(ActivityRowData{Kind: "star", Actor: "mk", RepoName: "acme/w", Count: 9, WhenTitle: "Since 1 Jan"}).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	if out := buf.String(); !strings.Contains(out, "9 times") || !strings.Contains(out, `title="Since 1 Jan"`) {
		t.Errorf("missing count or tooltip:\n%s", out)
	}
}

func TestCompactActivityRow_ShortVerbAndEscapedTitle(t *testing.T) {
	var buf bytes.Buffer
	if err := CompactActivityRow(ActivityRowData{
		Kind: "pr_merged", Actor: "mk", RepoName: "acme/w", Ref: "#7", RefURL: "/acme/w/pulls/7", Title: "fix <b> tags",
		At: time.Now().Add(-3 * time.Hour), When: "3 hours ago",
	}).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{" merged</span>", "#7", "fix &lt;b&gt; tags", ">3h</span>", ">3 hours ago</span>"} {
		if !strings.Contains(out, want) {
			t.Errorf("compact row lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "pull request") {
		t.Error("the icon already says pull request")
	}
}
