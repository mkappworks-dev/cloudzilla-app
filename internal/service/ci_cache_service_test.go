package service_test

import (
	"bytes"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var (
	cacheV1 = strings.Repeat("a", 64)
	cacheV2 = strings.Repeat("b", 64)
)

type cacheEnv struct {
	*ciEnv
	backend *faultBackend
	number  int
}

func newCacheEnv(t *testing.T, tune func(*config.CIConfig)) *cacheEnv {
	t.Helper()
	e := newCIEnv(t, tune)
	local, err := storage.NewLocal(filepath.Join(t.TempDir(), "storage"))
	if err != nil {
		t.Fatal(err)
	}
	fb := &faultBackend{Backend: local, keys: map[string]bool{}}
	e.svcs.WithStorage(fb)
	return &cacheEnv{ciEnv: e, backend: fb}
}

func (e *cacheEnv) tokenFor(event, ref string, pullID *int64) *service.JobToken {
	e.t.Helper()
	e.number++
	tok := &service.JobToken{RepoID: e.repo.ID}
	if err := e.db.QueryRow(
		`INSERT INTO workflow_runs (repo_id, number, workflow_path, workflow_name, workflow_content, event, ref, sha, status, pull_request_id)
		 VALUES ($1, $2, '.cloudzilla/workflows/ci.yml', 'CI', '', $3, $4, $5, 'running', $6) RETURNING id`,
		e.repo.ID, 1000+e.number, event, ref, strings.Repeat("1", 40), pullID).Scan(&tok.RunID); err != nil {
		e.t.Fatal(err)
	}
	return tok
}

func (e *cacheEnv) push(branch string) *service.JobToken {
	return e.tokenFor("push", "refs/heads/"+branch, nil)
}

func (e *cacheEnv) save(tok *service.JobToken, key, body string) bool {
	e.t.Helper()
	_, saved, err := e.svcs.CICache.Save(testCtx, tok, key, cacheV1, -1, strings.NewReader(body))
	if err != nil {
		e.t.Fatalf("save %s: %v", key, err)
	}
	return saved
}

func (e *cacheEnv) restore(tok *service.JobToken, version, key string, restoreKeys ...string) string {
	e.t.Helper()
	_, body, err := e.svcs.CICache.Restore(testCtx, tok, key, restoreKeys, version)
	if errors.Is(err, service.ErrCacheNotFound) {
		return ""
	}
	if err != nil {
		e.t.Fatalf("restore %s: %v", key, err)
	}
	defer func() { _ = body.Close() }()
	b, err := io.ReadAll(body)
	if err != nil {
		e.t.Fatal(err)
	}
	return string(b)
}

func (e *cacheEnv) pull(head, base string) *model.PullRequest {
	e.t.Helper()
	pr := &model.PullRequest{RepoID: e.repo.ID, AuthorID: e.owner.id, Title: "t", State: model.PRStateOpen, HeadBranch: head, BaseBranch: base}
	if err := store.NewPullStore(e.db).Create(testCtx, pr); err != nil {
		e.t.Fatal(err)
	}
	return pr
}

func (e *cacheEnv) wantUse(count int, size int64) {
	e.t.Helper()
	u, _, err := e.svcs.CICache.Listing(testCtx, e.repo.ID, 1)
	if err != nil || u.Count != count || u.Bytes != size {
		e.t.Errorf("use = %+v, %v; want %d caches of %d bytes", u, err, count, size)
	}
	if e.backend.held() != count {
		e.t.Errorf("objects = %d, want %d", e.backend.held(), count)
	}
}

func TestCICache_ForkRunNeitherRestoresNorSaves(t *testing.T) {
	e := newCacheEnv(t, nil)
	e.commit(e.repo, "main", map[string]string{"a.txt": "a"})
	e.save(e.push("main"), "deps", "trusted")
	fork, forkOwner := e.newRepo()
	e.commit(fork, "feature", map[string]string{ciPath: "on: pull_request\njobs:\n  test:\n    runs-on: linux\n    steps:\n      - run: x\n"})
	pr := e.pull("feature", "main")
	e.svcs.WorkflowRun.OnPullRequest(testCtx, e.repo, fork, pr, "opened", forkOwner.id)
	var run model.WorkflowRun
	for _, r := range e.runs() {
		if r.Event == "pull_request" {
			run = r
		}
	}

	refused := func(state string) {
		t.Helper()
		run = e.run(run.Number)
		tok := &service.JobToken{RunID: run.ID, RepoID: e.repo.ID}
		if _, _, err := e.svcs.CICache.Restore(testCtx, tok, "deps", nil, cacheV1); !errors.Is(err, service.ErrCacheFork) {
			t.Errorf("%s (%s): restore = %v", state, run.Status, err)
		}
		if _, _, err := e.svcs.CICache.Save(testCtx, tok, "evil", cacheV1, -1, strings.NewReader("x")); !errors.Is(err, service.ErrCacheFork) {
			t.Errorf("%s (%s): save = %v", state, run.Status, err)
		}
	}
	refused("waiting")
	if err := e.svcs.WorkflowRun.Approve(testCtx, e.repo, run.Number, e.owner.id); err != nil {
		t.Fatal(err)
	}
	refused("approved")
	e.finish(run, "test", model.CIStatusFailure)
	if err := e.svcs.WorkflowRun.Rerun(testCtx, e.repo, run.Number, e.owner.id, false); err != nil {
		t.Fatal(err)
	}
	refused("re-run")
	e.wantUse(1, 7)
}

func TestCICache_Scopes(t *testing.T) {
	e := newCacheEnv(t, nil)
	pr := e.pull("feature", "release")
	prTok := func() *service.JobToken { return e.tokenFor("pull_request", "refs/pull/1/head", &pr.ID) }
	e.save(e.push("main"), "main", "m")
	e.save(e.push("release"), "release", "r")
	e.save(e.push("feature"), "feature", "f")
	e.save(prTok(), "pull", "p")
	e.save(e.tokenFor("push", "refs/tags/v1", nil), "tag", "t")

	for name, tt := range map[string]struct {
		tok  *service.JobToken
		sees string
	}{
		"default branch": {e.push("main"), "main"},
		"branch":         {e.push("feature"), "feature main"},
		"sibling":        {e.push("sibling"), "main"},
		"pull request":   {prTok(), "pull release main"},
		"tag":            {e.tokenFor("push", "refs/tags/v1", nil), "tag main"},
		"schedule":       {e.tokenFor("schedule", "refs/heads/main", nil), "main"},
		"dispatch":       {e.tokenFor("workflow_dispatch", "refs/heads/release", nil), "release main"},
	} {
		for _, key := range []string{"main", "release", "feature", "pull", "tag"} {
			want := strings.Contains(" "+tt.sees+" ", " "+key+" ")
			if got := e.restore(tt.tok, cacheV1, key) != ""; got != want {
				t.Errorf("%s: restores %q = %v, want %v", name, key, got, want)
			}
		}
	}
	other, _ := e.newRepo()
	stranger := &cacheEnv{ciEnv: &ciEnv{t: t, db: e.db, svcs: e.svcs, root: e.root, repo: other}, backend: e.backend}
	if got := stranger.restore(stranger.push("main"), cacheV1, "main"); got != "" {
		t.Errorf("another repository restored %q", got)
	}
}

func TestCICache_PrivateBranchKeepsItsCaches(t *testing.T) {
	e := newCacheEnv(t, nil)
	private := func(id int64) *service.JobToken {
		tok := e.push("quiet")
		if _, err := e.db.Exec(`UPDATE workflow_runs SET list_id = $1 WHERE id = $2`, id, tok.RunID); err != nil {
			t.Fatal(err)
		}
		return tok
	}
	var list int64
	if err := e.db.QueryRow(`INSERT INTO invite_lists (repo_id, created_by) VALUES ($1, $2) RETURNING id`, e.repo.ID, e.owner.id).Scan(&list); err != nil {
		t.Fatal(err)
	}
	e.save(e.push("main"), "main", "m")
	e.save(private(list), "deps", "secret")

	if got := e.restore(private(list), cacheV1, "deps"); got != "secret" {
		t.Errorf("the branch's next run restored %q, want its own cache", got)
	}
	if got := e.restore(private(list), cacheV1, "main"); got != "m" {
		t.Errorf("the private branch restored %q from the default branch, want m", got)
	}
	if got := e.restore(e.push("quiet"), cacheV1, "deps"); got != "" {
		t.Errorf("a visible branch of the same name restored %q", got)
	}
	pr := e.pull("feature", "quiet")
	if got := e.restore(e.tokenFor("pull_request", "refs/pull/1/head", &pr.ID), cacheV1, "deps"); got != "" {
		t.Errorf("a pull request into a visible branch of the same name restored %q", got)
	}
}

func TestCICache_KeyOrder(t *testing.T) {
	e := newCacheEnv(t, nil)
	tok := e.push("main")
	for i, key := range []string{"go-old", "go-new", "node-1", "go_x"} {
		e.save(tok, key, key)
		e.exec(`UPDATE ci_caches SET created_at = NOW() - INTERVAL '1 hour' * $1 WHERE repo_id = $2 AND key = $3`, 10-i, e.repo.ID, key)
	}
	for _, tt := range []struct {
		name, version, key, want string
		restore                  []string
	}{
		{"exact beats a newer prefix match", cacheV1, "go-old", "go-old", []string{"go-"}},
		{"prefix takes the newest", cacheV1, "go-gone", "go-new", []string{"go-"}},
		{"restore keys go in order", cacheV1, "gone", "node-1", []string{"rust-", "node-", "go-"}},
		{"a prefix is no pattern", cacheV1, "gone", "", []string{"%", "g_-"}},
		{"the key is no prefix", cacheV1, "go", "", nil},
		{"another version", cacheV2, "go-old", "", []string{"go-"}},
	} {
		if got := e.restore(tok, tt.version, tt.key, tt.restore...); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}

	branch := e.push("feature")
	e.save(branch, "go-branch", "go-branch")
	e.exec(`UPDATE ci_caches SET created_at = NOW() - INTERVAL '2 days' WHERE repo_id = $1 AND key = 'go-branch'`, e.repo.ID)
	if got := e.restore(branch, cacheV1, "gone", "go-"); got != "go-branch" {
		t.Errorf("a branch's own cache comes before the default branch's: %q", got)
	}
	if got := e.restore(branch, cacheV1, "go-old", "go-"); got != "go-old" {
		t.Errorf("an exact key on the default branch beats a prefix on the own one: %q", got)
	}
}

func TestCICache_FirstSaveWins(t *testing.T) {
	e := newCacheEnv(t, nil)
	tok := e.push("main")
	if !e.save(tok, "k", "first") {
		t.Fatal("the first save was not stored")
	}
	unread := strings.NewReader("second")
	if _, saved, err := e.svcs.CICache.Save(testCtx, tok, "k", cacheV1, -1, unread); err != nil || saved || unread.Len() != 6 {
		t.Errorf("second save = %v, %v with %d bytes left unread", saved, err, unread.Len())
	}
	e.backend.afterPut = func() {
		e.backend.afterPut = nil
		e.save(tok, "race", "winner")
	}
	if e.save(tok, "race", "loser") {
		t.Error("the later row was stored")
	}
	if got := e.restore(tok, cacheV1, "race"); got != "winner" {
		t.Errorf("race = %q", got)
	}
	if got := e.restore(tok, cacheV1, "k"); got != "first" {
		t.Errorf("k = %q", got)
	}
	e.wantUse(2, 11)
}

func TestCICache_EvictsTheLeastRecentlyUsedAtTheCap(t *testing.T) {
	e := newCacheEnv(t, func(c *config.CIConfig) { c.MaxCacheBytesPerRepo = 30 })
	tok := e.push("main")
	ten := strings.Repeat("x", 10)
	for i, key := range []string{"a", "b", "c"} {
		e.save(tok, key, ten)
		e.exec(`UPDATE ci_caches SET last_used_at = NOW() - INTERVAL '1 hour' * $1 WHERE repo_id = $2 AND key = $3`, 10-i, e.repo.ID, key)
	}
	e.wantUse(3, 30)
	e.restore(tok, cacheV1, "a")
	e.save(tok, "d", ten)
	e.wantUse(3, 30)
	for key, want := range map[string]bool{"a": true, "b": false, "c": true, "d": true} {
		if got := e.restore(tok, cacheV1, key) != ""; got != want {
			t.Errorf("%s kept = %v, want %v", key, got, want)
		}
	}
	e.save(tok, "all", strings.Repeat("y", 30))
	e.wantUse(1, 30)
}

func TestCICache_ParallelSavesStayUnderTheCap(t *testing.T) {
	e := newCacheEnv(t, func(c *config.CIConfig) { c.MaxCacheBytesPerRepo = 30 })
	tok := e.push("main")
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			key := string(rune('a' + i))
			if _, _, err := e.svcs.CICache.Save(testCtx, tok, key, cacheV1, -1, bytes.NewReader(make([]byte, 10))); err != nil {
				t.Errorf("save %s: %v", key, err)
			}
		})
	}
	wg.Wait()
	e.wantUse(3, 30)
}

func TestCICache_Limits(t *testing.T) {
	big := strings.Repeat("x", 11)
	for name, tt := range map[string]struct {
		tune func(*config.CIConfig)
		want error
		says string
	}{
		"one cache":      {func(c *config.CIConfig) { c.MaxCacheBytes = 10 }, service.ErrCacheTooLarge, "ci.max_cache_bytes)"},
		"the repository": {func(c *config.CIConfig) { c.MaxCacheBytesPerRepo = 10 }, service.ErrCacheTooLarge, "ci.max_cache_bytes_per_repo)"},
		"off":            {func(c *config.CIConfig) { c.MaxCacheBytesPerRepo = 0 }, service.ErrCacheOff, "caching is off"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newCacheEnv(t, tt.tune)
			if _, _, err := e.svcs.CICache.Save(testCtx, e.push("main"), "k", cacheV1, -1, strings.NewReader(big)); !errors.Is(err, tt.want) || !strings.Contains(err.Error(), tt.says) {
				t.Errorf("save = %v", err)
			}
			e.wantUse(0, 0)
		})
	}
	e := newCacheEnv(t, nil)
	for _, key := range []string{"", "a\nb", strings.Repeat("k", 513), "\xff"} {
		if _, _, err := e.svcs.CICache.Save(testCtx, e.push("main"), key, cacheV1, -1, strings.NewReader("x")); !errors.Is(err, service.ErrCacheKey) {
			t.Errorf("key %.10q = %v", key, err)
		}
	}
	unread := strings.NewReader("x")
	if _, _, err := e.svcs.CICache.Save(testCtx, e.push("main"), "declared", cacheV1, 1<<40, unread); !errors.Is(err, service.ErrCacheTooLarge) || unread.Len() != 1 {
		t.Errorf("declared size over the cap: %v, %d bytes left", err, unread.Len())
	}
	if _, _, err := e.svcs.CICache.Save(testCtx, e.push("main"), "k", "v1", -1, strings.NewReader("x")); !errors.Is(err, service.ErrCacheVersion) {
		t.Errorf("version = %v", err)
	}
}

func TestCICache_FailedWriteAndLostObject(t *testing.T) {
	e := newCacheEnv(t, nil)
	tok := e.push("main")
	e.backend.failPut = true
	if _, _, err := e.svcs.CICache.Save(testCtx, tok, "k", cacheV1, -1, strings.NewReader("x")); err == nil {
		t.Error("save succeeded with a failing backend")
	}
	e.backend.failPut = false
	e.wantUse(0, 0)

	e.save(tok, "k", "x")
	for key := range e.backend.keys {
		if err := e.backend.Delete(testCtx, key); err != nil {
			t.Fatal(err)
		}
	}
	if got := e.restore(tok, cacheV1, "k"); got != "" {
		t.Errorf("restored %q without an object", got)
	}
	if !e.save(tok, "k", "again") {
		t.Error("a row without its object still blocks the key")
	}
}

func TestCICache_ExpiryDeleteAndPurge(t *testing.T) {
	e := newCacheEnv(t, func(c *config.CIConfig) { c.CacheRetention = 24 * time.Hour })
	tok := e.push("main")
	for _, key := range []string{"unused", "used", "young", "deleted"} {
		e.save(tok, key, "x")
	}
	e.exec(`UPDATE ci_caches SET created_at = NOW() - INTERVAL '3 days', last_used_at = NOW() - INTERVAL '2 days' WHERE repo_id = $1 AND key IN ('unused', 'used')`, e.repo.ID)
	e.restore(tok, cacheV1, "used")
	if _, err := e.svcs.WorkflowLog.Sweep(testCtx, time.Now()); err != nil {
		t.Fatal(err)
	}
	e.wantUse(3, 3)

	_, list, err := e.svcs.CICache.Listing(testCtx, e.repo.ID, 1)
	if err != nil || len(list) != 1 || list[0].Key != "used" {
		t.Fatalf("most recent = %+v, %v", list, err)
	}
	other, _ := e.newRepo()
	if err := e.svcs.CICache.Delete(testCtx, other.ID, list[0].ID); !errors.Is(err, service.ErrCacheNotFound) {
		t.Errorf("delete through another repository = %v", err)
	}
	if err := e.svcs.CICache.Delete(testCtx, e.repo.ID, list[0].ID); err != nil {
		t.Fatal(err)
	}
	e.wantUse(2, 2)

	if err := e.svcs.Repo.Delete(testCtx, e.repo.ID, e.owner.id); err != nil {
		t.Fatal(err)
	}
	e.wantUse(2, 2)
	e.exec(`UPDATE repositories SET deleted_at = NOW() - INTERVAL '40 days' WHERE id = $1`, e.repo.ID)
	if err := e.svcs.Repo.PurgeExpired(testCtx); err != nil {
		t.Fatal(err)
	}
	e.wantUse(0, 0)

	e2 := newCacheEnv(t, nil)
	e2.save(e2.push("main"), "k", "x")
	if err := e2.svcs.User.DeleteUser(testCtx, e2.owner.id); err != nil {
		t.Fatal(err)
	}
	e2.wantUse(0, 0)
}
