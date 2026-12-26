package service

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const tagRows = `SELECT p.name || ':' || t.name FROM packages p JOIN package_tags t ON t.package_id = p.id ORDER BY 1`

func (p *imageProject) onLayer(content string, do func(w http.ResponseWriter, r *http.Request) bool) {
	digest := sha256Digest([]byte(content))
	var once sync.Once
	p.ghcr.mu.Lock()
	defer p.ghcr.mu.Unlock()
	p.ghcr.before = func(w http.ResponseWriter, r *http.Request, _ []byte) (answered bool) {
		if strings.HasSuffix(r.URL.Path, digest) {
			once.Do(func() { answered = do(w, r) })
		}
		return answered
	}
}

func appWithTags(t *testing.T, f *importFixture, tags ...string) *imageProject {
	t.Helper()
	p := newImageProject(t, f, fakeProject(t, model.ImportProviderGitHub, false))
	p.pack("container", "rocket", 5, "public")
	for i, tag := range tags {
		p.single("rocket", tag, tag+strings.Repeat("x", 1000))
		p.version("rocket", day(20-i), tag)
	}
	return p
}

func TestImport_PackagesStopAtTheLimit(t *testing.T) {
	f := newImportFixtureOn(t, testutil.OpenFreshTestDB(t), localImports)
	f.cfg.MaxPackageBytes = 6000
	p := appWithTags(t, f, "v3", "v2", "v1")
	p.pack("container", "tool", 5, "public")
	job := f.finish(t, f.start(t, p.FakeSource, model.ImportProviderGitHub, onlyPackages).ID)
	wantRows(t, "problems", problemRows(t, f, *job.RepoID),
		"package_limit | * | The packages of this repository would hold more than 5.9 KiB, the most that an import may fill (import.max_package_bytes). The rest of the packages is missing.")
	wantRows(t, "tags", rows(t, f.db, tagRows), "rocket:v2", "rocket:v3")
	last := sha256Digest([]byte("v1" + strings.Repeat("x", 1000)))
	if p.ghcr.count("storage /"+last) != 0 || p.ghcr.count("storage /"+sha256Digest([]byte("config of v1"+strings.Repeat("x", 1000)))) != 0 {
		t.Error("a layer of the image that doesn't fit was fetched")
	}
	before := p.ghcr.count("storage")
	f.imports.cfg.MaxPackageBytes = 0
	f.retry(t, job.ID, RetryRequest{AuthToken: "s3cret"})
	wantRows(t, "problems after a retry", problemRows(t, f, *job.RepoID))
	wantRows(t, "tags after a retry", rows(t, f.db, tagRows), "rocket:v1", "rocket:v2", "rocket:v3")
	if n := p.ghcr.count("storage") - before; n != 2 {
		t.Errorf("the retry fetched %d layers", n)
	}
}

func TestImport_ManifestsCountTowardTheLimit(t *testing.T) {
	f := newImportFixtureOn(t, testutil.OpenFreshTestDB(t), localImports)
	f.cfg.MaxPackageBytes = 3000
	p := newImageProject(t, f, fakeProject(t, model.ImportProviderGitHub, false))
	p.pack("container", "rocket", 5, "public")
	for i, tag := range []string{"v3", "v2", "v1"} {
		p.ghcr.put("octo/rocket", tag, mediaTypeOCIManifest, obj{"config": p.ghcr.layer("{}"), "layers": []obj{}, "annotations": obj{"note": tag + strings.Repeat("x", 1000)}})
		p.version("rocket", day(20-i), tag)
	}
	f.importAll(t, p.FakeSource, model.ImportProviderGitHub, onlyPackages)
	wantRows(t, "tags", rows(t, f.db, tagRows), "rocket:v2", "rocket:v3")
}

func TestImport_PackagesStopAtTheOwnersQuota(t *testing.T) {
	f := newImportFixtureOn(t, testutil.OpenFreshTestDB(t), localImports)
	p := appWithTags(t, f, "v2", "v1")
	f.registry.packages.quota = config.QuotaConfig{User: config.QuotaLimits{PackageBytes: 2500}}
	testutil.Exec(t, f.db, `UPDATE users SET is_superadmin = FALSE WHERE id = $1`, f.userID)
	repo := f.importAll(t, p.FakeSource, model.ImportProviderGitHub, onlyPackages)
	wantRows(t, "problems", problemRows(t, f, repo), "package_limit | * | The owner's package storage quota is used up. The rest of the packages is missing.")
	wantRows(t, "tags", rows(t, f.db, tagRows), "rocket:v2")
}

func TestImport_PackagesCountAsRecords(t *testing.T) {
	f := newImportFixtureOn(t, testutil.OpenFreshTestDB(t), localImports)
	p := appWithTags(t, f, "v3", "v2", "v1")
	f.imports.cfg.MaxRecords = 3
	repo := f.importAll(t, p.FakeSource, model.ImportProviderGitHub, onlyPackages)
	wantRows(t, "tags", rows(t, f.db, tagRows), "rocket:v2", "rocket:v3")
	if got := problemRows(t, f, repo); len(got) != 1 || !strings.Contains(got[0], "import.max_records") {
		t.Errorf("problems %q", got)
	}
}

func TestImport_CancelDuringALayer(t *testing.T) {
	f := newImportFixtureOn(t, testutil.OpenFreshTestDB(t), localImports)
	p := appWithTags(t, f, "v2", "v1")
	id := make(chan string, 1)
	p.onLayer("v1"+strings.Repeat("x", 1000), func(w http.ResponseWriter, r *http.Request) bool {
		w.Header().Set("Content-Length", "1002")
		_, _ = w.Write([]byte("v1x"))
		_ = http.NewResponseController(w).Flush()
		if err := f.imports.Cancel(context.Background(), f.userID, <-id); err != nil {
			t.Error(err)
		}
		<-r.Context().Done()
		return true
	})
	job := f.start(t, p.FakeSource, model.ImportProviderGitHub, onlyPackages)
	id <- job.ID
	started := time.Now()
	if got := f.finish(t, job.ID); got.Status != ImportCancelled {
		t.Errorf("status %s", got.Status)
	}
	f.stopWhenIdle(t)
	if took := time.Since(started); took > 10*time.Second {
		t.Errorf("the import ended after %s", took)
	}
	wantRows(t, "tags", rows(t, f.db, tagRows), "rocket:v2")
}

func TestImport_ARetryRespectsWhatWasDeletedHere(t *testing.T) {
	f := newImportFixtureOn(t, testutil.OpenFreshTestDB(t), localImports)
	p := appWithTags(t, f, "v2", "v1")
	p.pack("container", "tool", 5, "public")
	p.single("tool", "v1", "tool")
	p.version("tool", day(3), "v1", "gone")
	job := f.finish(t, f.start(t, p.FakeSource, model.ImportProviderGitHub, onlyPackages).ID)
	wantRows(t, "problems", problemRows(t, f, *job.RepoID), "package_tag | tool:gone | "+errImageMissing.reason)
	repo, err := f.repos.GetByID(context.Background(), *job.RepoID)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.repos.RenameRepo(context.Background(), repo, f.userID, "moved"); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, f.db, `DELETE FROM package_tags WHERE name = 'v2'`)
	testutil.Exec(t, f.db, `DELETE FROM packages WHERE name = 'tool'`)
	p.single("tool", "gone", "found again")
	p.single("rocket", "new", "new")
	p.version("rocket", day(25), "new")
	f.retry(t, job.ID, RetryRequest{AuthToken: "s3cret"})
	wantRows(t, "tags", rows(t, f.db, tagRows), "rocket:new", "rocket:v1")
	wantRows(t, "packages", rows(t, f.db, `SELECT name, repo_id = $1 FROM packages`, *job.RepoID), "rocket | true")
}

func TestImport_ASweepDuringTheImportLosesNothing(t *testing.T) {
	f := newImportFixtureOn(t, testutil.OpenFreshTestDB(t), localImports)
	p := newImageProject(t, f, fakeProject(t, model.ImportProviderGitHub, false))
	p.index("rocket", "v1", "one")
	p.pack("container", "rocket", 5, "public")
	p.version("rocket", day(3), "v1")
	sweeper := NewRegistryGCService(store.NewRegistryStore(f.db), testRegistryConfig).WithBackend(f.registry.backend)
	sweeps := 0
	p.onLayer("one attestation", func(http.ResponseWriter, *http.Request) bool {
		testutil.Exec(t, f.db, `UPDATE package_blobs SET created_at = NOW() - INTERVAL '2 hours'`)
		if err := sweeper.Sweep(context.Background()); err != nil {
			t.Error(err)
		}
		sweeps = len(rows(t, f.db, `SELECT 1 FROM package_blobs`))
		return false
	})
	repo := f.importAll(t, p.FakeSource, model.ImportProviderGitHub, onlyPackages)
	wantRows(t, "problems", problemRows(t, f, repo))
	wantRows(t, "tags", rows(t, f.db, tagRows), "rocket:v1")
	wantRows(t, "layers", rows(t, f.db, `SELECT COUNT(*), COUNT(*) FILTER (WHERE r.unlinked_at IS NULL) FROM package_blobs b JOIN registry_blobs r ON r.digest = b.digest`), "7 | 7")
	if sweeps != 0 {
		t.Errorf("the sweep left %d links, so it proves nothing", sweeps)
	}
}

func TestImport_MakingTheRepositoryPublicStopsPrivateImages(t *testing.T) {
	f := newImportFixtureOn(t, testutil.OpenFreshTestDB(t), localImports)
	p := appWithTags(t, f, "v3", "v2", "v1")
	p.packages["container"][0]["visibility"] = "private"
	p.onLayer("v2"+strings.Repeat("x", 1000), func(http.ResponseWriter, *http.Request) bool {
		testutil.Exec(t, f.db, `UPDATE repositories SET private = FALSE WHERE owner_id = $1`, f.userID)
		return false
	})
	repo := f.importAll(t, p.FakeSource, model.ImportProviderGitHub, onlyPackages)
	wantRows(t, "problems", problemRows(t, f, repo), "package | rocket | It is private at the source and this repository is public.")
	wantRows(t, "tags", rows(t, f.db, tagRows), "rocket:v2", "rocket:v3")
}
