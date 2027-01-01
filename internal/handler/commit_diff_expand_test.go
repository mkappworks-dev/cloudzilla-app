package handler_test

import (
	"context"
	"html"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func featureCommit(t *testing.T, code *service.CodeService, r seededRepo) *service.CommitDetail {
	t.Helper()
	sha := code.RefHash(context.Background(), service.FullViewOf(r.owner.name, r.name), plumbing.NewBranchReferenceName("feature"))
	commit, err := code.GetVerifiedCommit(context.Background(), service.FullViewOf(r.owner.name, r.name), sha)
	if err != nil {
		t.Fatalf("read feature's commit: %v", err)
	}
	return commit
}

func commitExpandURL(r seededRepo, commit *service.CommitDetail, change func(url.Values)) string {
	q := url.Values{"layout": {"unified"}, "path": {commit.Files[0].NewPath}, "blob": {commit.Files[0].NewBlob.String()},
		"from": {"34"}, "to": {"60"}, "delta": {"0"}, "dir": {"down"}}
	if change != nil {
		change(q)
	}
	return "/fragments" + r.path + "/commit/" + commit.FullHash + "/expand?" + q.Encode()
}

func TestCommitDiffExpand_FirstAndLastHunkInBothLayouts(t *testing.T) {
	h, r, code := seedExpandPull(t, false)
	commit := featureCommit(t, code, r)
	for _, layout := range []string{"unified", "split"} {
		body := requestAPI(h, http.MethodGet, commitExpandURL(r, commit, func(q url.Values) { q.Set("layout", layout) }), r.owner.token).Body.String()
		if !strings.Contains(body, "line 34") || !strings.Contains(body, "line 53") || strings.Contains(body, "line 54") ||
			strings.Index(body, "diff-expander") < strings.Index(body, "line 53") {
			t.Errorf("%s, below the last hunk: want lines 34-53, then the rest:\n%s", layout, body)
		}
		rest := expandURL.FindStringSubmatch(body)
		if rest == nil || !strings.HasPrefix(rest[1], "/fragments"+r.path+"/commit/"+commit.FullHash+"/expand?") {
			t.Fatalf("%s: the rest doesn't expand through the commit: %v", layout, rest)
		}
		body = requestAPI(h, http.MethodGet, html.UnescapeString(rest[1]), r.owner.token).Body.String()
		if !strings.Contains(body, "line 60") || strings.Contains(body, "diff-expander") {
			t.Errorf("%s: the rest should end at the end of the file:\n%s", layout, body)
		}

		body = requestAPI(h, http.MethodGet, commitExpandURL(r, commit, func(q url.Values) {
			q.Set("layout", layout)
			q.Set("dir", "up")
			q.Set("from", "1")
			q.Set("to", "26")
			q.Set("header", "@@ -27,7 +27,7 @@")
		}), r.owner.token).Body.String()
		if strings.Index(body, "diff-expander") > strings.Index(body, "line 7") || !strings.Contains(body, "line 26") || strings.Contains(body, "line 27") {
			t.Errorf("%s, above the first hunk: want the rest, then lines 7-26:\n%s", layout, body)
		}
	}
}

func TestCommitDiffExpand_RenamedFileNumbersTheOldSideByDelta(t *testing.T) {
	h, r, code := seedExpandPull(t, false)
	ctx, view := context.Background(), service.FullViewOf(r.owner.name, r.name)
	moved := strings.Replace(string(expandFile(nil)), "line 30\n", "line 30\nadded\n", 1)
	if _, err := code.EditFile(ctx, view, "feature", "app.txt", "moved.txt", featureCommit(t, code, r).Files[0].NewBlob.String(), []byte(moved), raceAuthor, "Move"); err != nil {
		t.Fatalf("rename: %v", err)
	}
	commit := featureCommit(t, code, r)
	if f := commit.Files[0]; f.OldPath != "app.txt" || f.NewPath != "moved.txt" {
		t.Fatalf("files = %+v, want one rename", commit.Files)
	}
	body := requestAPI(h, http.MethodGet, commitExpandURL(r, commit, func(q url.Values) {
		q.Set("from", "40")
		q.Set("to", "41")
		q.Set("delta", "1")
		q.Set("dir", "all")
	}), r.owner.token).Body.String()
	if !strings.Contains(body, ">39<") || !strings.Contains(body, ">40<") || !strings.Contains(body, "line 39") {
		t.Errorf("want new line 40 beside old line 39:\n%s", body)
	}
}

func TestCommitDiffExpand_Refusals(t *testing.T) {
	h, r, code := seedExpandPull(t, true)
	commit := featureCommit(t, code, r)
	good := commitExpandURL(r, commit, nil)
	if rr := requestAPI(h, http.MethodGet, good, r.owner.token); rr.Code != http.StatusOK {
		t.Fatalf("expand: %d %s", rr.Code, rr.Body.String())
	}
	stranger := seedSignedInUser(t, testutil.OpenTestDB(t))
	if rr := requestAPI(h, http.MethodGet, good, stranger.token); rr.Code != http.StatusNotFound {
		t.Errorf("a repository the user can't read: %d, want 404", rr.Code)
	}
	if rr := getAnonymous(h, good); rr.Code != http.StatusNotFound {
		t.Errorf("signed out on a private repository: %d, want 404", rr.Code)
	}

	for name, c := range map[string]struct {
		url  string
		code int
	}{
		"another blob": {commitExpandURL(r, commit, func(q url.Values) { q.Set("blob", commit.Files[0].OldBlob.String()) }), http.StatusConflict},
		"past the end": {commitExpandURL(r, commit, func(q url.Values) { q.Set("to", "99"); q.Set("dir", "all") }), http.StatusBadRequest},
		"line 0":       {commitExpandURL(r, commit, func(q url.Values) { q.Set("from", "0") }), http.StatusBadRequest},
		"missing path": {commitExpandURL(r, commit, func(q url.Values) { q.Set("path", "gone.txt") }), http.StatusNotFound},
		"short SHA":    {strings.Replace(good, commit.FullHash, commit.FullHash[:12], 1), http.StatusNotFound},
		"branch":       {strings.Replace(good, commit.FullHash, "feature", 1), http.StatusNotFound},
		"missing SHA":  {strings.Replace(good, commit.FullHash, strings.Repeat("e", 40), 1), http.StatusNotFound},
	} {
		if rr := requestAPI(h, http.MethodGet, c.url, r.owner.token); rr.Code != c.code {
			t.Errorf("%s: %d, want %d: %s", name, rr.Code, c.code, rr.Body.String())
		}
	}
}
