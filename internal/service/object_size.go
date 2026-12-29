package service

import (
	"errors"
	"io/fs"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/objfile"
	"github.com/go-git/go-git/v5/storage/filesystem"
)

// go-git's EncodedObjectSize leaves the file of a loose object open until the garbage collector runs, so loose ones are
// read here.
func objectSize(repo *gogit.Repository, h plumbing.Hash) (size int64, err error) {
	own, err := unfiltered(repo)
	if err != nil {
		return 0, err
	}
	st, ok := own.Storer.(*filesystem.Storage)
	if !ok {
		return repo.Storer.EncodedObjectSize(h)
	}
	files, name := st.Filesystem(), h.String()
	f, err := files.Open(files.Join("objects", name[:2], name[2:]))
	if errors.Is(err, fs.ErrNotExist) {
		return repo.Storer.EncodedObjectSize(h)
	}
	if err != nil {
		return 0, err
	}
	defer func() { _ = f.Close() }()
	r, err := objfile.NewReader(f)
	if err != nil {
		return 0, err
	}
	defer func() { _ = r.Close() }()
	_, size, err = r.Header()
	return size, err
}
