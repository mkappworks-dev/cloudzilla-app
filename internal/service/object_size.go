package service

import (
	"errors"
	"io/fs"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/objfile"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/storage/filesystem"
)

// go-git's EncodedObjectSize leaves the file of a loose object open until the garbage collector runs, so loose ones are
// read here.
func objectSize(st storer.EncodedObjectStorer, h plumbing.Hash) (size int64, err error) {
	switch wrapped := st.(type) {
	case pinnedStorer:
		return objectSize(wrapped.Storer, h)
	case refViewStorer:
		return objectSize(wrapped.Storer, h)
	case fallbackStorer:
		// Not the head, whose objects the viewer may not be allowed to see.
		return objectSize(wrapped.Storer, h)
	case forkHeadStorer:
		size, err := objectSize(wrapped.Storer, h)
		if errors.Is(err, plumbing.ErrObjectNotFound) {
			return objectSize(wrapped.head, h)
		}
		return size, err
	}
	disk, ok := st.(*filesystem.Storage)
	if !ok {
		return st.EncodedObjectSize(h)
	}
	files, name := disk.Filesystem(), h.String()
	f, err := files.Open(files.Join("objects", name[:2], name[2:]))
	if errors.Is(err, fs.ErrNotExist) {
		return st.EncodedObjectSize(h)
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
