package gittransport_test

import (
	"testing"

	"github.com/go-git/go-billy/v5/memfs"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/storage/filesystem"

	"github.com/mkappworks-dev/cloudzilla-app/internal/gittransport"
)

// If the wrapped value ever satisfies PackfileWriter, go-git's UpdateObjectStorage takes its broken fast path and thin
// packs fail.
func TestWrapForReceive_HidesPackfileWriter(t *testing.T) {
	underlying := filesystem.NewStorage(memfs.New(), cache.NewObjectLRUDefault())

	// If filesystem.Storage stops implementing PackfileWriter, the wrapping is unnecessary and this whole package
	// should be reconsidered.
	if _, ok := any(underlying).(storer.PackfileWriter); !ok {
		t.Fatal("precondition violated: filesystem.Storage no longer implements storer.PackfileWriter")
	}

	wrapped := gittransport.WrapForReceive(underlying)

	if _, ok := wrapped.(storer.PackfileWriter); ok {
		t.Fatal("wrapped storer must NOT satisfy storer.PackfileWriter; interface-embedding wrapper is broken")
	}
}
