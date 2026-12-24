package handler_test

import (
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func newCacheAPIEnv(t *testing.T, tune func(*config.CIConfig)) *logAPIEnv {
	t.Helper()
	e := newRunnerEnvWith(t, func(c *config.Config) { tune(&c.CI) })
	backend, err := storage.NewLocal(filepath.Join(t.TempDir(), "storage"))
	if err != nil {
		t.Fatal(err)
	}
	e.svcs.WithStorage(backend)
	return &logAPIEnv{runnerEnv: e, spec: e.claim(t, e.registerRunner(t, nil))}
}

func (e *logAPIEnv) savePath(key string) string {
	return jobPath(e.spec.JobID, "cache") + "?" + url.Values{"key": {key}, "version": {cacheVersionHex}}.Encode()
}

var cacheVersionHex = strings.Repeat("c", 64)

func TestRunnerCache_SaveThenRestore(t *testing.T) {
	e := newCacheAPIEnv(t, func(*config.CIConfig) {})
	const key = "go é/1"
	restore := func(req runnerapi.CacheRestoreRequest) (int, string, string) {
		t.Helper()
		req.Version = cacheVersionHex
		rr := e.call(t, "POST", jobPath(e.spec.JobID, "cache/restore"), e.spec.Token, req)
		name, err := url.QueryUnescape(rr.Header().Get(runnerapi.CacheKeyHeader))
		if err != nil {
			t.Fatal(err)
		}
		return rr.Code, name, rr.Body.String()
	}
	if code, _, body := restore(runnerapi.CacheRestoreRequest{Key: key}); code != http.StatusNoContent || body != "" {
		t.Errorf("miss = %d %q", code, body)
	}
	for _, want := range []struct {
		code  int
		saved bool
	}{{http.StatusCreated, true}, {http.StatusOK, false}} {
		rr := e.raw(t, "POST", e.savePath(key), e.spec.Token, "application/gzip", []byte("archive"))
		wantCode(t, rr, want.code)
		if got := decodeBody[runnerapi.CacheSaveResponse](t, rr); got.Saved != want.saved || got.Size != 7 && want.saved {
			t.Errorf("save = %+v, want saved %v", got, want.saved)
		}
	}
	for _, req := range []runnerapi.CacheRestoreRequest{{Key: key}, {Key: "gone", RestoreKeys: []string{"go "}}} {
		if code, name, body := restore(req); code != http.StatusOK || name != key || body != "archive" {
			t.Errorf("restore %+v = %d %q %q", req, code, name, body)
		}
	}

	wantCode(t, e.raw(t, "POST", e.savePath(key), "", "", nil), http.StatusUnauthorized)
	wantCode(t, e.raw(t, "POST", e.savePath(""), e.spec.Token, "", nil), http.StatusBadRequest)
	other := strings.Replace(e.savePath(key), jobPath(e.spec.JobID, ""), jobPath(e.spec.JobID+1, ""), 1)
	wantCode(t, e.raw(t, "POST", other, e.spec.Token, "", nil), http.StatusForbidden)
	workflow, _ := testutil.SeedWorkflowToken(t, e.db, testutil.WorkflowJobSeed{RepoID: e.r.id, Permissions: map[string]string{"contents": "write"}})
	wantCode(t, e.raw(t, "POST", e.savePath(key), workflow, "", nil), http.StatusUnauthorized)

	testutil.Exec(t, e.db, `UPDATE workflow_runs SET no_secrets = TRUE WHERE id = $1`, e.spec.RunID)
	wantCode(t, e.raw(t, "POST", e.savePath("k2"), e.spec.Token, "", []byte("x")), http.StatusForbidden)
	if code, _, _ := restore(runnerapi.CacheRestoreRequest{Key: key}); code != http.StatusForbidden {
		t.Errorf("fork restore = %d", code)
	}
}

func TestRunnerCache_RefusalsNameTheLimit(t *testing.T) {
	// The second body is past the middleware's own cap too, so both ways to be too large are covered.
	for _, size := range []int{1025, 2 << 20} {
		e := newCacheAPIEnv(t, func(c *config.CIConfig) { c.MaxCacheBytes = 1024 })
		rr := e.raw(t, "POST", e.savePath("k"), e.spec.Token, "", make([]byte, size))
		wantCode(t, rr, http.StatusRequestEntityTooLarge)
		if !strings.Contains(rr.Body.String(), "ci.max_cache_bytes") {
			t.Errorf("%d bytes: %s", size, rr.Body)
		}
	}
	e := newCacheAPIEnv(t, func(c *config.CIConfig) { c.MaxCacheBytesPerRepo = 0 })
	rr := e.raw(t, "POST", e.savePath("k"), e.spec.Token, "", []byte("x"))
	wantCode(t, rr, http.StatusNotFound)
	if !strings.Contains(rr.Body.String(), "caching is off") {
		t.Errorf("off: %s", rr.Body)
	}
}
