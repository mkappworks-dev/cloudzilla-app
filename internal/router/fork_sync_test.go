package router_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type forkSyncEnv struct {
	forkEnv
	fork     *model.Repository
	userTok  string
	otherTok string
	otherID  int64
}

func newForkSyncEnv(t *testing.T) forkSyncEnv {
	t.Helper()
	e := newForkEnv(t, config.SMTPConfig{})
	fork, err := e.svc.Repo.Fork(context.Background(), e.owner, "src", e.userID, e.user, service.ForkOptions{})
	if err != nil {
		t.Fatalf("fork: %v", err)
	}
	s := forkSyncEnv{forkEnv: e, fork: fork, userTok: makeJWT(t, e.userID, e.user)}
	s.otherID = testutil.SeedUser(t, e.db, testutil.UniqueSuffix(t))
	s.otherTok = makeJWT(t, s.otherID, "other")
	s.landUpstream(t, "up.txt")
	return s
}

func (s forkSyncEnv) landUpstream(t *testing.T, path string) {
	t.Helper()
	author := service.GitAuthor{Name: "Up", Email: "up@example.test"}
	if _, err := s.svc.Code.CommitFile(context.Background(), service.FullViewOf(s.owner, "src"), "main", path, []byte("x\n"), author, "add "+path); err != nil {
		t.Fatalf("upstream commit: %v", err)
	}
}

func (s forkSyncEnv) home(tok string) string {
	req := httptest.NewRequest(http.MethodGet, "/"+s.user+"/src", nil)
	if tok != "" {
		req.AddCookie(&http.Cookie{Name: "cz_token", Value: tok})
	}
	return serve(s.h, req).Body.String()
}

func (s forkSyncEnv) sync(tok string) *httptest.ResponseRecorder {
	return postForm(s.h, "/"+s.user+"/src/sync-fork", url.Values{}, &http.Cookie{Name: "cz_token", Value: tok})
}

func (s forkSyncEnv) forkTip(t *testing.T) string {
	t.Helper()
	c, _, err := s.svc.Code.ResolveRef(context.Background(), service.FullViewOf(s.user, "src"), "main")
	if err != nil {
		t.Fatal(err)
	}
	return c.Hash.String()
}

func TestForkSync_HomeShowsBehindAndSyncFastForwards(t *testing.T) {
	s := newForkSyncEnv(t)

	body := s.home(s.userTok)
	for _, want := range []string{"This branch is 1 commit behind", s.owner + "/src:main", `action="/` + s.user + `/src/sync-fork"`, "Sync fork"} {
		if !strings.Contains(body, want) {
			t.Errorf("fork home lacks %q", want)
		}
	}
	if strings.Contains(s.home(""), "Sync fork") {
		t.Error("a signed-out viewer is offered the sync button")
	}
	if strings.Contains(s.home(s.otherTok), "Sync fork") {
		t.Error("a viewer without write access is offered the sync button")
	}

	rr := s.sync(s.userTok)
	if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/"+s.user+"/src" {
		t.Fatalf("got %d to %q, want 303 back to the fork", rr.Code, rr.Header().Get("Location"))
	}
	up, _, _ := s.svc.Code.ResolveRef(context.Background(), service.FullViewOf(s.owner, "src"), "main")
	if s.forkTip(t) != up.Hash.String() {
		t.Error("the fork's main is not the parent's tip")
	}
	if body := s.home(s.userTok); !strings.Contains(body, "This branch is up to date with") || strings.Contains(body, "Sync fork") {
		t.Error("the strip still offers a sync after it")
	}
	if rr := s.sync(s.userTok); rr.Code != http.StatusConflict {
		t.Errorf("second sync: got %d, want 409", rr.Code)
	}
}

func TestForkSync_HTMXRefreshesTheHome(t *testing.T) {
	s := newForkSyncEnv(t)
	req := httptest.NewRequest(http.MethodPost, "/"+s.user+"/src/sync-fork", strings.NewReader(""))
	req.Header.Set("HX-Request", "true")
	req.Header.Set("HX-Current-URL", "http://example.test/"+s.user+"/src")
	req.Header.Set("X-CSRF-Token", testCSRF)
	rr := serve(s.h, req, &http.Cookie{Name: "cz_token", Value: s.userTok}, &http.Cookie{Name: "csrf_token", Value: testCSRF})
	if rr.Code != http.StatusNoContent || rr.Header().Get("HX-Redirect") != "/"+s.user+"/src" {
		t.Fatalf("got %d %v, want 204 with HX-Redirect to the fork", rr.Code, rr.Header())
	}
}

func TestForkSync_RefusesAWriterlessViewer(t *testing.T) {
	s := newForkSyncEnv(t)
	before := s.forkTip(t)
	if rr := s.sync(s.otherTok); rr.Code != http.StatusForbidden {
		t.Errorf("got %d, want 403", rr.Code)
	}
	if s.forkTip(t) != before {
		t.Error("a refused sync moved the fork")
	}
}

func TestForkSync_BranchProtectionRefuses(t *testing.T) {
	s := newForkSyncEnv(t)
	if err := s.svc.BranchProtection.Create(context.Background(), &model.BranchProtection{RepoID: s.fork.ID, Pattern: "main", RequirePullRequest: true}); err != nil {
		t.Fatal(err)
	}
	before := s.forkTip(t)
	if rr := s.sync(s.userTok); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("got %d %s, want 422", rr.Code, rr.Body)
	}
	if s.forkTip(t) != before {
		t.Error("a refused sync moved the fork")
	}
}

func TestForkSync_ConflictIsRefused(t *testing.T) {
	s := newForkSyncEnv(t)
	author := service.GitAuthor{Name: "Fork", Email: "fork@example.test"}
	if _, err := s.svc.Code.CommitFile(context.Background(), service.FullViewOf(s.user, "src"), "main", "up.txt", []byte("mine\n"), author, "own up.txt"); err != nil {
		t.Fatal(err)
	}
	before := s.forkTip(t)
	if rr := s.sync(s.userTok); rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), "can't sync") {
		t.Errorf("got %d %s, want 422 naming the conflict", rr.Code, rr.Body)
	}
	if s.forkTip(t) != before {
		t.Error("a conflicting sync moved the fork")
	}
	if body := s.home(s.userTok); !strings.Contains(body, "1 commit ahead of, 1 behind") {
		t.Error("the strip lacks the ahead and behind counts")
	}
}

func TestForkSync_StripLinksTheCompareWhenTheForkIsAhead(t *testing.T) {
	s := newForkSyncEnv(t)
	want := "/" + s.owner + "/src/compare/main..." + s.user + "/src:main"
	if body := s.home(s.userTok); strings.Contains(body, want) {
		t.Errorf("a fork with nothing of its own is offered a compare: %s", want)
	}
	author := service.GitAuthor{Name: "Fork", Email: "fork@example.test"}
	if _, err := s.svc.Code.CommitFile(context.Background(), service.FullViewOf(s.user, "src"), "main", "mine.txt", []byte("mine\n"), author, "own commit"); err != nil {
		t.Fatal(err)
	}
	body := s.home(s.userTok)
	if !strings.Contains(body, `href="`+want+`"`) {
		t.Errorf("the strip lacks a Compare link to %s", want)
	}
}

func TestForkSync_NoStripWithoutAReadableParent(t *testing.T) {
	s := newForkSyncEnv(t)
	if !strings.Contains(s.home(s.userTok), `id="fork-sync"`) {
		t.Fatal("no strip while the parent is public")
	}
	if _, err := s.db.Exec(`UPDATE repositories SET private = true WHERE id = $1`, *s.fork.ForkOfID); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(s.home(s.userTok), `id="fork-sync"`) {
		t.Error("strip shown for a private parent the viewer can't read")
	}
	if rr := s.sync(s.userTok); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("sync with a private parent: got %d, want 422", rr.Code)
	}
	if _, err := s.db.Exec(`UPDATE repositories SET private = false, deleted_at = now() WHERE id = $1`, *s.fork.ForkOfID); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(s.home(s.userTok), `id="fork-sync"`) {
		t.Error("strip shown for a deleted parent")
	}
}

func TestForkSync_RequiredSignaturesRefuseTheParentsUnsignedCommits(t *testing.T) {
	for _, merge := range []bool{false, true} {
		name := "fast-forward"
		if merge {
			name = "merge"
		}
		t.Run(name, func(t *testing.T) {
			s := newForkSyncEnv(t)
			if merge {
				author := service.GitAuthor{Name: "Fork", Email: "fork@example.test"}
				if _, err := s.svc.Code.CommitFile(context.Background(), service.FullViewOf(s.user, "src"), "main", "own.txt", []byte("mine\n"), author, "own"); err != nil {
					t.Fatal(err)
				}
			}
			rule := &model.BranchProtection{RepoID: s.fork.ID, Pattern: "main", RequireSignedCommits: true}
			if err := s.svc.BranchProtection.Create(context.Background(), rule); err != nil {
				t.Fatal(err)
			}
			before := s.forkTip(t)
			if rr := s.sync(s.userTok); rr.Code != http.StatusUnprocessableEntity {
				t.Errorf("got %d %s, want 422", rr.Code, rr.Body)
			}
			if s.forkTip(t) != before {
				t.Error("a refused sync moved the fork")
			}
		})
	}
}
