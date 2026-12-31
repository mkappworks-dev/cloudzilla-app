package service

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage"
	"github.com/go-git/go-git/v5/storage/memory"
	"github.com/go-git/go-git/v5/storage/transactional"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestObjectSizes_CloseLooseObjects(t *testing.T) {
	const count = 100
	root := t.TempDir()
	dir := filepath.Join(root, "o", "r.git")
	made, err := gogit.PlainInit(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"big.png": strings.Repeat("x", 2000)}
	for i := range count {
		files[fmt.Sprintf("f%d.md", i)] = fmt.Sprintf("%s%d\n", pushLFSPointer(pushLFSOID), i)
		files[fmt.Sprintf("f%d.png", i)] = fmt.Sprintf("image %d\n", i)
	}
	base := commitFiles(t, made.Storer, map[string]string{"README": "hi\n"})
	setRef(t, made.Storer, "refs/heads/main", base)
	tip := commitFiles(t, made.Storer, files, base)

	code := &CodeService{cfg: config.GitConfig{ReposRoot: root}}
	view := FullViewOf("o", "r")
	type repoCase struct {
		repo   *gogit.Repository
		commit *object.Commit
		tree   *object.Tree
	}
	calls := map[string]func(t *testing.T, r repoCase) error{
		"action archive": func(t *testing.T, r repoCase) error {
			return writeActionArchive(t.Context(), io.Discard, r.repo, r.commit, 1<<30)
		},
		"LFS pointers": func(t *testing.T, r repoCase) error {
			var hashes []plumbing.Hash
			for _, e := range r.tree.Entries {
				hashes = append(hashes, e.Hash)
			}
			got, err := pointersAmong(r.repo, hashes)
			if len(got) != count {
				t.Errorf("found %d pointers, want %d", len(got), count)
			}
			return err
		},
		"commit patch": func(t *testing.T, _ repoCase) error {
			return code.WriteCommitPatch(t.Context(), view, tip.String(), PatchFormatMail, io.Discard)
		},
		"contents API": func(t *testing.T, _ repoCase) error {
			_, d, err := code.APIContents(t.Context(), view, tip.String(), "", 0)
			if err == nil && (len(d.Entries) != len(files) || d.Entries[0].Size != 2000) {
				t.Errorf("listed %d entries, the first with %d bytes", len(d.Entries), d.Entries[0].Size)
			}
			return err
		},
		"wiki versions": func(t *testing.T, r repoCase) error {
			for _, e := range r.tree.Entries {
				if got, err := readWikiBlob(r.repo, e.Hash); err != nil || got != files[e.Name] {
					return fmt.Errorf("%s: %q, %w", e.Name, got, err)
				}
			}
			return nil
		},
		"imported images": func(t *testing.T, r repoCase) error {
			for i := range count {
				body := imageIn(r.repo, r.commit, fmt.Sprintf("f%d.png", i))
				if body == nil {
					return errors.New("no image")
				}
				_ = body.Close()
			}
			return nil
		},
		"imported wiki": func(t *testing.T, _ repoCase) error {
			setRef(t, made.Storer, "HEAD", tip)
			defer setRef(t, made.Storer, "HEAD", base)
			w, err := (&recordImporter{}).openImportedWiki(t.Context(), dir)
			if err == nil && len(w.files) != len(files) {
				t.Errorf("kept %d files, want %d", len(w.files), len(files))
			}
			return err
		},
		"LFS push check": func(t *testing.T, r repoCase) error {
			got, err := newLFSPushCheck(nil, &model.Repository{}, r.repo.Storer, 0).pointersOf(t.Context(), r.commit)
			if len(got) != count {
				t.Errorf("found %d pointers, want %d", len(got), count)
			}
			return err
		},
		"push rules": func(t *testing.T, r repoCase) error {
			for limit, refused := range map[int64]bool{1999: true, 2000: false} {
				err := pushRuleCheck(t, r.repo, model.PushRules{MaxFileBytes: limit}).Check(t.Context(), "refs/heads/new", tip)
				if errors.Is(err, ErrFileTooLarge) != refused || !refused && err != nil {
					t.Errorf("limit %d: %v", limit, err)
				}
			}
			return nil
		},
	}
	run := func(t *testing.T) {
		for name, call := range calls {
			t.Run(name, func(t *testing.T) {
				// A cache that another call filled would hide a read.
				repo, err := gogit.PlainOpen(dir)
				if err != nil {
					t.Fatal(err)
				}
				commit, err := repo.CommitObject(tip)
				if err != nil {
					t.Fatal(err)
				}
				tree, err := commit.Tree()
				if err != nil {
					t.Fatal(err)
				}
				// A collection would close the files that were forgotten.
				defer debug.SetGCPercent(debug.SetGCPercent(-1))
				before := testutil.OpenFiles(t)
				if err := call(t, repoCase{repo, commit, tree}); err != nil {
					t.Fatal(err)
				}
				if n := testutil.OpenFiles(t) - before; n > count/4 {
					t.Errorf("left %d files open", n)
				}
			})
		}
	}
	t.Run("loose", run)

	// Packing takes only what a ref reaches, and the push rules only what none does.
	const keep = "refs/heads/keep"
	setRef(t, made.Storer, keep, tip)
	if err := made.RepackObjects(&gogit.RepackConfig{}); err != nil {
		t.Fatal(err)
	}
	if err := made.Storer.RemoveReference(keep); err != nil {
		t.Fatal(err)
	}
	if loose, err := filepath.Glob(filepath.Join(dir, "objects", "??", "*")); err != nil || len(loose) > 0 {
		t.Fatalf("%d objects are still loose, %v", len(loose), err)
	}
	t.Run("packed", run)
}

func TestObjectSize_AnswersAsTheStorerDoes(t *testing.T) {
	open := func() *gogit.Repository {
		repo, err := gogit.PlainInit(t.TempDir(), true)
		if err != nil {
			t.Fatal(err)
		}
		return repo
	}
	base, fork := open(), open()
	packed := commitFiles(t, base.Storer, map[string]string{"a": "packed"})
	setRef(t, base.Storer, "refs/heads/main", packed)
	if err := base.RepackObjects(&gogit.RepackConfig{}); err != nil {
		t.Fatal(err)
	}
	loose := putBlob(t, base.Storer, "loose")
	forkOnly := putBlob(t, fork.Storer, "only in the fork")

	view := refViewStorer{Storer: base.Storer}
	forkView := refViewStorer{Storer: fork.Storer}
	for name, st := range map[string]storage.Storer{
		"on disk":          base.Storer,
		"a view":           view,
		"with a fork":      fallbackStorer{base.Storer, fork.Storer},
		"a view of both":   fallbackStorer{view, forkView},
		"writes in memory": transactional.NewStorage(view, memory.NewStorage()),
	} {
		for h, found := range map[plumbing.Hash]bool{packed: true, loose: true, forkOnly: false, plumbing.ZeroHash: false} {
			want, wantErr := st.EncodedObjectSize(h)
			got, err := objectSize(st, h)
			if got != want || !errors.Is(err, wantErr) {
				t.Errorf("%s: objectSize(%s) = %d, %v, want %d, %v", name, h, got, err, want, wantErr)
			}
			if !found && !errors.Is(err, plumbing.ErrObjectNotFound) || found && err != nil {
				t.Errorf("%s: objectSize(%s): %v, want it found %v", name, h, err, found)
			}
		}
	}
}
