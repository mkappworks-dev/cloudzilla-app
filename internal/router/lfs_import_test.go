package router_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

// newLFSUpstream is an lfsEnv served over TCP, so the instance can import from itself.
func newLFSUpstream(t *testing.T) *lfsEnv {
	t.Helper()
	srv := httptest.NewUnstartedServer(nil)
	t.Cleanup(srv.Close)
	e := newLFSEnv(t, func(c *config.Config) {
		c.Server.BaseURL = "http://" + srv.Listener.Addr().String()
		c.Import = config.ImportConfig{AllowLocalNetworks: true, Timeout: time.Minute}
		c.Mirror = config.MirrorConfig{
			Enabled: true, AllowLocalNetworks: true, MinInterval: time.Minute, DefaultInterval: time.Hour,
			MaxConcurrent: 1, Timeout: time.Minute,
		}
	})
	srv.Config.Handler = e.h
	srv.Start()
	return e
}

func (e *lfsEnv) commitPointer(t *testing.T, repo, name, oid string, size int) {
	t.Helper()
	pointer := "version https://git-lfs.github.com/spec/v1\noid sha256:" + oid + "\nsize " + strconv.Itoa(size) + "\n"
	if _, err := service.NewCodeService(e.cfg.Git).CommitFile(e.owner, repo, "main", name, []byte(pointer),
		service.GitAuthor{Name: "o", Email: "o@example.test"}, "add "+name); err != nil {
		t.Fatalf("commit pointer: %v", err)
	}
}

func (e *lfsEnv) importRepo(t *testing.T, req service.ImportRequest) service.ImportJob {
	t.Helper()
	job, err := e.svc.Import.Start(context.Background(), e.strangerID, e.stranger, req)
	if err != nil {
		t.Fatalf("start import: %v", err)
	}
	for deadline := time.Now().Add(30 * time.Second); !job.Finished(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("import did not finish")
		}
		if job, err = e.svc.Import.Get(e.strangerID, job.ID); err != nil {
			t.Fatal(err)
		}
	}
	if job.Status != service.ImportDone {
		t.Fatalf("import failed: %s", job.Error)
	}
	return job
}

func (e *lfsEnv) downloadAs(repo, oid string) (int, string) {
	rr := e.do(http.MethodGet, "/"+e.stranger+"/"+repo+".git/lfs/objects/"+oid, basic(e.strangerPAT), "")
	return rr.Code, rr.Body.String()
}

func TestLFS_ImportFetchesObjects(t *testing.T) {
	e := newLFSUpstream(t)
	repo, err := e.svc.Repo.Create(context.Background(), e.ownerID, e.owner, "src", "", true, service.RepoInitOptions{AddREADME: true})
	if err != nil {
		t.Fatal(err)
	}
	content, oid := lfsContent(t)
	e.push(t, "src", e.ownerPAT, content, oid)
	e.commitPointer(t, repo.Name, "a.bin", oid, len(content))
	src := e.cfg.Server.BaseURL + "/" + e.owner + "/src.git"

	job := e.importRepo(t, service.ImportRequest{CloneURL: src, AuthUsername: e.owner, AuthToken: e.ownerPAT, Name: "copy"})
	if job.Warning != "" {
		t.Errorf("warning: %s", job.Warning)
	}
	if code, body := e.downloadAs("copy", oid); code != http.StatusOK || body != content {
		t.Errorf("imported object: %d %q", code, body)
	}

	// A pointer the source has no object for is reported, and the Git history is still imported.
	_, ghost := lfsContent(t)
	e.commitPointer(t, repo.Name, "ghost.bin", ghost, 5)
	job = e.importRepo(t, service.ImportRequest{CloneURL: src, AuthUsername: e.owner, AuthToken: e.ownerPAT, Name: "partial"})
	if !strings.Contains(job.Warning, "1 of 2") {
		t.Errorf("warning = %q, want it to count the missing object", job.Warning)
	}
	if code, _ := e.downloadAs("partial", oid); code != http.StatusOK {
		t.Errorf("the object the source has: %d", code)
	}
}

func TestLFS_MirrorSyncFetchesObjects(t *testing.T) {
	e := newLFSUpstream(t)
	ctx := context.Background()
	repo, err := e.svc.Repo.Create(ctx, e.ownerID, e.owner, "src", "", false, service.RepoInitOptions{AddREADME: true})
	if err != nil {
		t.Fatal(err)
	}
	e.importRepo(t, service.ImportRequest{CloneURL: e.cfg.Server.BaseURL + "/" + e.owner + "/src.git", Name: "mirror", Mirror: true})
	mirrored, err := e.svc.Repo.Get(ctx, e.stranger, "mirror")
	if err != nil {
		t.Fatal(err)
	}
	sync := func() error {
		m, err := e.svc.Mirror.Get(ctx, mirrored.ID)
		if err != nil {
			t.Fatal(err)
		}
		return e.svc.Mirror.Sync(ctx, m)
	}

	content, oid := lfsContent(t)
	e.commitPointer(t, repo.Name, "a.bin", oid, len(content))
	if err := sync(); err == nil || !strings.Contains(err.Error(), "Git LFS") {
		t.Fatalf("sync with the object missing upstream: %v", err)
	}
	e.push(t, "src", e.ownerPAT, content, oid)
	// The scheduler records the failure, which is what makes an unchanged mirror retry.
	if err := e.svc.Mirror.Sync(ctx, withLastError(t, e, mirrored.ID)); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if code, body := e.downloadAs("mirror", oid); code != http.StatusOK || body != content {
		t.Errorf("mirrored object: %d %q", code, body)
	}
}

func withLastError(t *testing.T, e *lfsEnv, repoID int64) *model.RepoMirror {
	t.Helper()
	m, err := e.svc.Mirror.Get(context.Background(), repoID)
	if err != nil {
		t.Fatal(err)
	}
	m.LastError = "Git LFS: earlier failure"
	return m
}
