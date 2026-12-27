package router_test

import (
	"fmt"
	"html"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestPullFiles_CommitRange(t *testing.T) {
	e := newGitMetaEnv(t)
	author := service.GitAuthor{Name: e.owner.name, Email: "a@test.invalid"}
	pullID, n := e.seedPull(t, "change", "open")
	text := func(line2, line60 string) string {
		var b strings.Builder
		for i := 1; i <= 90; i++ {
			switch i {
			case 2:
				b.WriteString(line2 + "\n")
			case 60:
				b.WriteString(line60 + "\n")
			default:
				fmt.Fprintf(&b, "line %d\n", i)
			}
		}
		return b.String()
	}
	commit := func(branch, path, src string) string {
		t.Helper()
		if _, err := e.svc.Code.CommitFile(t.Context(), service.FullViewOf(e.owner.name, e.repoName), branch, path, []byte(src), author, "edit "+path); err != nil {
			t.Fatal(err)
		}
		head, _, err := e.svc.Code.ResolveRef(t.Context(), service.FullViewOf(e.owner.name, e.repoName), branch)
		if err != nil {
			t.Fatal(err)
		}
		if branch == "feature" {
			testutil.Exec(t, e.db, `UPDATE pull_requests SET head_sha = $1 WHERE id = $2`, head.Hash.String(), pullID)
		}
		return head.Hash.String()
	}
	commit("main", "a.txt", text("two", "sixty"))
	if err := e.svc.Code.CreateBranch(t.Context(), service.FullViewOf(e.owner.name, e.repoName), "feature", "main"); err != nil {
		t.Fatal(err)
	}
	first := commit("feature", "a.txt", text("FIRST", "sixty"))
	second := commit("feature", "b.txt", "SECOND\n")
	third := commit("feature", "a.txt", text("FIRST", "THIRD"))
	commit("main", "main-only.txt", "x\n")
	e.lineComment(t, n, e.outsider.token, `{"path":"a.txt","line":2,"body":"ON THE FIRST COMMIT"}`)
	e.lineComment(t, n, e.outsider.token, `{"path":"a.txt","line":60,"body":"ON THE THIRD COMMIT"}`)

	section := regexp.MustCompile(`<section[^>]*data-path="([^"]+)"`)
	const oldNote = "Comments and Viewed marks belong to the latest version"
	for name, tc := range map[string]struct {
		query, files string
		has, lacks   []string
	}{
		"all": {"", "a.txt b.txt",
			[]string{"FIRST", "THIRD", "ON THE FIRST COMMIT", "diff-viewed-box"}, []string{`id="diff-range-strip"`}},
		"first commit": {"?to=" + first, "a.txt",
			[]string{"FIRST", "Only what", oldNote, "/blob/" + first + "/a.txt"}, []string{"THIRD", "ON THE FIRST COMMIT", "diff-viewed-box"}},
		"middle commit": {"?from=" + first + "&to=" + second, "b.txt",
			[]string{"SECOND", "Only what", oldNote}, nil},
		"latest commit": {"?from=" + second + "&to=" + third, "a.txt",
			[]string{"THIRD", "Only what", "ON THE THIRD COMMIT", "1 conversation is on lines not shown here."}, []string{oldNote, "ON THE FIRST COMMIT"}},
		"up to the second": {"?to=" + second, "a.txt b.txt",
			[]string{"The pull request as it was at", "</span>, without the 1 commit after it."}, []string{"THIRD", "ON THE FIRST COMMIT"}},
		"two commits": {"?from=" + first + "&to=" + third, "a.txt b.txt",
			[]string{"</span>, up to and including ", "</span>.", "THIRD", "SECOND"}, []string{oldNote}},
		"rewritten": {"?to=" + strings.Repeat("e", 40), "a.txt b.txt",
			[]string{"no longer in this pull request", "ON THE FIRST COMMIT"}, nil},
	} {
		page := e.pagesBody(t, fmt.Sprintf("/pulls/%d/files%s", n, tc.query), e.writer.token)
		var paths []string
		for _, m := range section.FindAllStringSubmatch(page, -1) {
			paths = append(paths, m[1])
		}
		if got := strings.Join(paths, " "); got != tc.files {
			t.Errorf("%s lists %q, want %q", name, got, tc.files)
		}
		for _, s := range tc.has {
			if !strings.Contains(page, s) {
				t.Errorf("%s is missing %q", name, s)
			}
		}
		for _, s := range tc.lacks {
			if strings.Contains(page, s) {
				t.Errorf("%s contains %q", name, s)
			}
		}
	}

	page := e.pagesBody(t, fmt.Sprintf("/pulls/%d/files?to=%s", n, first), e.writer.token)
	expander := html.UnescapeString(regexp.MustCompile(`/fragments/[^"]*/expand\?[^"]*`).FindString(page))
	expand := func(target string) int {
		return e.do(t, metaReq{method: http.MethodGet, target: target, token: e.writer.token}).Code
	}
	if got := expand(expander); !strings.Contains(expander, "at="+first) || got != http.StatusOK {
		t.Errorf("expanding %q: %d", expander, got)
	}
	if got := expand(strings.Replace(expander, first, strings.Repeat("e", 40), 1)); got != http.StatusNotFound {
		t.Errorf("expanding at a commit outside the pull request: %d, want 404", got)
	}
}
