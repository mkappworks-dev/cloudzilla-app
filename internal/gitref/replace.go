package gitref

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/go-git/go-git/v5/plumbing"
)

// Replace points name at to, whatever it held. A reader sees the old or the new commit, where go-git's SetReference empties
// the file first and a read at that moment fails. Only for a ref that Move never writes: the rename escapes go-git's lock.
func Replace(gitDir string, name plumbing.ReferenceName, to plumbing.Hash) (err error) {
	if err := name.Validate(); err != nil {
		return fmt.Errorf("ref %q: %w", name, err)
	}
	path := filepath.Join(gitDir, filepath.FromSlash(name.String()))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	// Outside refs/, where a listing would take it for a ref.
	f, err := os.CreateTemp(gitDir, "tmp_ref_*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(f.Name())
		}
	}()
	_, err = f.WriteString(to.String() + "\n")
	if err == nil {
		err = f.Chmod(0o644)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
