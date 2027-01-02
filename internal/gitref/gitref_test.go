package gitref_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/storage/filesystem"

	"github.com/mkappworks-dev/cloudzilla-app/internal/gitref"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

var (
	mainRef  = plumbing.NewBranchReferenceName("main")
	freshRef = plumbing.NewBranchReferenceName("fresh")
)

type refRepo struct {
	repo              *gogit.Repository
	base, next, other plumbing.Hash
}

func newRefRepo(t *testing.T) *refRepo {
	t.Helper()
	repo, err := gogit.PlainInit(t.TempDir(), true)
	if err != nil {
		t.Fatalf("init bare repo: %v", err)
	}
	r := &refRepo{repo: repo}
	r.base = testutil.WriteCommit(t, repo.Storer, "base")
	r.next = testutil.WriteCommit(t, repo.Storer, "next", r.base)
	r.other = testutil.WriteCommit(t, repo.Storer, "other", r.base)
	r.set(t, mainRef, r.base)
	return r
}

func (r *refRepo) set(t *testing.T, name plumbing.ReferenceName, h plumbing.Hash) {
	t.Helper()
	if err := r.repo.Storer.SetReference(plumbing.NewHashReference(name, h)); err != nil {
		t.Fatalf("set %s: %v", name, err)
	}
}

func (r *refRepo) get(t *testing.T, name plumbing.ReferenceName) plumbing.Hash {
	t.Helper()
	ref, err := r.repo.Storer.Reference(name)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return ref.Hash()
}

func (r *refRepo) assertRefsListable(t *testing.T) {
	t.Helper()
	refs, err := r.repo.References()
	if err != nil {
		t.Fatalf("list refs: %v", err)
	}
	if err := refs.ForEach(func(*plumbing.Reference) error { return nil }); err != nil {
		t.Errorf("list refs: %v", err)
	}
}

func TestMove_UpdatesCreatesAndDeletes(t *testing.T) {
	r := newRefRepo(t)

	if err := gitref.Move(r.repo.Storer, mainRef, r.base, r.next); err != nil {
		t.Fatalf("update main: %v", err)
	}
	if got := r.get(t, mainRef); got != r.next {
		t.Errorf("main = %s, want %s", got, r.next)
	}

	if err := gitref.Move(r.repo.Storer, freshRef, plumbing.ZeroHash, r.base); err != nil {
		t.Fatalf("create fresh: %v", err)
	}
	if got := r.get(t, freshRef); got != r.base {
		t.Errorf("fresh = %s, want %s", got, r.base)
	}

	if err := gitref.Move(r.repo.Storer, mainRef, r.next, plumbing.ZeroHash); err != nil {
		t.Fatalf("delete main: %v", err)
	}
	if _, err := r.repo.Storer.Reference(mainRef); !errors.Is(err, plumbing.ErrReferenceNotFound) {
		t.Errorf("read deleted main: err = %v, want ErrReferenceNotFound", err)
	}
	r.assertRefsListable(t)
}

// A ref that exists only in packed-refs has no loose file to compare against.
func TestMove_PackedRef(t *testing.T) {
	r := newRefRepo(t)
	if err := r.repo.Storer.PackRefs(); err != nil {
		t.Fatalf("pack refs: %v", err)
	}

	if err := gitref.Move(r.repo.Storer, mainRef, r.other, r.next); !errors.Is(err, gitref.ErrMoved) {
		t.Errorf("stale update: err = %v, want ErrMoved", err)
	}
	if err := gitref.Move(r.repo.Storer, mainRef, r.base, r.next); err != nil {
		t.Fatalf("update main: %v", err)
	}
	if got := r.get(t, mainRef); got != r.next {
		t.Errorf("main = %s, want %s", got, r.next)
	}
	r.assertRefsListable(t)
}

func TestMove_RefMovedSinceRead(t *testing.T) {
	for _, tc := range []struct {
		name string
		to   func(*refRepo) plumbing.Hash
	}{
		{"update", func(r *refRepo) plumbing.Hash { return r.next }},
		{"delete", func(*refRepo) plumbing.Hash { return plumbing.ZeroHash }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRefRepo(t)
			r.set(t, mainRef, r.other)

			err := gitref.Move(r.repo.Storer, mainRef, r.base, tc.to(r))
			if !errors.Is(err, gitref.ErrMoved) {
				t.Errorf("err = %v, want ErrMoved", err)
			}
			if got := r.get(t, mainRef); got != r.other {
				t.Errorf("main = %s, want %s", got, r.other)
			}
		})
	}
}

func TestMove_RefCreatedSinceRead(t *testing.T) {
	r := newRefRepo(t)
	r.set(t, freshRef, r.other)

	err := gitref.Move(r.repo.Storer, freshRef, plumbing.ZeroHash, r.next)
	if !errors.Is(err, gitref.ErrMoved) {
		t.Errorf("err = %v, want ErrMoved", err)
	}
	if got := r.get(t, freshRef); got != r.other {
		t.Errorf("fresh = %s, want %s", got, r.other)
	}
}

func TestMove_RefDeletedSinceRead(t *testing.T) {
	r := newRefRepo(t)
	if err := r.repo.Storer.RemoveReference(mainRef); err != nil {
		t.Fatalf("delete main: %v", err)
	}

	if err := gitref.Move(r.repo.Storer, mainRef, r.base, r.next); !errors.Is(err, gitref.ErrMoved) {
		t.Errorf("err = %v, want ErrMoved", err)
	}
	r.assertRefsListable(t)
}

func TestMove_ReadersNeverMissTheRef(t *testing.T) {
	r := newRefRepo(t)
	dir := r.repo.Storer.(*filesystem.Storage).Filesystem().Root()

	done := make(chan struct{})
	var moveErr error
	go func() {
		defer close(done)
		from, to := r.base, r.next
		for range 1000 {
			if moveErr = gitref.Move(r.repo.Storer, mainRef, from, to); moveErr != nil {
				return
			}
			from, to = to, from
		}
	}()
	reader, err := gogit.PlainOpen(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	for moving := true; moving; {
		select {
		case <-done:
			moving = false
		default:
		}
		ref, err := reader.Storer.Reference(mainRef)
		if err != nil || ref.Hash() != r.base && ref.Hash() != r.next {
			t.Errorf("read main = %v, %v, want the old or the new commit", ref, err)
			break
		}
		if _, err := reader.Storer.IterReferences(); err != nil {
			t.Errorf("list refs: %v", err)
			break
		}
	}
	<-done
	if moveErr != nil {
		t.Errorf("move: %v", moveErr)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "tmp_ref_*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestMove_OneOfManyWritersWins(t *testing.T) {
	for _, tc := range []struct {
		name  string
		from  func(*refRepo) plumbing.Hash
		setUp func(*testing.T, *refRepo)
	}{
		{"update", func(r *refRepo) plumbing.Hash { return r.base }, func(*testing.T, *refRepo) {}},
		{"create", func(*refRepo) plumbing.Hash { return plumbing.ZeroHash }, func(t *testing.T, r *refRepo) {
			if err := r.repo.Storer.RemoveReference(mainRef); err != nil {
				t.Fatalf("delete main: %v", err)
			}
		}},
		{"packed", func(r *refRepo) plumbing.Hash { return r.base }, func(t *testing.T, r *refRepo) {
			if err := r.repo.Storer.PackRefs(); err != nil {
				t.Fatalf("pack refs: %v", err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for range 20 {
				r := newRefRepo(t)
				tc.setUp(t, r)
				from := tc.from(r)

				const writers = 8
				var targets [writers]plumbing.Hash
				for i := range targets {
					targets[i] = testutil.WriteCommit(t, r.repo.Storer, fmt.Sprint("writer ", i), r.base)
				}
				var errs [writers]error
				var wg sync.WaitGroup
				start := make(chan struct{})
				for i := range writers {
					wg.Go(func() {
						<-start
						errs[i] = gitref.Move(r.repo.Storer, mainRef, from, targets[i])
					})
				}
				close(start)
				wg.Wait()

				won := -1
				for i, err := range errs {
					switch {
					case err == nil && won >= 0:
						t.Fatalf("writers %d and %d both moved main", won, i)
					case err == nil:
						won = i
					case !errors.Is(err, gitref.ErrMoved):
						t.Fatalf("writer %d: err = %v, want ErrMoved", i, err)
					}
				}
				if won < 0 {
					t.Fatal("no writer moved main")
				}
				if got := r.get(t, mainRef); got != targets[won] {
					t.Fatalf("main = %s, want %s of the writer that won", got, targets[won])
				}
			}
		})
	}
}

// An interrupted write by go-git leaves an empty file, which reads as a ref that doesn't exist.
func TestMove_OverAnEmptyRefFile(t *testing.T) {
	r := newRefRepo(t)
	path := filepath.Join(r.repo.Storer.(*filesystem.Storage).Filesystem().Root(), "refs", "heads", "fresh")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := gitref.Move(r.repo.Storer, freshRef, plumbing.ZeroHash, r.next); err != nil {
		t.Fatalf("create fresh: %v", err)
	}
	if got := r.get(t, freshRef); got != r.next {
		t.Errorf("fresh = %s, want %s", got, r.next)
	}
	r.assertRefsListable(t)
}
