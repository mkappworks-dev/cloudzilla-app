package router_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/router"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type lfsEnv struct {
	cfg                              *config.Config
	h                                http.Handler
	svc                              *service.Services
	db                               *sql.DB
	owner, reader, stranger          string
	ownerID, readerID, strangerID    int64
	ownerPAT, readerPAT, strangerPAT string
	ownerReadPAT                     string
	pub, priv                        *model.Repository
	objects                          string
}

func newLFSEnv(t *testing.T, mutate func(*config.Config)) *lfsEnv {
	t.Helper()
	db := testutil.OpenTestDB(t)
	testutil.SeedUser(t, db, testutil.UniqueSuffix(t))
	cfg := &config.Config{
		Server: config.ServerConfig{BaseURL: "http://localhost"},
		Auth:   config.AuthConfig{JWTSecret: testJWTSecret, JWTExpiry: time.Hour, CookieName: "cz_token"},
		Git:    config.GitConfig{ReposRoot: t.TempDir()},
		CI:     config.DefaultCI(),
		LFS:    config.LFSConfig{Enabled: true, MaxObjectBytes: 1 << 20, GCGrace: 24 * time.Hour},
	}
	if mutate != nil {
		mutate(cfg)
	}
	e := &lfsEnv{db: db, cfg: cfg, objects: t.TempDir()}
	backend, err := storage.NewLocal(e.objects)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = backend.Close() })
	e.svc = service.New(store.New(db), cfg).WithStorage(backend)
	if e.h, err = router.New(e.svc, cfg, fstest.MapFS{}); err != nil {
		t.Fatalf("router.New: %v", err)
	}

	e.ownerID = testutil.SeedUser(t, db, "own_"+testutil.UniqueSuffix(t))
	e.readerID = testutil.SeedUser(t, db, "rdr_"+testutil.UniqueSuffix(t))
	e.strangerID = testutil.SeedUser(t, db, "str_"+testutil.UniqueSuffix(t))
	e.owner, e.reader, e.stranger = userName(t, db, e.ownerID), userName(t, db, e.readerID), userName(t, db, e.strangerID)
	ctx := context.Background()
	if e.pub, err = e.svc.Repo.Create(ctx, e.ownerID, e.owner, "pub", "", false, service.RepoInitOptions{}); err != nil {
		t.Fatalf("create pub: %v", err)
	}
	if e.priv, err = e.svc.Repo.Create(ctx, e.ownerID, e.owner, "priv", "", true, service.RepoInitOptions{}); err != nil {
		t.Fatalf("create priv: %v", err)
	}
	if err := e.svc.Repo.AddCollaborator(ctx, e.priv, e.ownerID, e.reader, string(model.RoleReader)); err != nil {
		t.Fatalf("add reader: %v", err)
	}
	e.ownerPAT = e.pat(t, e.ownerID, model.ScopeRepoWrite)
	e.readerPAT = e.pat(t, e.readerID, model.ScopeRepoWrite)
	e.strangerPAT = e.pat(t, e.strangerID, model.ScopeRepoWrite)
	e.ownerReadPAT = e.pat(t, e.ownerID, model.ScopeRepoRead)
	return e
}

func (e *lfsEnv) pat(t *testing.T, userID int64, scopes ...string) string {
	t.Helper()
	raw, _, err := e.svc.AccessToken.Create(context.Background(), userID, service.NewToken{Name: "lfs", Scopes: scopes})
	if err != nil {
		t.Fatalf("create token %v: %v", scopes, err)
	}
	return raw
}

func basic(pat string) string {
	if pat == "" {
		return ""
	}
	return "Basic " + base64.StdEncoding.EncodeToString([]byte("git:"+pat))
}

func lfsContent(t *testing.T) (content, oid string) {
	t.Helper()
	content = "large file " + testutil.UniqueSuffix(t)
	sum := sha256.Sum256([]byte(content))
	return content, hex.EncodeToString(sum[:])
}

func (e *lfsEnv) do(method, target, authorization, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	return serve(e.h, req)
}

type batchObject struct {
	OID     string `json:"oid"`
	Size    int64  `json:"size"`
	Actions map[string]struct {
		Href   string            `json:"href"`
		Header map[string]string `json:"header"`
	} `json:"actions"`
	Error *struct {
		Code int `json:"code"`
	} `json:"error"`
}

func (e *lfsEnv) batch(t *testing.T, repo, authorization, operation, oid string, size int) (int, batchObject) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"operation": operation, "objects": []map[string]any{{"oid": oid, "size": size}}})
	rr := e.do(http.MethodPost, "/"+e.owner+"/"+repo+".git/info/lfs/objects/batch", authorization, string(body))
	if rr.Code != http.StatusOK {
		return rr.Code, batchObject{}
	}
	var resp struct {
		Objects []batchObject `json:"objects"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil || len(resp.Objects) != 1 {
		t.Fatalf("batch response %s: %v", rr.Body, err)
	}
	return rr.Code, resp.Objects[0]
}

func (e *lfsEnv) transfer(t *testing.T, method string, obj batchObject, action, body string) *httptest.ResponseRecorder {
	t.Helper()
	a, ok := obj.Actions[action]
	if !ok {
		t.Fatalf("no %s action in %+v", action, obj)
	}
	return e.do(method, strings.TrimPrefix(a.Href, e.cfg.Server.BaseURL), a.Header["Authorization"], body)
}

func (e *lfsEnv) push(t *testing.T, repo, pat, content, oid string) {
	t.Helper()
	code, obj := e.batch(t, repo, basic(pat), "upload", oid, len(content))
	if code != http.StatusOK {
		t.Fatalf("upload batch: %d", code)
	}
	if rr := e.transfer(t, http.MethodPut, obj, "upload", content); rr.Code != http.StatusOK {
		t.Fatalf("put: %d %s", rr.Code, rr.Body)
	}
}

func TestLFS_UploadThenDownload(t *testing.T) {
	e := newLFSEnv(t, nil)
	content, oid := lfsContent(t)
	e.push(t, "priv", e.ownerPAT, content, oid)

	if _, obj := e.batch(t, "priv", basic(e.ownerPAT), "upload", oid, len(content)); obj.Actions != nil || obj.Error != nil {
		t.Errorf("an object the repository has must need no action: %+v", obj)
	}
	_, obj := e.batch(t, "priv", basic(e.readerPAT), "download", oid, len(content))
	rr := e.transfer(t, http.MethodGet, obj, "download", "")
	if rr.Code != http.StatusOK || rr.Body.String() != content {
		t.Fatalf("download: %d %q", rr.Code, rr.Body)
	}
	if got := rr.Header().Get("Content-Length"); got == "" {
		t.Error("download has no Content-Length")
	}
}

func TestLFS_AccessFollowsRepository(t *testing.T) {
	e := newLFSEnv(t, nil)
	content, oid := lfsContent(t)
	e.push(t, "pub", e.ownerPAT, content, oid)
	e.push(t, "priv", e.ownerPAT, content, oid)

	cases := []struct {
		name, repo, auth, op string
		want                 int
	}{
		{"anonymous downloads public", "pub", "", "download", 200},
		{"anonymous cannot upload", "pub", "", "upload", 401},
		{"anonymous private is a challenge", "priv", "", "download", 401},
		{"stranger private is missing", "priv", basic(e.strangerPAT), "download", 404},
		{"stranger cannot upload public", "pub", basic(e.strangerPAT), "upload", 403},
		{"reader cannot upload", "priv", basic(e.readerPAT), "upload", 403},
		{"repo:read token cannot upload", "priv", basic(e.ownerReadPAT), "upload", 403},
		{"repo:read token downloads", "priv", basic(e.ownerReadPAT), "download", 200},
		{"account password is refused", "priv", basic("hunter2"), "download", 401},
		{"unknown repo", "nope", basic(e.ownerPAT), "download", 404},
	}
	for _, c := range cases {
		if code, _ := e.batch(t, c.repo, c.auth, c.op, oid, len(content)); code != c.want {
			t.Errorf("%s: got %d, want %d", c.name, code, c.want)
		}
	}
}

func TestLFS_SessionCookieIsIgnored(t *testing.T) {
	e := newLFSEnv(t, nil)
	req := httptest.NewRequest(http.MethodPut, "/"+e.owner+"/priv.git/lfs/objects/"+strings.Repeat("a", 64), strings.NewReader("x"))
	if rr := serve(e.h, req, &http.Cookie{Name: "cz_token", Value: makeJWT(t, e.ownerID, e.owner)}); rr.Code != http.StatusUnauthorized {
		t.Errorf("cookie upload: got %d, want 401", rr.Code)
	}
}

func TestLFS_KnowingAnOIDGrantsNothing(t *testing.T) {
	e := newLFSEnv(t, nil)
	content, oid := lfsContent(t)
	e.push(t, "priv", e.ownerPAT, content, oid)

	ctx := context.Background()
	if _, err := e.svc.Repo.Create(ctx, e.strangerID, e.stranger, "own", "", false, service.RepoInitOptions{}); err != nil {
		t.Fatal(err)
	}
	owner := e.owner
	e.owner = e.stranger
	defer func() { e.owner = owner }()

	_, obj := e.batch(t, "own", basic(e.strangerPAT), "download", oid, len(content))
	if obj.Error == nil || obj.Error.Code != 404 {
		t.Errorf("download of an unlinked oid: %+v, want a 404 object error", obj)
	}
	_, obj = e.batch(t, "own", basic(e.strangerPAT), "upload", oid, len(content))
	if _, ok := obj.Actions["upload"]; !ok {
		t.Fatal("an object held for another repository must still be uploaded")
	}
	if rr := e.transfer(t, http.MethodPut, obj, "upload", "not the content"); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("wrong bytes: got %d, want 422", rr.Code)
	}
	if rr := e.do(http.MethodGet, "/"+e.stranger+"/own.git/lfs/objects/"+oid, basic(e.strangerPAT), ""); rr.Code != http.StatusNotFound {
		t.Errorf("get after a refused upload: got %d, want 404", rr.Code)
	}
}

func TestLFS_ActionTokenIsBoundToRepoAndOperation(t *testing.T) {
	e := newLFSEnv(t, nil)
	content, oid := lfsContent(t)
	e.push(t, "priv", e.ownerPAT, content, oid)
	_, obj := e.batch(t, "priv", basic(e.ownerPAT), "download", oid, len(content))
	auth := obj.Actions["download"].Header["Authorization"]

	if rr := e.do(http.MethodPut, "/"+e.owner+"/priv.git/lfs/objects/"+oid, auth, content); rr.Code != http.StatusUnauthorized {
		t.Errorf("upload with a download token: got %d, want 401", rr.Code)
	}
	if rr := e.do(http.MethodGet, "/"+e.owner+"/pub.git/lfs/objects/"+oid, auth, ""); rr.Code != http.StatusUnauthorized {
		t.Errorf("token on another repository: got %d, want 401", rr.Code)
	}
}

func TestLFS_Limits(t *testing.T) {
	e := newLFSEnv(t, func(c *config.Config) { c.LFS.MaxObjectBytes = 4 })
	content, oid := lfsContent(t)
	if _, obj := e.batch(t, "pub", basic(e.ownerPAT), "upload", oid, len(content)); obj.Error == nil || obj.Error.Code != 422 {
		t.Errorf("oversize batch: %+v, want a 422 object error", obj)
	}
	if _, obj := e.batch(t, "pub", basic(e.ownerPAT), "upload", "zz", 1); obj.Error == nil || obj.Error.Code != 422 {
		t.Errorf("malformed oid: %+v, want a 422 object error", obj)
	}
	_, small := e.batch(t, "pub", basic(e.ownerPAT), "upload", oid, 1)
	if rr := e.transfer(t, http.MethodPut, small, "upload", content); rr.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversize put with an understated size: got %d, want 413", rr.Code)
	}
}

func TestLFS_ArchivedRepositoryRefusesUpload(t *testing.T) {
	e := newLFSEnv(t, nil)
	_, oid := lfsContent(t)
	testutil.Exec(t, e.db, `UPDATE repositories SET is_archived = TRUE WHERE id = $1`, e.pub.ID)
	if code, _ := e.batch(t, "pub", basic(e.ownerPAT), "upload", oid, 1); code != http.StatusForbidden {
		t.Errorf("got %d, want 403", code)
	}
}

func TestLFS_LocksAndDisabled(t *testing.T) {
	e := newLFSEnv(t, nil)
	locks := "/" + e.owner + "/pub.git/info/lfs/locks/verify"
	if rr := e.do(http.MethodPost, locks, basic(e.ownerPAT), "{}"); rr.Code != http.StatusNotFound {
		t.Errorf("locks: got %d, want 404 so the push goes on", rr.Code)
	}

	off := newLFSEnv(t, func(c *config.Config) { c.LFS.Enabled = false })
	_, oid := lfsContent(t)
	if code, _ := off.batch(t, "pub", basic(off.ownerPAT), "download", oid, 1); code != http.StatusNotFound {
		t.Errorf("disabled: got %d, want 404", code)
	}
}

func TestLFS_RenamedRepositoryRedirects(t *testing.T) {
	e := newLFSEnv(t, nil)
	if err := e.svc.Repo.RenameRepo(context.Background(), e.pub, e.ownerID, "moved"); err != nil {
		t.Fatalf("rename: %v", err)
	}
	rr := e.do(http.MethodPost, "/"+e.owner+"/pub.git/info/lfs/objects/batch", "", `{"operation":"download","objects":[]}`)
	want := "/" + e.owner + "/moved.git/info/lfs/objects/batch"
	if rr.Code != http.StatusPermanentRedirect || rr.Header().Get("Location") != want {
		t.Errorf("got %d %q, want 308 %q", rr.Code, rr.Header().Get("Location"), want)
	}
}

func TestLFS_Quota(t *testing.T) {
	first, firstOID := lfsContent(t)
	second, secondOID := lfsContent(t)
	e := newLFSEnv(t, func(c *config.Config) { c.Quota.User.LFSBytes = int64(len(first)) })

	e.push(t, "pub", e.ownerPAT, first, firstOID)
	e.push(t, "priv", e.ownerPAT, first, firstOID)
	if code, _ := e.batch(t, "pub", basic(e.ownerPAT), "upload", secondOID, len(second)); code != http.StatusInsufficientStorage {
		t.Errorf("over quota batch: got %d, want 507", code)
	}
	// An understated size gets past the batch but not the upload.
	_, obj := e.batch(t, "pub", basic(e.ownerPAT), "upload", secondOID, 0)
	if rr := e.transfer(t, http.MethodPut, obj, "upload", second); rr.Code != http.StatusInsufficientStorage {
		t.Errorf("over quota put: got %d %s, want 507", rr.Code, rr.Body)
	}
}

func TestLFS_SweepDeletesOnlyUnlinkedObjects(t *testing.T) {
	e := newLFSEnv(t, nil)
	shared, sharedOID := lfsContent(t)
	alone, aloneOID := lfsContent(t)
	e.push(t, "pub", e.ownerPAT, shared, sharedOID)
	e.push(t, "priv", e.ownerPAT, shared, sharedOID)
	e.push(t, "priv", e.ownerPAT, alone, aloneOID)
	testutil.Exec(t, e.db, `DELETE FROM repositories WHERE id = $1`, e.priv.ID)

	ctx := context.Background()
	stored := func(oid string) bool {
		_, err := os.Stat(filepath.Join(e.objects, "lfs", oid))
		return err == nil
	}
	now := time.Now()
	e.svc.LFSGC.WithClock(func() time.Time { return now })
	if err := e.svc.LFSGC.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if !stored(aloneOID) {
		t.Fatal("deleted inside the grace period")
	}
	now = now.Add(25 * time.Hour)
	if err := e.svc.LFSGC.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if stored(aloneOID) || !stored(sharedOID) {
		t.Errorf("after the grace: unlinked stored=%v, linked stored=%v", stored(aloneOID), stored(sharedOID))
	}
	e.push(t, "pub", e.ownerPAT, alone, aloneOID)
	if !stored(aloneOID) {
		t.Error("re-upload after the sweep stored nothing")
	}
}

func TestLFS_ForkAndMergeCarryObjects(t *testing.T) {
	for _, strategy := range []string{"ff", "diverged-ff", "merge", "squash"} {
		t.Run(strategy, func(t *testing.T) {
			e := newLFSEnv(t, nil)
			ctx := context.Background()
			base, err := e.svc.Repo.Create(ctx, e.ownerID, e.owner, "base", "", false, service.RepoInitOptions{AddREADME: true})
			if err != nil {
				t.Fatal(err)
			}
			old, oldOID := lfsContent(t)
			e.push(t, "base", e.ownerPAT, old, oldOID)
			fork, err := e.svc.Repo.Fork(ctx, e.owner, base.Name, e.strangerID, e.stranger, service.ForkOptions{})
			if err != nil {
				t.Fatalf("fork: %v", err)
			}
			download := func(owner, repo, oid, pat string) int {
				return e.do(http.MethodGet, "/"+owner+"/"+repo+".git/lfs/objects/"+oid, basic(pat), "").Code
			}
			if code := download(e.stranger, fork.Name, oldOID, e.strangerPAT); code != http.StatusOK {
				t.Fatalf("fork download of the source's object: %d", code)
			}

			added, addedOID := lfsContent(t)
			owner := e.owner
			e.owner = e.stranger
			e.push(t, fork.Name, e.strangerPAT, added, addedOID)
			e.owner = owner
			pointer := "version https://git-lfs.github.com/spec/v1\noid sha256:" + addedOID + "\nsize " + strconv.Itoa(len(added)) + "\n"
			code := service.NewCodeService(e.cfg.Git)
			if _, err := code.CommitFile(ctx, service.FullViewOf(e.stranger, fork.Name), "main", "big.bin", []byte(pointer),
				service.GitAuthor{Name: "s", Email: "s@example.test"}, "add big file"); err != nil {
				t.Fatalf("commit pointer: %v", err)
			}
			pr, err := e.svc.Pull.CreateFromHead(ctx, e.owner, base.Name, e.stranger+"/"+fork.Name, e.strangerID, "big", "", "main", "main", false, nil)
			if err != nil {
				t.Fatalf("open pull: %v", err)
			}
			if code := download(e.owner, base.Name, addedOID, e.ownerPAT); code != http.StatusNotFound {
				t.Fatalf("before the merge: got %d, want 404", code)
			}

			if strategy == "diverged-ff" {
				if _, err := code.CommitFile(ctx, service.FullViewOf(e.owner, base.Name), "main", "diverge.txt", []byte("x"),
					service.GitAuthor{Name: "o", Email: "o@example.test"}, "diverge"); err != nil {
					t.Fatal(err)
				}
				if rr := e.merge(t, base.Name, pr.Number, "ff"); rr.Code == http.StatusOK {
					t.Fatal("fast-forward of a diverged branch must be refused")
				}
				if code := download(e.owner, base.Name, addedOID, e.ownerPAT); code != http.StatusNotFound {
					t.Errorf("after a refused merge: got %d, want 404", code)
				}
				return
			}
			if rr := e.merge(t, base.Name, pr.Number, strategy); rr.Code != http.StatusOK {
				t.Fatalf("merge: %d %s", rr.Code, rr.Body)
			}
			if code := download(e.owner, base.Name, addedOID, e.ownerPAT); code != http.StatusOK {
				t.Errorf("after the merge: got %d, want 200", code)
			}
		})
	}
}

func TestLFS_MergeAndForkRespectQuota(t *testing.T) {
	content, oid := lfsContent(t)
	e := newLFSEnv(t, func(c *config.Config) { c.Quota.User.LFSBytes = int64(len(content)) - 1 })
	// The source's object predates the limit, as when an operator lowers a quota.
	testutil.Exec(t, e.db, `INSERT INTO lfs_blobs (oid, size) VALUES ($1, $2)`, oid, len(content))
	testutil.Exec(t, e.db, `INSERT INTO lfs_objects (repo_id, oid) VALUES ($1, $2)`, e.pub.ID, oid)
	_, err := e.svc.Repo.Fork(context.Background(), e.owner, "pub", e.strangerID, e.stranger, service.ForkOptions{})
	if !errors.Is(err, service.ErrQuotaReached) {
		t.Errorf("fork over quota: %v", err)
	}
}

func TestLFS_WebShowsAndServesObjects(t *testing.T) {
	e := newLFSEnv(t, nil)
	ctx := context.Background()
	repo, err := e.svc.Repo.Create(ctx, e.ownerID, e.owner, "web", "", false, service.RepoInitOptions{AddREADME: true})
	if err != nil {
		t.Fatal(err)
	}
	content, oid := lfsContent(t)
	_, unlinkedOID := lfsContent(t)
	e.push(t, "web", e.ownerPAT, content, oid)
	code := service.NewCodeService(e.cfg.Git)
	for name, target := range map[string]string{"big.bin": oid, "big.svg": oid, "gone.bin": unlinkedOID, "gone.svg": unlinkedOID} {
		pointer := "version https://git-lfs.github.com/spec/v1\noid sha256:" + target + "\nsize " + strconv.Itoa(len(content)) + "\n"
		if _, err := code.CommitFile(ctx, service.FullViewOf(e.owner, repo.Name), "main", name, []byte(pointer),
			service.GitAuthor{Name: "o", Email: "o@example.test"}, "add "+name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := code.ApplySuggestion(ctx, service.FullViewOf(e.owner, repo.Name), "main", service.SuggestionEdit{Path: "big.bin", Line: 3, Replacement: "size 1"},
		service.GitAuthor{Name: "o", Email: "o@example.test"}, nil); !errors.Is(err, service.ErrSuggestionLFS) {
		t.Errorf("suggestion on a pointer: %v, want ErrSuggestionLFS", err)
	}
	base := "/" + e.owner + "/web"

	page := e.do(http.MethodGet, base+"/blob/main/big.bin", "", "").Body.String()
	if !strings.Contains(page, "Stored with Git LFS.") || !strings.Contains(page, "sha256:"+oid) {
		t.Error("file page of a linked pointer shows no LFS card")
	}
	svgImage := `src="` + base + `/raw/main/big.svg"`
	if page := e.do(http.MethodGet, base+"/blob/main/big.svg", "", "").Body.String(); !strings.Contains(page, svgImage) {
		t.Error("file page of a linked image shows no image")
	}
	if got := e.do(http.MethodGet, base+"/raw/main/big.svg", "", "").Header().Get("Content-Type"); got != "image/svg+xml" {
		t.Errorf("raw image Content-Type = %q", got)
	}
	if page := e.do(http.MethodGet, base+"/blob/main/gone.svg", "", "").Body.String(); strings.Contains(page, "<img src=\""+base) {
		t.Error("an unlinked image pointer must show as text")
	}
	if raw := e.do(http.MethodGet, base+"/raw/main/big.bin", "", ""); raw.Body.String() != content {
		t.Errorf("raw: %d %q, want the object", raw.Code, raw.Body)
	}
	if page := e.do(http.MethodGet, base+"/blob/main/gone.bin", "", "").Body.String(); strings.Contains(page, "Stored with Git LFS.") {
		t.Error("an unlinked pointer must show as text")
	}
	if raw := e.do(http.MethodGet, base+"/raw/main/gone.bin", "", ""); !strings.HasPrefix(raw.Body.String(), "version https://git-lfs") {
		t.Errorf("raw of an unlinked pointer: %q", raw.Body)
	}

	req := httptest.NewRequest(http.MethodGet, base+"/edit/main/big.bin", nil)
	req.Header.Set("Authorization", "Bearer "+makeJWT(t, e.ownerID, e.owner))
	if rr := serve(e.h, req); !strings.Contains(rr.Body.String(), "Git LFS files can") {
		t.Errorf("edit page: %d, want the refusal", rr.Code)
	}
}

func (e *lfsEnv) merge(t *testing.T, repo string, number int, strategy string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/repos/"+e.owner+"/"+repo+"/pulls/"+strconv.Itoa(number),
		strings.NewReader(`{"state":"merged","merge_strategy":"`+strategy+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+makeJWT(t, e.ownerID, e.owner))
	return serve(e.h, req)
}
