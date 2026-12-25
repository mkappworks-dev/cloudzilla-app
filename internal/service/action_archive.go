package service

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
)

const (
	tarBlock = 512
	// Deeper than any real path: a tar name of that length still fits the tools that unpack it.
	maxArchiveDepth = 64
)

type actionTooLargeError struct{ limit int64 }

func (e *actionTooLargeError) Error() string {
	return "it is larger than ci.max_action_bytes (" + FormatBytes(e.limit) + ")"
}

type archiveWriter struct {
	repo *gogit.Repository
	tar  *tar.Writer
	when time.Time
	left int64
	max  int64
}

// writeActionArchive writes the commit's tree as a gzipped tar, with no file ever on disk. Submodules are left out.
func writeActionArchive(w io.Writer, repo *gogit.Repository, commit *object.Commit, limit int64) error {
	gz := gzip.NewWriter(w)
	a := &archiveWriter{repo: repo, tar: tar.NewWriter(gz), when: commit.Committer.When, left: limit, max: limit}
	if err := a.dir(commit.TreeHash, "", 0); err != nil {
		return err
	}
	return errors.Join(a.tar.Close(), gz.Close())
}

// Every entry costs something, or a small tree that repeats itself would never end.
func (a *archiveWriter) spend(n int64) error {
	if a.left -= tarBlock + n; a.left < 0 {
		return &actionTooLargeError{a.max}
	}
	return nil
}

func (a *archiveWriter) dir(hash plumbing.Hash, prefix string, depth int) error {
	if depth > maxArchiveDepth {
		return fmt.Errorf("its directories are nested more than %d deep", maxArchiveDepth)
	}
	entries, err := treeEntries(a.repo, hash)
	if err != nil {
		return err
	}
	if !canonicalTree(entries) {
		return errors.New("its git tree is malformed")
	}
	for _, e := range entries {
		if e.Name == "" || e.Name == "." || e.Name == ".." || strings.EqualFold(e.Name, ".git") || strings.ContainsAny(e.Name, "/\x00") {
			return fmt.Errorf("its git tree holds the name %q", e.Name)
		}
		name := path.Join(prefix, e.Name)
		switch {
		case e.Mode == filemode.Submodule:
			err = nil
		case e.Mode == filemode.Dir:
			if err = a.spend(0); err == nil {
				err = a.dir(e.Hash, name, depth+1)
			}
		case e.Mode == filemode.Symlink || e.Mode.IsFile():
			err = a.file(name, e)
		default:
			err = fmt.Errorf("its git tree holds %q with the mode %o", name, uint32(e.Mode))
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (a *archiveWriter) file(name string, e object.TreeEntry) error {
	// Before the object is read, which can hold all of it in memory.
	size, err := a.repo.Storer.EncodedObjectSize(e.Hash)
	if err != nil {
		return err
	}
	if err := a.spend(size); err != nil {
		return err
	}
	blob, err := a.repo.BlobObject(e.Hash)
	if err != nil {
		return err
	}
	h := &tar.Header{Name: name, Mode: 0o644, Size: blob.Size, ModTime: a.when, Typeflag: tar.TypeReg}
	if e.Mode == filemode.Executable {
		h.Mode = 0o755
	}
	if e.Mode == filemode.Symlink {
		target, err := readWorkflowBlob(blob)
		if err != nil {
			return err
		}
		h.Typeflag, h.Linkname, h.Size = tar.TypeSymlink, string(target), 0
		return a.tar.WriteHeader(h)
	}
	if err := a.tar.WriteHeader(h); err != nil {
		return err
	}
	r, err := blob.Reader()
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	_, err = io.Copy(a.tar, r)
	return err
}

// ciFilesIn returns the YAML files of an archive that writeActionArchive made.
func ciFilesIn(r io.Reader) (map[string][]byte, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	for tr := tar.NewReader(gz); ; {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return files, nil
		}
		if err != nil {
			return nil, err
		}
		if h.Typeflag != tar.TypeReg || h.Size > maxWorkflowFileBytes || !strings.HasSuffix(h.Name, ".yml") && !strings.HasSuffix(h.Name, ".yaml") {
			continue
		}
		if files[h.Name], err = io.ReadAll(tr); err != nil {
			return nil, err
		}
	}
}
