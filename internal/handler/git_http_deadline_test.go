package handler_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	gitconfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing/object"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// Each request starts only after the server's 1 s deadlines have passed, so it succeeds only if the handler lifts them.
func TestGitHTTP_OutlivesServerDeadlines(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	h := newAPIRouterAt(t, db, reposRoot)
	r := seedRaceRepo(t, db, reposRoot)

	late := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		time.Sleep(1200 * time.Millisecond)
		h.ServeHTTP(w, req)
	})
	srv := httptest.NewUnstartedServer(late)
	srv.Config.ReadTimeout = time.Second
	srv.Config.WriteTimeout = time.Second
	srv.Start()
	t.Cleanup(srv.Close)

	auth := &githttp.TokenAuth{Token: r.owner.token}
	work, err := gogit.PlainClone(t.TempDir(), false, &gogit.CloneOptions{
		URL: srv.URL + r.path + ".git", Auth: auth, ReferenceName: mainRef, SingleBranch: true,
	})
	if err != nil {
		t.Fatalf("clone: %v", err)
	}
	wt, err := work.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Commit("late push", &gogit.CommitOptions{
		AllowEmptyCommits: true,
		Author:            &object.Signature{Name: "t", Email: "t@example.test", When: time.Now()},
	}); err != nil {
		t.Fatal(err)
	}
	if err := work.Push(&gogit.PushOptions{
		Auth:     auth,
		RefSpecs: []gitconfig.RefSpec{"refs/heads/main:refs/heads/main"},
	}); err != nil {
		t.Fatalf("push: %v", err)
	}

	req, _ := http.NewRequest(http.MethodGet, srv.URL+r.path+"/archive/main.zip", nil)
	req.Header.Set("Authorization", "Bearer "+r.owner.token)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("archive: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK || !strings.HasPrefix(string(body), "PK") {
		t.Fatalf("archive: %d, %d bytes, %v", resp.StatusCode, len(body), err)
	}
}
