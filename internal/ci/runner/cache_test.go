package runner

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
)

// cacheStub runs cp and exec against directories below $STUB_ROOT, one per container, with the host's tar.
const cacheStub = `#!/bin/sh
export COPYFILE_DISABLE=1
case "$1" in
  cp)
    p="$STUB_ROOT/${2%%:*}${2#*:}"
    [ -e "$p" ] || [ -L "$p" ] || { echo "Error response from daemon: Could not find the file ${2#*:} in container x" >&2; exit 1; }
    [ -e "$STUB_ROOT/cp-fails" ] && { echo "daemon is gone" >&2; exit 1; }
    exec tar -cf - -C "$(dirname "$p")" "$(basename "$p")" ;;
  exec)
    [ -e "$STUB_ROOT/no-tar" ] && export PATH=/nonexistent
    exec /bin/sh -c "$7" sh "$STUB_ROOT/$4$9" ;;
esac
exit 1
`

func stubCacheDocker(t *testing.T) (root string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(cacheStub), 0o755); err != nil {
		t.Fatal(err)
	}
	root = filepath.Join(dir, "root")
	for _, c := range []string{"one", "two", "three"} {
		if err := os.MkdirAll(filepath.Join(root, c, checkoutDir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("STUB_ROOT", root)
	t.Cleanup(func() {
		_ = filepath.WalkDir(root, func(p string, d os.DirEntry, _ error) error {
			if d != nil && d.IsDir() {
				_ = os.Chmod(p, 0o755)
			}
			return nil
		})
	})
	return root
}

func TestCachePath(t *testing.T) {
	for in, want := range map[string]string{
		"node_modules":     "src/node_modules",
		"./a//b/":          "src/a/b",
		"a/../b":           "src/b",
		".":                "src",
		"~/.cache/go":      "home/.cache/go",
		"~/a/../b":         "home/b",
		"~x":               "src/~x",
		"~/.cz-step-other": "home/.cz-step-other",
	} {
		if got, err := cachePath(in); err != nil || got != want {
			t.Errorf("%q = %q, %v, want %q", in, got, err, want)
		}
	}
	for _, in := range []string{
		"", "~", "~/", "~/.", "..", "../x", "a/../../x", "/etc", "/workspace/src/x", "~/..", "~/../src", "~//etc",
		"~/.cz-step", "~/.cz-step/1.env", "~/x/../.cz-step", "*.txt", "a?", "[a]", "a\nb", "a\x00b",
	} {
		if got, err := cachePath(in); err == nil {
			t.Errorf("%q = %q, want a refusal", in, got)
		}
	}
}

func TestCacheVersion(t *testing.T) {
	v := cacheVersion("arm64", []string{"src/a", "src/b"})
	if len(v) != 64 || v != cacheVersion("arm64", []string{"src/a", "src/b"}) {
		t.Fatalf("version %q is not a stable SHA-256", v)
	}
	for _, other := range []string{cacheVersion("amd64", []string{"src/a", "src/b"}), cacheVersion("arm64", []string{"src/a"}), cacheVersion("arm64", []string{"src/asrc/b"})} {
		if other == v {
			t.Error("two different caches share a version")
		}
	}
}

func TestCache_RoundTripKeepsModesAndLinks(t *testing.T) {
	root := stubCacheDocker(t)
	src := filepath.Join(root, "one", checkoutDir)
	writeTree(t, filepath.Join(root, "one", workspaceDir), [][2]string{
		{"src/dep/bin/tool", "#!/bin/sh"}, {"src/dep/ro/file", "read-only"}, {"src/dep/data", "data"},
		{"home/.cache/x", "home"}, {"src/other", "not declared"},
	})
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.Chmod(filepath.Join(src, "dep/bin/tool"), 0o755))
	must(os.Symlink("bin/tool", filepath.Join(src, "dep/link")))
	must(os.Symlink("/nowhere", filepath.Join(src, "dep/dangling")))
	must(os.Link(filepath.Join(src, "dep/data"), filepath.Join(src, "dep/hard")))
	must(os.Mkdir(filepath.Join(src, "dep/empty"), 0o755))
	must(os.Chmod(filepath.Join(src, "dep/empty"), 0o777))
	must(os.Chmod(filepath.Join(src, "dep/ro/file"), 0o444))
	must(os.Chmod(filepath.Join(src, "dep/ro"), 0o555))

	api := &fakeAPI{}
	e, spec := newExecutor(api), jobSpec()
	c := cacheEntry{Key: "k-1", Paths: []string{"dep", "~/.cache", "missing"}}
	if save, note := e.restoreCache(t.Context(), docker{}, spec, "one", c); !save || !strings.Contains(note, "not found") {
		t.Fatalf("first restore: %v, %q", save, note)
	}
	if note := e.saveCache(t.Context(), docker{}, spec, "one", c); note != `Cache saved as "k-1" without missing, which do not exist` {
		t.Fatalf("save: %q", note)
	}
	if note := e.saveCache(t.Context(), docker{}, spec, "one", c); !strings.Contains(note, "already exists") {
		t.Errorf("second save: %q", note)
	}
	if save, note := e.restoreCache(t.Context(), docker{}, spec, "two", c); save || note != `Cache restored from "k-1"` {
		t.Fatalf("restore: %v, %q", save, note)
	}

	got := filepath.Join(root, "two", checkoutDir, "dep")
	for path, want := range map[string]os.FileMode{
		"bin/tool": 0o755, "data": 0o644, "ro": 0o555 | os.ModeDir, "ro/file": 0o444, "empty": 0o777 | os.ModeDir,
	} {
		if fi, err := os.Lstat(filepath.Join(got, path)); err != nil || fi.Mode() != want {
			t.Errorf("%s: %v, %v, want mode %v", path, fi, err, want)
		}
	}
	for path, want := range map[string]string{"link": "bin/tool", "dangling": "/nowhere"} {
		if to, err := os.Readlink(filepath.Join(got, path)); err != nil || to != want {
			t.Errorf("%s links to %q, %v", path, to, err)
		}
	}
	a, errA := os.Stat(filepath.Join(got, "data"))
	b, errB := os.Stat(filepath.Join(got, "hard"))
	if errA != nil || errB != nil || !os.SameFile(a, b) {
		t.Errorf("the hard link became a copy: %v, %v", errA, errB)
	}
	if b, err := os.ReadFile(filepath.Join(root, "two", homeDir, ".cache/x")); err != nil || string(b) != "home" {
		t.Errorf("home file %q, %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(root, "two", checkoutDir, "other")); !os.IsNotExist(err) {
		t.Errorf("an undeclared file was cached: %v", err)
	}

	c.Key, c.RestoreKeys = "k-2", []string{"k-"}
	if save, note := e.restoreCache(t.Context(), docker{}, spec, "three", c); !save || !strings.Contains(note, `from "k-1"`) {
		t.Errorf("a restore key's hit must still save the new key: %v, %q", save, note)
	}
}

func TestArchiveTree_DropsWhatIsNotBelowThePath(t *testing.T) {
	var in, out bytes.Buffer
	tw := tar.NewWriter(&in)
	for _, h := range []tar.Header{
		{Name: "dep/", Typeflag: tar.TypeDir, Mode: 0o755},
		{Name: "dep/ok", Typeflag: tar.TypeReg, Mode: 0o4755},
		{Name: "dep/../../evil", Typeflag: tar.TypeReg},
		{Name: "../dep/evil", Typeflag: tar.TypeReg},
		{Name: "/dep/evil", Typeflag: tar.TypeReg},
		{Name: "deputy", Typeflag: tar.TypeReg},
		{Name: "dep/dev", Typeflag: tar.TypeChar},
		{Name: "dep/fifo", Typeflag: tar.TypeFifo},
		{Name: "dep/hard", Typeflag: tar.TypeLink, Linkname: "dep/ok"},
		{Name: "dep/hard-out", Typeflag: tar.TypeLink, Linkname: "dep/../../etc/passwd"},
	} {
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	tree := newArchiveTree(&out)
	if err := errors.Join(tree.add(&in, "src/dep"), tree.close()); err != nil {
		t.Fatal(err)
	}
	var got []string
	for tr := tar.NewReader(&out); ; {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Mode&^0o777 != 0 {
			t.Errorf("%s keeps mode %o", h.Name, h.Mode)
		}
		got = append(got, strings.TrimSuffix(h.Name+">"+h.Linkname, ">"))
	}
	if want := []string{"src/dep/", "src/dep/ok", "src/dep/hard>src/dep/ok"}; !slices.Equal(got, want) {
		t.Errorf("entries %q, want %q", got, want)
	}
}

func TestCache_ErrorsAreNotes(t *testing.T) {
	root := stubCacheDocker(t)
	writeTree(t, filepath.Join(root, "one", checkoutDir), [][2]string{{"dep/a", "a"}})
	good := cacheEntry{Key: "k", Paths: []string{"dep"}}
	filled := &fakeAPI{}
	if note := newExecutor(filled).saveCache(t.Context(), docker{}, jobSpec(), "one", good); !strings.Contains(note, "saved") {
		t.Fatal(note)
	}
	corrupt := &fakeAPI{cacheKey: "k", cacheArchive: []byte("not gzip"), cacheVersion: filled.cacheVersion}

	for name, tt := range map[string]struct {
		api           *fakeAPI
		entry         cacheEntry
		flag          string
		save          bool
		restore, kept string
	}{
		"bad path":     {&fakeAPI{}, cacheEntry{Key: "k", Paths: []string{"../x"}}, "", false, "must be inside the checkout", "must be inside the checkout"},
		"no path":      {&fakeAPI{}, cacheEntry{Key: "k"}, "", false, "names no path", "names no path"},
		"fork":         {&fakeAPI{cacheErr: &StatusError{Code: 403, Msg: `{"error":"no caches for forks"}`}}, good, "", false, "no caches for forks", "no caches for forks"},
		"server error": {&fakeAPI{cacheErr: &StatusError{Code: 503}}, good, "", true, "503", "503"},
		"offline":      {&fakeAPI{cacheErr: errors.New("connection refused")}, good, "", true, "connection refused", "connection refused"},
		"no tar":       {filled, good, "no-tar", false, "the image has no tar", "already exists"},
		"corrupt":      {corrupt, good, "", false, "not fully restored", "already exists"},
		"nothing":      {&fakeAPI{}, cacheEntry{Key: "k", Paths: []string{"nope"}}, "", true, "not found", "none of its paths exist"},
		"docker fails": {&fakeAPI{}, good, "cp-fails", true, "not found", "daemon is gone"},
	} {
		t.Run(name, func(t *testing.T) {
			if tt.flag != "" {
				writeTree(t, root, [][2]string{{tt.flag, ""}})
				defer func() { _ = os.Remove(filepath.Join(root, tt.flag)) }()
			}
			e := newExecutor(tt.api)
			if save, note := e.restoreCache(t.Context(), docker{}, jobSpec(), "one", tt.entry); save != tt.save || !strings.Contains(note, tt.restore) {
				t.Errorf("restore: %v, %q", save, note)
			}
			if note := e.saveCache(t.Context(), docker{}, jobSpec(), "one", tt.entry); !strings.Contains(note, tt.kept) {
				t.Errorf("save: %q", note)
			}
		})
	}
}

func TestClient_Cache(t *testing.T) {
	const key = "go-ü 1/2"
	var bodyRead bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer czj_x" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch q := r.URL.Query(); {
		case r.URL.Path == "/api/runner/jobs/7/cache/restore":
			b, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(b), key) {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			w.Header().Set(runnerapi.CacheKeyHeader, url.QueryEscape(key))
			_, _ = io.WriteString(w, "archive")
		case r.URL.Path != "/api/runner/jobs/7/cache" || q.Get("version") != "v":
			w.WriteHeader(http.StatusNotFound)
		case q.Get("key") == "big":
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			_, _ = io.WriteString(w, `{"error":"a cache can be at most 1 GiB"}`)
		case q.Get("key") == key:
			b, _ := io.ReadAll(r.Body)
			bodyRead = string(b) == "archive" && r.ContentLength == 7
			_, _ = io.WriteString(w, `{"saved":true,"size":7}`)
		default:
			_, _ = io.WriteString(w, `{"saved":false}`)
		}
	}))
	defer srv.Close()
	c := &Client{Server: srv.URL}
	ctx := context.Background()

	var got bytes.Buffer
	if k, err := c.RestoreCache(ctx, 7, "czj_x", runnerapi.CacheRestoreRequest{Key: key}, &got); err != nil || k != key || got.String() != "archive" {
		t.Errorf("hit: %q, %q, %v", k, got.String(), err)
	}
	if k, err := c.RestoreCache(ctx, 7, "czj_x", runnerapi.CacheRestoreRequest{Key: "other"}, &got); err != nil || k != "" {
		t.Errorf("miss: %q, %v", k, err)
	}
	if saved, err := c.SaveCache(ctx, 7, "czj_x", key, "v", 7, strings.NewReader("archive")); err != nil || !saved || !bodyRead {
		t.Errorf("save: %v, %v, body read %v", saved, err, bodyRead)
	}
	for _, tt := range []struct{ key, want string }{{"big", "a cache can be at most 1 GiB"}, {"dup", ""}} {
		body := strings.NewReader("archive")
		saved, err := c.SaveCache(ctx, 7, "czj_x", tt.key, "v", 7, body)
		if saved || (err == nil) != (tt.want == "") || (err != nil && err.Error() != tt.want) {
			t.Errorf("%s: %v, %v", tt.key, saved, err)
		}
		if body.Len() != 7 {
			t.Errorf("%s: the archive was sent to a server that did not ask for it", tt.key)
		}
	}
	var se *StatusError
	if _, err := c.SaveCache(ctx, 7, "wrong", key, "v", 7, strings.NewReader("archive")); !errors.As(err, &se) || se.Code != http.StatusUnauthorized {
		t.Errorf("bad token: %v", err)
	}
}
