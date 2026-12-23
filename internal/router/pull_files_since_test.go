package router_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func TestPullFiles_OnlyWhatChangedSinceTheReview(t *testing.T) {
	e := newGitMetaEnv(t)
	author := service.GitAuthor{Name: e.owner.name, Email: "a@test.invalid"}
	numbered := func(edits map[int]string) string {
		var b strings.Builder
		for i := 1; i <= 30; i++ {
			line := fmt.Sprintf("line %d", i)
			if edits[i] != "" {
				line = edits[i]
			}
			b.WriteString(line + "\n")
		}
		return b.String()
	}
	pullID, n := e.seedPull(t, "change", "open")
	commit := func(branch, path, src string) {
		t.Helper()
		if _, err := e.svc.Code.CommitFile(t.Context(), e.owner.name, e.repoName, branch, path, []byte(src), author, "edit "+path); err != nil {
			t.Fatal(err)
		}
		if branch == "feature" {
			head, _, err := e.svc.Code.ResolveRef(t.Context(), e.owner.name, e.repoName, branch)
			if err != nil {
				t.Fatal(err)
			}
			testutil.Exec(t, e.db, `UPDATE pull_requests SET head_sha = $1 WHERE id = $2`, head.Hash.String(), pullID)
		}
	}
	for _, path := range []string{"a.txt", "gone.txt", "keep.txt"} {
		commit("main", path, numbered(nil))
	}
	if err := e.svc.Code.CreateBranch(t.Context(), e.owner.name, e.repoName, "feature", "main"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"a.txt", "gone.txt", "keep.txt"} {
		commit("feature", path, numbered(map[int]string{2: "reviewed"}))
	}
	files := func(query, token string) string {
		t.Helper()
		return e.pagesBody(t, fmt.Sprintf("/pulls/%d/files%s", n, query), token)
	}
	section := regexp.MustCompile(`<section[^>]*data-path="([^"]+)"`)
	listed := func(page string) string {
		var paths []string
		for _, m := range section.FindAllStringSubmatch(page, -1) {
			paths = append(paths, m[1])
		}
		return strings.Join(paths, " ")
	}
	wholeDiff := func(name, token string) {
		t.Helper()
		for _, query := range []string{"", "?show=changed", "?show=files"} {
			page := files(query, token)
			if got := listed(page); got != "a.txt gone.txt keep.txt" && got != "a.txt keep.txt" {
				t.Errorf("%s, %q lists %q", name, query, got)
			}
			if strings.Contains(page, `id="diff-since"`) || strings.Contains(page, "data-since-note") {
				t.Errorf("%s, %q offers the filter", name, query)
			}
		}
	}

	wholeDiff("no review", e.writer.token)
	if _, err := e.svc.PullReview.SubmitReview(t.Context(), e.owner.name, e.repoName, n, e.writer.id, e.writer.name, "approved", "", ""); err != nil {
		t.Fatal(err)
	}
	wholeDiff("up to date", e.writer.token)
	e.lineComment(t, n, e.outsider.token, `{"path":"a.txt","line":2,"body":"ON THE REVIEWED LINE"}`)

	commit("feature", "a.txt", numbered(map[int]string{2: "reviewed", 25: "pushed"}))
	commit("feature", "gone.txt", numbered(nil))
	e.lineComment(t, n, e.outsider.token, `{"path":"a.txt","line":25,"body":"ON THE PUSHED LINE"}`)

	for _, tab := range []string{"", "/conversation", "/commits", "/checks", "/files", "/files?show=changed", "/files?show=files"} {
		if page := e.pagesBody(t, fmt.Sprintf("/pulls/%d%s", n, tab), e.writer.token); !strings.Contains(page, "2 changed") {
			t.Errorf("tab %q doesn't count 2 changed files", tab)
		}
	}

	button := func(side, path string, line int) string {
		return `hx-target="#` + view.LineCommentFormID(view.LineCommentKey{Side: side, Path: path, Line: line}) + `"`
	}
	page := files("?show=changed", e.writer.token)
	if got := listed(page); got != "a.txt gone.txt" {
		t.Errorf("only new changes lists %q", got)
	}
	for text, want := range map[string]bool{
		"ON THE PUSHED LINE":                          true,
		"ON THE REVIEWED LINE":                        false,
		"1 conversation is on lines not shown here.":  true,
		"This file is no longer in the pull request.": true,
		"No longer changed":                           true,
		"/files?show=files#":                          true,
		button("right", "a.txt", 25):                  true,
		button("left", "a.txt", 25):                   false,
		button("right", "gone.txt", 2):                false,
	} {
		if got := strings.Contains(page, text); got != want {
			t.Errorf("only new changes contains %q = %v, want %v", text, got, want)
		}
	}
	if got := tabCount(page, "Files"); got != "2" {
		t.Errorf("the tab counts %q files of the whole diff, want 2", got)
	}

	page = files("?show=files", e.writer.token)
	if got := listed(page); got != "a.txt keep.txt" {
		t.Errorf("whole files lists %q", got)
	}
	for _, text := range []string{"ON THE REVIEWED LINE", "ON THE PUSHED LINE", "See what was undone", "data-only"} {
		if !strings.Contains(page, text) {
			t.Errorf("whole files is missing %q", text)
		}
	}

	wholeDiff("author", e.owner.token)
	wholeDiff("signed out", "")
	testutil.Exec(t, e.db, `UPDATE pull_reviews SET reviewed_sha = $1 WHERE pull_id = $2`, strings.Repeat("a", 40), pullID)
	wholeDiff("unreadable commit", e.writer.token)
}
