package gitref

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/go-git/go-billy/v5/osfs"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/storage/filesystem"
)

// Replace points name at to, whatever it held. A reader sees the old or the new commit, where go-git's SetReference empties
// the file first and a read at that moment fails. Only for a ref that Move never writes: Replace takes no lock.
func Replace(gitDir string, name plumbing.ReferenceName, to plumbing.Hash) error {
	if err := name.Validate(); err != nil {
		return fmt.Errorf("ref %q: %w", name, err)
	}
	path := filepath.Join(gitDir, filepath.FromSlash(name.String()))
	tmp, err := prepare(gitDir, path, to)
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp) }()
	return os.Rename(tmp, path)
}

// moveOnDisk swaps the whole file, as Replace does, while it holds go-git's own lock on the ref.
func moveOnDisk(st *filesystem.Storage, name plumbing.ReferenceName, from, to plumbing.Hash) error {
	gitDir := st.Filesystem().Root()
	path := filepath.Join(gitDir, filepath.FromSlash(name.String()))
	tmp, err := prepare(gitDir, path, to)
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp) }()

	// Each retry follows a write by somebody else. The limit is for a file that can't be opened or made, as a broken symlink.
	for range 100 {
		if err := holds(st, name, from); err != nil {
			return err
		}
		retry, err := swapLocked(st, gitDir, tmp, path, name, from)
		if errors.Is(err, fs.ErrNotExist) {
			// The ref is new or only in packed-refs, so there is no file to lock. Link fails when somebody else made one first.
			err = os.Link(tmp, path)
			retry = errors.Is(err, fs.ErrExist)
			if err != nil && !retry {
				// Some file systems have no hard links.
				return setByGoGit(st, name, from, to)
			}
		}
		if !retry {
			return err
		}
	}
	return ErrMoved
}

// swapLocked asks for a retry when path became another file before the lock was there.
func swapLocked(st *filesystem.Storage, gitDir, tmp, path string, name plumbing.ReferenceName, from plumbing.Hash) (retry bool, err error) {
	// Only a bound file system hands out files that have Stat.
	f, err := osfs.New(gitDir, osfs.WithBoundOS()).OpenFile(name.String(), os.O_RDWR, 0)
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()
	if err := f.Lock(); err != nil {
		return false, fmt.Errorf("lock ref %q: %w", name, err)
	}
	opened, ok := f.(interface{ Stat() (fs.FileInfo, error) })
	if !ok {
		return false, fmt.Errorf("ref %q: %T has no Stat", name, f)
	}
	locked, err := opened.Stat()
	if err != nil {
		return false, err
	}
	now, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) || err == nil && !os.SameFile(locked, now) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if err := holds(st, name, from); err != nil {
		return false, err
	}
	return false, os.Rename(tmp, path)
}

// prepare writes the ref file outside refs/, where a listing would take it for a ref, and makes the folder of path.
func prepare(gitDir, path string, to plumbing.Hash) (tmp string, err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(gitDir, "tmp_ref_*")
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(to.String() + "\n")
	if err == nil {
		err = f.Chmod(0o644)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}
