package runner

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path"
	"runtime"
	"slices"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
)

type cacheAPI interface {
	// RestoreCache writes the archive to w and returns the key it was saved under, "" on a miss.
	RestoreCache(ctx context.Context, jobID int64, token string, req runnerapi.CacheRestoreRequest, w io.Writer) (string, error)
	SaveCache(ctx context.Context, jobID int64, token, key, version string, size int64, r io.Reader) (bool, error)
}

// cacheEntry is one entry of a Job's cache: list with its expressions resolved.
type cacheEntry struct {
	Key         string
	RestoreKeys []string
	Paths       []string
	save        bool
}

// Each call walks the whole checkout and matches every pattern against every file.
const (
	maxHashCalls        = 50
	maxHashPatterns     = 100
	maxHashPatternBytes = 64 << 10
)

// resolveCaches needs the checkout for hashFiles. A cache it can't resolve is a line in the log and nothing more.
func (e *Executor) resolveCaches(ctx context.Context, job *jobState, checkout string, log io.Writer) {
	public := e.publicContext(job, runnerapi.StepSpec{})
	hashed := map[string]string{}
	public.HashFiles = func(patterns []string) (string, error) {
		id := strings.Join(patterns, "\x00")
		if sum, ok := hashed[id]; ok {
			return sum, nil
		}
		if len(patterns) > maxHashPatterns || len(id) > maxHashPatternBytes {
			return "", fmt.Errorf("hashFiles takes at most %d patterns and %d KiB of them", maxHashPatterns, maxHashPatternBytes>>10)
		}
		if len(hashed) == maxHashCalls {
			return "", fmt.Errorf("a job may hash at most %d sets of patterns", maxHashCalls)
		}
		sum, err := hashFiles(ctx, checkout, patterns)
		if err != nil {
			return "", err
		}
		if hashed[id] = sum; sum == "" {
			_, _ = fmt.Fprintf(log, "hashFiles: no file matches %.1000s\n", strings.Join(patterns, ", "))
		}
		return sum, nil
	}
	for i, c := range job.Caches {
		entry, err := resolveCache(c, public)
		if err != nil {
			_, _ = fmt.Fprintf(log, "Cache %d skipped: %v\n", i+1, err)
			continue
		}
		job.caches = append(job.caches, entry)
	}
}

func resolveCache(c runnerapi.CacheSpec, ctx workflow.Context) (cacheEntry, error) {
	var out cacheEntry
	var err error
	if out.Key, err = workflow.Interpolate(c.Key, ctx); err != nil {
		return out, err
	}
	for _, f := range []struct {
		from []string
		to   *[]string
	}{{c.Paths, &out.Paths}, {c.RestoreKeys, &out.RestoreKeys}} {
		for _, s := range f.from {
			v, err := workflow.Interpolate(s, ctx)
			if err != nil {
				return out, err
			}
			if v != "" {
				*f.to = append(*f.to, v)
			}
		}
	}
	return out, nil
}

// cachePath turns a declared path into one relative to the workspace volume.
func cachePath(p string) (string, error) {
	clean, inHome, err := workflow.CachePath(p)
	if err != nil {
		return "", err
	}
	if !inHome {
		return path.Join("src", clean), nil
	}
	return path.Join("home", clean), nil
}

func cachePaths(declared []string) ([]string, error) {
	out := make([]string, 0, len(declared))
	for _, p := range declared {
		rel, err := cachePath(p)
		if err != nil {
			return nil, err
		}
		out = append(out, rel)
	}
	if len(out) == 0 {
		return nil, errors.New("the cache names no path")
	}
	return out, nil
}

func cacheVersion(arch string, paths []string) string {
	b, _ := json.Marshal(append([]string{arch}, paths...))
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// restoreCache never fails the Job: note is a line for its log. save is false when the Job must not save the entry
// afterwards, because the key exists, the server refuses caches, or the unpacked files may be incomplete.
func (e *Executor) restoreCache(ctx context.Context, d docker, spec *runnerapi.JobSpec, container string, c cacheEntry) (save bool, note string) {
	paths, err := cachePaths(c.Paths)
	if err != nil {
		return false, "Cache skipped: " + err.Error()
	}
	tmp, err := os.CreateTemp("", "cz-runner-cache-*.tar.gz")
	if err != nil {
		return true, "Cache not restored: " + err.Error()
	}
	defer closeAndRemove(tmp)
	req := runnerapi.CacheRestoreRequest{Key: c.Key, RestoreKeys: c.RestoreKeys, Version: cacheVersion(runtime.GOARCH, paths)}
	key, err := e.API.RestoreCache(ctx, spec.JobID, spec.Token, req, tmp)
	if err != nil {
		var se *StatusError
		refused := errors.As(err, &se) && se.Code >= 400 && se.Code < 500
		return !refused, fmt.Sprintf("Cache %q not restored: %v", c.Key, err)
	}
	if key == "" {
		return true, fmt.Sprintf("Cache %q not found", c.Key)
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return true, fmt.Sprintf("Cache %q not restored: %v", key, err)
	}
	switch err := d.unpackCache(ctx, container, tmp); {
	case errors.Is(err, errNoTar):
		return false, fmt.Sprintf("Cache %q not restored: the image has no tar", key)
	case err != nil:
		return false, fmt.Sprintf("Cache %q was not fully restored, so this Job will not save it: %v", key, err)
	}
	return key != c.Key, fmt.Sprintf("Cache restored from %q", key)
}

// saveCache never fails the Job: the result is a line for its log.
func (e *Executor) saveCache(ctx context.Context, d docker, spec *runnerapi.JobSpec, container string, c cacheEntry) string {
	paths, err := cachePaths(c.Paths)
	if err != nil {
		return "Cache skipped: " + err.Error()
	}
	fail := func(err error) string { return fmt.Sprintf("Cache %q not saved: %v", c.Key, err) }
	tmp, err := os.CreateTemp("", "cz-runner-cache-*.tar.gz")
	if err != nil {
		return fail(err)
	}
	defer closeAndRemove(tmp)
	found, err := d.packCache(ctx, container, paths, tmp)
	if err != nil {
		return fail(err)
	}
	var missing []string
	for i, p := range c.Paths {
		if !found[i] {
			missing = append(missing, p)
		}
	}
	if len(missing) == len(paths) {
		return fail(errors.New("none of its paths exist"))
	}
	size, err := tmp.Seek(0, io.SeekEnd)
	if err != nil {
		return fail(err)
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return fail(err)
	}
	saved, err := e.API.SaveCache(ctx, spec.JobID, spec.Token, c.Key, cacheVersion(runtime.GOARCH, paths), size, tmp)
	if err != nil {
		return fail(err)
	}
	if !saved {
		return fmt.Sprintf("Cache %q already exists", c.Key)
	}
	note := fmt.Sprintf("Cache saved as %q", c.Key)
	if len(missing) > 0 {
		note += " without " + strings.Join(missing, ", ") + ", which do not exist"
	}
	return note
}

func closeAndRemove(f *os.File) {
	_ = f.Close()
	_ = os.Remove(f.Name())
}

var errNoTar = errors.New("no tar")

const noTarExit = 96

// The umask makes the parents tar creates 0777, which archiveTree counts on.
var unpackScript = fmt.Sprintf(`command -v tar >/dev/null 2>&1 || exit %d; umask 0; exec tar -xpf - -C "$1"`, noTarExit)

// unpackCache runs tar in the container as the Job's user, so a hostile path or link in the archive reaches nothing a
// Step could not.
func (d docker) unpackCache(ctx context.Context, container string, archive io.Reader) error {
	zr, err := gzip.NewReader(archive)
	if err != nil {
		return err
	}
	err = d.run(ctx, zr, "exec", "-i", "--", container, "sh", "-c", unpackScript, "sh", workspaceDir)
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == noTarExit {
		return errNoTar
	}
	return err
}

// packCache archives the paths, relative to the workspace, and reports which of them exist.
func (d docker) packCache(ctx context.Context, container string, paths []string, w io.Writer) (found []bool, err error) {
	zw, err := gzip.NewWriterLevel(w, gzip.BestSpeed)
	if err != nil {
		return nil, err
	}
	tree := newArchiveTree(zw)
	for _, p := range paths {
		ok, err := d.copyInto(ctx, container, p, tree)
		if err != nil {
			return nil, err
		}
		found = append(found, ok)
	}
	if err := tree.close(); err != nil {
		return nil, err
	}
	return found, zw.Close()
}

func (d docker) copyInto(ctx context.Context, container, p string, tree *archiveTree) (found bool, err error) {
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cp := d.cmd(cctx, "cp", container+":"+path.Join(workspaceDir, p), "-")
	var stderr bytes.Buffer
	cp.Stderr = &stderr
	stdout, err := cp.StdoutPipe()
	if err != nil {
		return false, err
	}
	if err := cp.Start(); err != nil {
		return false, err
	}
	if err := tree.add(stdout, p); err != nil {
		cancel()
		_ = cp.Wait()
		return false, err
	}
	_, _ = io.Copy(io.Discard, stdout)
	if err := cp.Wait(); err != nil {
		msg := strings.ToLower(stderr.String())
		if strings.Contains(msg, "could not find the file") || strings.Contains(msg, "no such file") {
			return false, nil
		}
		return false, fmt.Errorf("copy %s: %w: %s", p, err, strings.TrimSpace(trimOut(stderr.Bytes())))
	}
	return true, nil
}

// archiveTree writes entries so that a user who owns none of the checkout can unpack them again. tar would set the mode
// of every directory it is given, which fails on the root-owned 0777 ones, so those are left for it to create. A
// read-only directory, such as Go's module cache has, comes last, when nothing has to be created in it any more.
// BusyBox's tar still leaves it writable.
type archiveTree struct {
	tw              *tar.Writer
	empty, readOnly map[string]*tar.Header
}

func newArchiveTree(w io.Writer) *archiveTree {
	return &archiveTree{tw: tar.NewWriter(w), empty: map[string]*tar.Header{}, readOnly: map[string]*tar.Header{}}
}

// add takes the output of docker cp for p, whose entries are named from p's last element.
func (a *archiveTree) add(r io.Reader, p string) error {
	base := path.Base(p)
	rename := func(name string) (string, bool) {
		name = path.Clean(name)
		if name != base && !strings.HasPrefix(name, base+"/") {
			return "", false
		}
		return path.Join(path.Dir(p), name), true
	}
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read archive: %w", err)
		}
		name, ok := rename(h.Name)
		if !ok {
			continue
		}
		out := &tar.Header{Name: name, Typeflag: h.Typeflag, Mode: h.Mode & 0o777, ModTime: h.ModTime}
		switch h.Typeflag {
		case tar.TypeReg:
			out.Size = h.Size
		case tar.TypeSymlink:
			out.Linkname = h.Linkname
		case tar.TypeLink:
			if out.Linkname, ok = rename(h.Linkname); !ok {
				continue
			}
		case tar.TypeDir:
			out.Name += "/"
		default:
			continue
		}
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			delete(a.empty, dir)
		}
		if h.Typeflag == tar.TypeDir {
			if out.Mode == 0o777 {
				a.empty[name] = out
				continue
			}
			if out.Mode&0o700 != 0o700 {
				a.readOnly[name] = out
				continue
			}
		}
		if err := a.tw.WriteHeader(out); err != nil {
			return err
		}
		if _, err := io.Copy(a.tw, tr); err != nil {
			return err
		}
	}
}

func (a *archiveTree) close() error {
	for _, dirs := range []map[string]*tar.Header{a.empty, a.readOnly} {
		// Deepest first: a parent without x would hide the directories below it.
		for _, name := range slices.Backward(slices.Sorted(maps.Keys(dirs))) {
			if err := a.tw.WriteHeader(dirs[name]); err != nil {
				return err
			}
		}
	}
	return a.tw.Close()
}

// StatusError is a refusal by the server.
type StatusError struct {
	Code int
	Msg  string
}

func (e *StatusError) Error() string {
	var body struct {
		Error string `json:"error"`
	}
	if json.Unmarshal([]byte(e.Msg), &body) == nil && body.Error != "" {
		return body.Error
	}
	return fmt.Sprintf("the server answered %d %s", e.Code, http.StatusText(e.Code))
}
