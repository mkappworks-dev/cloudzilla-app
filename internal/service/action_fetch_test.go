package service_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/memory"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type outsideEnv struct {
	*ciEnv
	host     string
	requests atomic.Int32
	// Replaces the git server when set.
	answer http.HandlerFunc
	source *gogit.Repository
}

func newOutsideEnv(t *testing.T, tune func(*config.CIConfig)) *outsideEnv {
	t.Helper()
	o := &outsideEnv{}
	dir := t.TempDir()
	testutil.InitBareRepo(t, dir)
	git := testutil.GitHTTPHandler(t, dir, "", "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o.requests.Add(1)
		if o.answer != nil {
			o.answer(w, r)
			return
		}
		git.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	o.host = strings.TrimPrefix(srv.URL, "http://")
	o.ciEnv = newCIEnv(t, func(c *config.CIConfig) {
		c.AllowedActionSources = []string{o.host + "/*"}
		if tune != nil {
			tune(c)
		}
	})
	backend, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	o.svcs.ActionSource.WithBackend(backend)
	o.svcs.ActionSource.AllowTestServer()
	if o.source, err = gogit.PlainOpen(dir); err != nil {
		t.Fatal(err)
	}
	return o
}

func (o *outsideEnv) publish(ref string, parent plumbing.Hash, files map[string]string) plumbing.Hash {
	o.t.Helper()
	st := memory.NewStorage()
	copyObjects(o.t, o.source.Storer, st)
	sha := testutil.NewPushClientOn(o.t, o.source, st).Commit(parent, files, ref)
	copyObjects(o.t, st, o.source.Storer)
	if err := o.source.Storer.SetReference(plumbing.NewHashReference(plumbing.ReferenceName(ref), sha)); err != nil {
		o.t.Fatal(err)
	}
	return sha
}

func (o *outsideEnv) origin(sha plumbing.Hash) workflow.Origin {
	return workflow.Origin{Host: o.host, Owner: "Org", Repo: "Tools", SHA: sha.String()}
}

func (o *outsideEnv) fetch(sha plumbing.Hash) error {
	return o.svcs.ActionSource.FetchForTest(testCtx, o.origin(sha))
}

func wantErr(t *testing.T, name string, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("%s: %v, want %q", name, err, want)
	}
}

func TestActionFetch_StoresOneCopyAndReusesIt(t *testing.T) {
	o := newOutsideEnv(t, nil)
	old := o.publish("refs/heads/main", plumbing.ZeroHash, map[string]string{"action.yml": echoAction, "run.sh": "echo"})
	tip := o.publish("refs/heads/main", old, map[string]string{"action.yml": echoAction, "sub/action.yml": echoAction})
	for name, sha := range map[string]plumbing.Hash{"a tip": tip, "an ancestor": old} {
		uses := "https://" + o.host + "/Org/Tools@" + sha.String()
		wantMessage(t, name+" before the fetch", o.resolve(nil, uses), "not fetched yet")
		var wg sync.WaitGroup
		for range 2 {
			wg.Go(func() {
				if err := o.fetch(sha); err != nil {
					t.Errorf("%s: %v", name, err)
				}
			})
		}
		wg.Wait()
		wantMessage(t, name, o.resolve(nil, uses), "")
	}
	before := o.requests.Load()
	if err := o.fetch(tip); err != nil || o.requests.Load() != before {
		t.Errorf("a second fetch made %d requests, %v", o.requests.Load()-before, err)
	}
	wantMessage(t, "in another case", o.resolve(nil, "https://"+o.host+"/org/tools/sub@"+tip.String()), "")
	wantMessage(t, "no such action", o.resolve(nil, "https://"+o.host+"/org/tools/nope@"+tip.String()), "has no nope/action.yml")
	wantMessage(t, "a tag", o.resolve(nil, "https://"+o.host+"/org/tools@v1"), "needs a full commit SHA")

	if n, err := o.svcs.ActionSource.Sweep(testCtx, time.Now().Add(29*24*time.Hour)); err != nil || n != 0 {
		t.Errorf("swept %d in use, %v", n, err)
	}
	if _, err := o.svcs.ActionSource.Sweep(testCtx, time.Now().Add(31*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	wantMessage(t, "after expiry", o.resolve(nil, "https://"+o.host+"/Org/Tools@"+tip.String()), "not fetched yet")
}

func TestActionFetch_Refusals(t *testing.T) {
	o := newOutsideEnv(t, nil)
	sha := o.publish("refs/heads/main", plumbing.ZeroHash, map[string]string{"action.yml": echoAction})
	hidden := o.publish("refs/pull/1/head", sha, map[string]string{"action.yml": echoAction + "#\n"})
	wantErr(t, "a pull request's commit", o.fetch(hidden), "no branch or tag of")

	o.answer = func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://example.test/x", http.StatusFound)
	}
	wantErr(t, "a redirect", o.fetch(sha), "redirect")
	o.answer = func(w http.ResponseWriter, r *http.Request) { http.Error(w, "secret page", http.StatusUnauthorized) }
	wantErr(t, "a private repository", o.fetch(sha), "not public")
	o.answer = func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "secret page", http.StatusInternalServerError)
	}
	if err := o.fetch(sha); err == nil || strings.Contains(err.Error(), "secret page") {
		t.Errorf("a server error: %v", err)
	}
	own := workflow.Origin{Host: "cz.test", Owner: "a", Repo: "b", SHA: sha.String()}
	wantErr(t, "this Instance", o.svcs.ActionSource.FetchForTest(testCtx, own), "is this Instance: write a/b")
	own.Host = "other.test"
	before := o.requests.Load()
	wantErr(t, "a host not on the list", o.svcs.ActionSource.FetchForTest(testCtx, own), "ci.allowed_action_sources")
	if o.requests.Load() != before {
		t.Error("a refused source was requested")
	}
}

func TestActionFetch_NeverReachesAPrivateAddress(t *testing.T) {
	o := newOutsideEnv(t, nil)
	sha := o.publish("refs/heads/main", plumbing.ZeroHash, map[string]string{"action.yml": echoAction})
	o.svcs.ActionSource.DenyPrivate()
	wantErr(t, "loopback", o.fetch(sha), "private network address")
	if n := o.requests.Load(); n != 0 {
		t.Errorf("%d requests reached it", n)
	}
}

func TestActionFetch_SizeLimits(t *testing.T) {
	o := newOutsideEnv(t, func(c *config.CIConfig) { c.MaxActionBytes = 64 << 10 })
	noise := func(n int) string {
		b := make([]byte, n)
		x := uint32(1)
		for i := range b {
			x ^= x << 13
			x ^= x >> 17
			x ^= x << 5
			b[i] = byte(x)
		}
		return string(b)
	}
	big := o.publish("refs/heads/big", plumbing.ZeroHash, map[string]string{"action.yml": echoAction, "blob": noise(200 << 10)})
	wantErr(t, "a pack over the limit", o.fetch(big), "ci.max_action_bytes (64")
	zeros := o.publish("refs/heads/main", plumbing.ZeroHash, map[string]string{"action.yml": echoAction, "blob": strings.Repeat("0", 200<<10)})
	o.source.Storer.RemoveReference("refs/heads/big") //nolint:errcheck
	wantErr(t, "an unpacked tree over the limit", o.fetch(zeros), "ci.max_action_bytes (64")
}

func TestActionArchive_RefusesHostileTrees(t *testing.T) {
	repo, err := gogit.Init(memory.NewStorage(), nil)
	if err != nil {
		t.Fatal(err)
	}
	put := func(typ plumbing.ObjectType, body []byte) plumbing.Hash {
		obj := repo.Storer.NewEncodedObject()
		obj.SetType(typ)
		w, _ := obj.Writer()
		_, _ = w.Write(body)
		_ = w.Close()
		h, err := repo.Storer.SetEncodedObject(obj)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	blob := put(plumbing.BlobObject, []byte("x"))
	tree := func(entries ...object.TreeEntry) plumbing.Hash {
		var b bytes.Buffer
		for _, e := range entries {
			b.WriteString(strings.TrimLeft(e.Mode.String(), "0") + " " + e.Name + "\x00")
			b.Write(e.Hash[:])
		}
		return put(plumbing.TreeObject, b.Bytes())
	}
	file := func(name string) object.TreeEntry {
		return object.TreeEntry{Name: name, Mode: filemode.Regular, Hash: blob}
	}
	archive := func(h plumbing.Hash) error {
		var b bytes.Buffer
		return service.WriteActionArchiveForTest(testCtx, &b, repo, &object.Commit{TreeHash: h}, 1<<20)
	}
	if err := archive(tree(file("a"), object.TreeEntry{Name: "link", Mode: filemode.Symlink, Hash: blob})); err != nil {
		t.Errorf("a plain tree: %v", err)
	}
	for name, h := range map[string]plumbing.Hash{
		"..": tree(file("..")), ".git": tree(file(".git")), ".GIT": tree(file(".GIT")), "slash": tree(file("a/b")),
		"duplicate": tree(file("a"), file("a")), "unsorted": tree(file("b"), file("a")),
		"a tree as a file": tree(object.TreeEntry{Name: "a", Mode: filemode.Regular, Hash: tree(file("x"))}),
	} {
		if archive(h) == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	bomb := tree(file("x"))
	for range 40 {
		bomb = tree(object.TreeEntry{Name: "a", Mode: filemode.Dir, Hash: bomb}, object.TreeEntry{Name: "b", Mode: filemode.Dir, Hash: bomb})
	}
	wantErr(t, "a tree of 2^40 files", archive(bomb), "ci.max_action_bytes")
}
