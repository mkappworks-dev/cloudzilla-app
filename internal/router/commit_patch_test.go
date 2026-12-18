package router_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// newPatchRepo is a public repo whose main tip adds page.html on top of the README commit.
func newPatchRepo(t *testing.T) (h http.Handler, commitPath, sha string) {
	t.Helper()
	h, svc, db := newVerificationRouter(t, config.SMTPConfig{})
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	owner := "testuser_" + suffix
	if _, err := svc.Repo.Create(context.Background(), ownerID, owner, "src", "", false, service.RepoInitOptions{AddREADME: true}); err != nil {
		t.Fatalf("create repo: %v", err)
	}
	author := service.GitAuthor{Name: "Tester", Email: "tester@example.com"}
	if _, err := svc.Code.CommitFile(context.Background(), owner, "src", "main", "page.html", []byte("<script>alert(1)</script>\n"), author, "Add page"); err != nil {
		t.Fatalf("commit page.html: %v", err)
	}
	tip, _, err := svc.Code.ResolveRef(context.Background(), owner, "src", "main")
	if err != nil {
		t.Fatalf("resolve main: %v", err)
	}
	return h, "/" + owner + "/src/commit/", tip.Hash.String()
}

func TestRawCommitPatch_DownloadsSandboxedAttachment(t *testing.T) {
	h, commit, sha := newPatchRepo(t)

	for _, tc := range []struct{ ext, start string }{
		{".patch", "From " + sha + " Mon Sep 17 00:00:00 2001\n"},
		{".diff", "diff --git a/page.html b/page.html\n"},
	} {
		t.Run(tc.ext, func(t *testing.T) {
			rr := serve(h, httptest.NewRequest(http.MethodGet, commit+sha+tc.ext, nil))

			if rr.Code != http.StatusOK {
				t.Fatalf("got %d, want 200: %s", rr.Code, rr.Body.String())
			}
			for name, want := range map[string]string{
				"Content-Type":            "text/plain; charset=utf-8",
				"Content-Disposition":     `attachment; filename="src-` + sha[:7] + tc.ext + `"`,
				"X-Content-Type-Options":  "nosniff",
				"Content-Security-Policy": "default-src 'none'; sandbox",
			} {
				if got := rr.Header().Get(name); got != want {
					t.Errorf("%s = %q, want %q", name, got, want)
				}
			}
			body := rr.Body.String()
			if !strings.HasPrefix(body, tc.start) || !strings.Contains(body, "+<script>alert(1)</script>\n") {
				t.Errorf("body:\n%s", body)
			}
		})
	}
}

func TestRawCommitPatch_NotFound(t *testing.T) {
	h, commit, sha := newPatchRepo(t)

	for name, path := range map[string]string{
		"abbreviated sha": commit + sha[:7] + ".patch",
		"unknown sha":     commit + strings.Repeat("ab", 20) + ".diff",
		"unknown repo":    "/nobody_" + testutil.UniqueSuffix(t) + "/src/commit/" + sha + ".patch",
	} {
		t.Run(name, func(t *testing.T) {
			rr := serve(h, httptest.NewRequest(http.MethodGet, path, nil))

			if rr.Code != http.StatusNotFound {
				t.Errorf("got %d, want 404", rr.Code)
			}
			if cd := rr.Header().Get("Content-Disposition"); cd != "" {
				t.Errorf("Content-Disposition = %q on a 404, want none", cd)
			}
		})
	}
}

func TestRawCommitPatch_LeavesTheCommitPageRoute(t *testing.T) {
	h, commit, sha := newPatchRepo(t)

	rr := serve(h, httptest.NewRequest(http.MethodGet, commit+sha, nil))

	if rr.Code != http.StatusOK || !strings.HasPrefix(rr.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("commit page: got %d %q, want 200 text/html", rr.Code, rr.Header().Get("Content-Type"))
	}
	for _, link := range []string{commit + sha + ".patch", commit + sha + ".diff"} {
		if !strings.Contains(rr.Body.String(), `href="`+link+`"`) {
			t.Errorf("commit page has no Download link to %s", link)
		}
	}
}
