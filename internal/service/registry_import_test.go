package service

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

var testRegistryConfig = config.RegistryConfig{
	Enabled: true, MaxBlobBytes: 1 << 20, MaxSessionsPerUser: 1, MaxInflightBytesPerUser: 1, MaxPendingPerUser: 1, UploadTTL: time.Hour, GCGrace: time.Hour,
}

func testRegistry(t *testing.T, db *sql.DB, repos *RepoService, backend storage.Backend, quota config.QuotaConfig) *RegistryService {
	t.Helper()
	packages := NewPackageService(store.NewPackageStore(db), store.NewUserStore(db), quota).
		WithLimits(config.PackagesConfig{MaxFileBytes: 1 << 20}).WithBackend(backend)
	return NewRegistryService(store.NewRegistryStore(db), packages, testRegistryConfig).WithAuth(nil, repos, "secret", "http://cz.test").
		WithBackend(backend).WithSpoolDir(t.TempDir())
}

type registryImportEnv struct {
	*importFixture
	reg   *RegistryService
	items *store.ImportItemStore
	repo  *model.Repository
	image string
}

func newRegistryImportEnv(t *testing.T) *registryImportEnv {
	t.Helper()
	f := newImportFixtureOn(t, testutil.OpenFreshTestDB(t), localImports)
	backend, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e := &registryImportEnv{importFixture: f, items: store.NewImportItemStore(f.db), image: "app"}
	e.reg = testRegistry(t, f.db, f.repos, backend, config.QuotaConfig{})
	e.repo = e.addRepo(t, "app", true)
	return e
}

func (e *registryImportEnv) addRepo(t *testing.T, name string, private bool) *model.Repository {
	t.Helper()
	id := testutil.SeedRepo(t, e.db, e.userID, e.user, testutil.UniqueSuffix(t)+name)
	testutil.Exec(t, e.db, `UPDATE repositories SET name = $2, private = $3 WHERE id = $1`, id, name, private)
	repo, err := e.repos.GetByID(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return repo
}

func (e *registryImportEnv) layer(packageID int64, repo *model.Repository, content string) (fetched bool, err error) {
	err = e.reg.importLayer(context.Background(), repo, packageID, sha256Digest([]byte(content)), int64(len(content)), func(f *os.File) error {
		fetched = true
		_, err := f.WriteString(content)
		return err
	})
	return fetched, err
}

func testManifest(t *testing.T, mediaType string, doc obj) store.ManifestRecord {
	t.Helper()
	raw, err := json.Marshal(merged(obj{"schemaVersion": 2, "mediaType": mediaType}, doc))
	if err != nil {
		t.Fatal(err)
	}
	rec, _, err := parseManifest(mediaType, raw)
	if err != nil {
		t.Fatal(err)
	}
	rec.Digest = sha256Digest(raw)
	return rec
}

func testDescriptor(content string) obj {
	return obj{"mediaType": "application/octet-stream", "digest": sha256Digest([]byte(content)), "size": len(content)}
}

func (e *registryImportEnv) add(pkg int64, tag string, manifests ...store.ManifestRecord) error {
	return e.items.AddImage(context.Background(), e.repo.ID, model.ImportItem{Kind: model.ImportImageTag, Key: "app:" + tag},
		store.ImportedImage{PackageID: pkg, SourceKey: "app", Tag: tag, Created: time.Date(2024, 1, 3, 10, 0, 0, 0, time.UTC), Manifests: manifests})
}

func (e *registryImportEnv) target(t *testing.T) int64 {
	t.Helper()
	id, err := e.reg.importTarget(context.Background(), e.repo, e.userID, e.image)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestRegistryImport_AnImageIsReadBackUnchanged(t *testing.T) {
	e := newRegistryImportEnv(t)
	ctx := context.Background()
	pkg := e.target(t)
	for _, c := range []string{"config", "layer", "signature"} {
		if fetched, err := e.layer(pkg, e.repo, c); err != nil || !fetched {
			t.Fatalf("%s: fetched %v, %v", c, fetched, err)
		}
	}
	image := testManifest(t, mediaTypeOCIManifest, obj{"config": testDescriptor("config"), "layers": []obj{testDescriptor("layer")}})
	index := testManifest(t, mediaTypeOCIIndex, obj{"manifests": []obj{{"mediaType": mediaTypeOCIManifest, "digest": image.Digest, "size": len(image.Content)}}})
	signature := testManifest(t, mediaTypeOCIManifest, obj{"artifactType": "test/signature", "config": testDescriptor("signature"), "layers": []obj{},
		"subject": obj{"mediaType": mediaTypeOCIIndex, "digest": index.Digest, "size": len(index.Content)}})
	if err := e.add(pkg, "v1", image, index); err != nil {
		t.Fatal(err)
	}
	if err := e.add(pkg, "sig", signature); err != nil {
		t.Fatal(err)
	}
	name := e.user + "/app"
	for _, ref := range []string{"v1", index.Digest} {
		if m, err := e.reg.GetManifest(ctx, e.userID, name, ref, nil); err != nil || !bytes.Equal(m.Content, index.Content) || m.Digest != index.Digest {
			t.Errorf("%s: %+v, %v", ref, m, err)
		}
	}
	if found, err := e.reg.Referrers(ctx, e.userID, name, index.Digest, ""); err != nil || len(found) != 1 || found[0].Digest != signature.Digest {
		t.Errorf("referrers: %+v, %v", found, err)
	}
	wantRows(t, "dates and people", rows(t, e.db, `SELECT p.repo_id = $1, COALESCE(p.creator_id, 0), to_char(p.created_at AT TIME ZONE 'UTC', 'MM-DD'),
		to_char(t.updated_at AT TIME ZONE 'UTC', 'MM-DD'), COALESCE(t.pusher_id, 0), (SELECT min(created_at) > NOW() - INTERVAL '1 hour' FROM package_blobs WHERE package_id = p.id)
		FROM packages p JOIN package_tags t ON t.package_id = p.id WHERE t.name = 'v1'`, e.repo.ID), "true | 0 | 01-03 | 01-03 | 0 | true")
}

func TestRegistryImport_AForeignLayerHasToBeSent(t *testing.T) {
	e := newRegistryImportEnv(t)
	pkg := e.target(t)
	if _, err := e.layer(pkg, e.repo, "mine"); err != nil {
		t.Fatal(err)
	}
	if fetched, err := e.layer(pkg, e.repo, "mine"); err != nil || fetched {
		t.Errorf("a layer the package has: fetched %v, %v", fetched, err)
	}
	other := e.addRepo(t, "other", false)
	otherPkg, err := e.reg.importTarget(context.Background(), other, e.userID, "other")
	if err != nil {
		t.Fatal(err)
	}
	if fetched, err := e.layer(otherPkg, other, "mine"); err != nil || !fetched {
		t.Errorf("another repository's layer: fetched %v, %v; want it read", fetched, err)
	}
	err = e.reg.importLayer(context.Background(), other, otherPkg, sha256Digest([]byte("mine")), 4, func(f *os.File) error {
		_, err := f.WriteString("fake")
		return err
	})
	if err != nil {
		t.Errorf("a layer the package was given by now: %v", err)
	}
	for name, content := range map[string]string{"wrong bytes": "abcd", "short": "abc"} {
		err := e.reg.importLayer(context.Background(), other, otherPkg, sha256Digest([]byte("real")), 4, func(f *os.File) error {
			_, err := f.WriteString(content)
			return err
		})
		if !errors.Is(err, errLayerMismatch) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if left, err := os.ReadDir(e.reg.spoolDir); err != nil || len(left) != 0 {
		t.Errorf("spool: %v, %v", left, err)
	}
}

func TestRegistryImport_ALayerTheSweepTookIsNamed(t *testing.T) {
	e := newRegistryImportEnv(t)
	ctx := context.Background()
	pkg := e.target(t)
	for _, c := range []string{"config", "layer"} {
		if _, err := e.layer(pkg, e.repo, c); err != nil {
			t.Fatal(err)
		}
	}
	lost := sha256Digest([]byte("layer"))
	testutil.Exec(t, e.db, `UPDATE package_blobs SET created_at = NOW() - INTERVAL '2 hours' WHERE digest = $1`, lost)
	gc := NewRegistryGCService(e.reg.registry, testRegistryConfig).WithBackend(e.reg.backend)
	if err := gc.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	image := testManifest(t, mediaTypeOCIManifest, obj{"config": testDescriptor("config"), "layers": []obj{testDescriptor("layer")}})
	var missing *store.MissingLayersError
	if err := e.add(pkg, "v1", image); !errors.As(err, &missing) || fmt.Sprint(missing.Digests) != "["+lost+"]" {
		t.Fatalf("got %v, want %s missing", err, lost)
	}
	wantRows(t, "nothing written", rows(t, e.db, `SELECT (SELECT COUNT(*) FROM package_manifests), (SELECT COUNT(*) FROM package_tags), (SELECT COUNT(*) FROM import_items),
		(SELECT COUNT(*) FROM packages WHERE repo_id IS NOT NULL)`), "0 | 0 | 0 | 0")
	if _, err := e.layer(pkg, e.repo, "layer"); err != nil {
		t.Fatal(err)
	}
	if err := e.add(pkg, "v1", image); err != nil {
		t.Fatal(err)
	}
}

func TestRegistryImport_TheSweepSparesALinkRenewedWhileItWaited(t *testing.T) {
	e := newRegistryImportEnv(t)
	pkg := e.target(t)
	if _, err := e.layer(pkg, e.repo, "layer"); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, e.db, `UPDATE package_blobs SET created_at = NOW() - INTERVAL '2 hours'`)
	tx, err := e.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`UPDATE package_blobs SET created_at = NOW()`); err != nil {
		t.Fatal(err)
	}
	swept := make(chan error, 1)
	go func() {
		_, err := e.reg.registry.DeleteUnreferencedLinks(context.Background(), time.Now().Add(-time.Hour), 10)
		swept <- err
	}()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var waiting bool
		if err := e.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the sweep never waited")
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-swept; err != nil {
		t.Fatal(err)
	}
	wantRows(t, "links", rows(t, e.db, `SELECT COUNT(*) FROM package_blobs`), "1")
}

func TestRegistryImport_ATagPushedMeanwhileStays(t *testing.T) {
	e := newRegistryImportEnv(t)
	pkg := e.target(t)
	for _, c := range []string{"config", "theirs"} {
		if _, err := e.layer(pkg, e.repo, c); err != nil {
			t.Fatal(err)
		}
	}
	pushed := testManifest(t, mediaTypeOCIManifest, obj{"config": testDescriptor("theirs"), "layers": []obj{}})
	ours := testManifest(t, mediaTypeOCIManifest, obj{"config": testDescriptor("config"), "layers": []obj{}})
	if err := e.reg.registry.LinkPackage(context.Background(), pkg, e.repo.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.reg.registry.PutManifest(context.Background(), pkg, pushed, "v1", e.userID); err != nil {
		t.Fatal(err)
	}
	if err := e.add(pkg, "v1", ours); !errors.Is(err, store.ErrImportTagTaken) {
		t.Errorf("another image: %v", err)
	}
	if err := e.add(pkg, "v1", pushed); err != nil {
		t.Errorf("the same image: %v", err)
	}
	wantRows(t, "tag", rows(t, e.db, `SELECT m.digest, t.pusher_id FROM package_tags t JOIN package_manifests m ON m.id = t.manifest_id`),
		pushed.Digest+" | "+fmt.Sprint(e.userID))
}

func TestRegistryImport_Names(t *testing.T) {
	e := newRegistryImportEnv(t)
	ctx := context.Background()
	other := e.addRepo(t, "Tools", true)
	pkg := e.target(t)
	if err := e.reg.registry.LinkPackage(ctx, pkg, e.repo.ID); err != nil {
		t.Fatal(err)
	}
	if got := e.target(t); got != pkg {
		t.Errorf("a linked package: %d, want %d", got, pkg)
	}
	writer := testutil.SeedUser(t, e.db, testutil.UniqueSuffix(t))
	for _, c := range []struct {
		name, image string
		repo        *model.Repository
		user        int64
		want        error
	}{
		{"another repository's name", "tools/x", e.repo, e.userID, errImageNameTaken},
		{"a taken name", "app", other, e.userID, errImageNameTaken},
		{"an invalid name", "app/-x", e.repo, e.userID, errImageNameInvalid},
		{"a free name", "worker", e.repo, e.userID, nil},
		{"a free name without admin rights", "worker", e.repo, writer, errImageNeedsAdmin},
		{"under the repository without admin rights", "app/x", e.repo, writer, nil},
	} {
		if _, err := e.reg.importTarget(ctx, c.repo, c.user, c.image); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
	if err := e.reg.registry.DeleteAllSessions(ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := e.reg.registry.CountPending(ctx, e.userID, time.Now()); err != nil || n != 1 {
		t.Errorf("pending: %d, %v", n, err)
	}
}

func TestRegistryImport_StopsWhenThePackageIsGone(t *testing.T) {
	e := newRegistryImportEnv(t)
	pkg := e.target(t)
	testutil.Exec(t, e.db, `DELETE FROM packages WHERE id = $1`, pkg)
	if _, err := e.layer(pkg, e.repo, "x"); !errors.Is(err, store.ErrImportPackageGone) {
		t.Errorf("layer: %v", err)
	}
	if err := e.add(pkg, "v1", testManifest(t, mediaTypeOCIManifest, obj{"config": testDescriptor("x"), "layers": []obj{}})); !errors.Is(err, store.ErrImportPackageGone) ||
		strings.Contains(err.Error(), "SQLSTATE") {
		t.Errorf("image: %v", err)
	}
}

func TestRegistryImport_LayersKeepToTheLimits(t *testing.T) {
	e := newRegistryImportEnv(t)
	e.reg.packages.quota.User.PackageBytes = 10
	pkg := e.target(t)
	if _, err := e.layer(pkg, e.repo, "sixsix"); err != nil {
		t.Fatal(err)
	}
	if fetched, err := e.layer(pkg, e.repo, "fives"); !errors.Is(err, ErrPackageQuota) || fetched {
		t.Errorf("over the quota: fetched %v, %v", fetched, err)
	}
	other := e.addRepo(t, "other", true)
	otherPkg, err := e.reg.importTarget(context.Background(), other, e.userID, "other")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.layer(otherPkg, other, "sixsix"); err != nil {
		t.Errorf("a layer the owner pays for already: %v", err)
	}
	e.reg.cfg.MaxBlobBytes = 3
	if fetched, err := e.layer(pkg, e.repo, "four"); !errors.Is(err, errLayerTooBig) || fetched {
		t.Errorf("a big layer: fetched %v, %v", fetched, err)
	}
}
