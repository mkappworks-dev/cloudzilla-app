package handler_test

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestCICaches_ManagerSeesAndDeletesThem(t *testing.T) {
	e := newActionsEnv(t)
	root := t.TempDir()
	backend, err := storage.NewLocal(root)
	if err != nil {
		t.Fatal(err)
	}
	e.svcs.WithStorage(backend)
	seed := func(repoID int64, scope, key string, size int64) (id int64) {
		t.Helper()
		object := fmt.Sprintf("ci/cache/repo/%d/%s.tar.gz", repoID, testutil.UniqueSuffix(t))
		if err := backend.Put(context.Background(), object, strings.NewReader("x"), 1); err != nil {
			t.Fatal(err)
		}
		if err := e.db.QueryRow(`INSERT INTO ci_caches (repo_id, scope, key, version, size, sha256, storage_key) VALUES ($1, $2, $3, 'v', $4, '', $5) RETURNING id`,
			repoID, scope, key, size, object).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	objects := func() (n int) {
		t.Helper()
		rows, err := filepath.Glob(filepath.Join(root, "ci", "cache", "repo", fmt.Sprint(e.r.id), "*"))
		if err != nil {
			t.Fatal(err)
		}
		return len(rows)
	}
	page := func() string { return e.get(t, e.r.path+"/settings", e.r.owner.token, http.StatusOK) }
	mustContain(t, page(), `id="caches-card"`, "No caches yet.", "0 B</span>", "of 5 GiB used", "has used for 7 days")
	mustNotContain(t, page(), "Delete all caches?")

	first := seed(e.r.id, "refs/heads/main", "go-<b>1", 3<<29)
	seed(e.r.id, "refs/pull/12/head", "go-pull", 10)
	seed(e.r.id, "refs/tags/v1", "go-tag", 10)
	suffix := testutil.UniqueSuffix(t)
	stranger := seed(testutil.SeedRepo(t, e.db, e.r.owner.id, e.r.owner.name, suffix), "refs/heads/main", "theirs", 10)
	mustContain(t, page(), "go-&lt;b&gt;1", "1.5 GiB</span>", "Delete all caches?", "Pull request #12", e.r.path+"/pulls/12", "v1</span>")
	mustNotContain(t, page(), "theirs", "Showing the")

	one := func(id int64) string { return fmt.Sprintf("%s/settings/caches/%d/delete", e.r.path, id) }
	all := e.r.path + "/settings/caches/delete"
	for _, path := range []string{one(first), all} {
		for name, token := range map[string]string{"writer": e.writer.token, "reader": e.reader.token} {
			if rr := e.req(http.MethodPost, path, token, nil); rr.Code != http.StatusForbidden {
				t.Errorf("%s POST %s = %d", name, path, rr.Code)
			}
		}
	}
	for _, path := range []string{one(stranger), e.r.path + "/settings/caches/x/delete"} {
		if rr := e.req(http.MethodPost, path, e.r.owner.token, nil); rr.Code != http.StatusNotFound {
			t.Errorf("POST %s = %d, want 404", path, rr.Code)
		}
	}
	if n := objects(); n != 3 {
		t.Fatalf("objects = %d", n)
	}

	rr := e.req(http.MethodPost, one(first), e.r.owner.token, nil)
	if rr.Code != http.StatusOK || objects() != 2 {
		t.Fatalf("delete = %d with %d objects left", rr.Code, objects())
	}
	mustContain(t, rr.Body.String(), `id="caches-card"`, "go-pull")
	mustNotContain(t, rr.Body.String(), "go-&lt;b&gt;1")

	for i := range 60 {
		seed(e.r.id, "refs/heads/main", fmt.Sprintf("many-%d", i), 1)
	}
	mustContain(t, page(), "Showing the 50 most recently used of 62.")
	rr = e.req(http.MethodPost, all, e.r.owner.token, nil)
	if rr.Code != http.StatusOK || objects() != 0 {
		t.Fatalf("delete all = %d with %d objects left", rr.Code, objects())
	}
	mustContain(t, rr.Body.String(), "No caches yet.")
	var left int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM ci_caches WHERE id = $1`, stranger).Scan(&left); err != nil || left != 1 {
		t.Errorf("another repository's cache: %d rows, %v", left, err)
	}
}

func TestCICaches_OffStateSaysWhy(t *testing.T) {
	e := newCIPushEnvWith(t, func(c *config.Config) { c.CI.MaxCacheBytesPerRepo = 0 })
	a := &actionsEnv{runnerEnv: &runnerEnv{ciPushEnv: e}}
	page := a.get(t, e.r.path+"/settings", e.r.owner.token, http.StatusOK)
	mustContain(t, page, "Caching is off on this Instance", "ci.max_cache_bytes_per_repo")
	mustNotContain(t, page, "of 0 B used")
}
