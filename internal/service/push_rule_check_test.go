package service

import (
	"errors"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/memory"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func pushRuleCheck(t *testing.T, repo *gogit.Repository, rules model.PushRules) *PushRuleCheck {
	t.Helper()
	compiled, err := compilePushRules(&rules)
	if err != nil {
		t.Fatal(err)
	}
	c := (&PushRuleService{}).Begin(t.Context(), &model.Repository{ID: 1}, repo, 1)
	c.load = func() (*compiledPushRules, error) { return compiled, nil }
	return c
}

func TestPushRuleCheckWithoutRulesReadsNothing(t *testing.T) {
	c := pushRuleCheck(t, nil, model.PushRules{})
	if err := c.Check(t.Context(), "refs/heads/main", plumbing.NewHash("01")); err != nil {
		t.Fatal(err)
	}

	c = pushRuleCheck(t, nil, model.PushRules{CommitMessagePattern: "^feat"}).WithoutMessages()
	if err := c.Check(t.Context(), "refs/heads/main", plumbing.NewHash("01")); err != nil {
		t.Fatal(err)
	}
}

type encoder interface {
	Encode(plumbing.EncodedObject) error
}

func storeObject(t *testing.T, st *memory.Storage, o encoder) plumbing.Hash {
	t.Helper()
	obj := st.NewEncodedObject()
	if err := o.Encode(obj); err != nil {
		t.Fatal(err)
	}
	h, err := st.SetEncodedObject(obj)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestPushRuleCheckSizeIsNotFooledByAnEntryOfAnotherKind(t *testing.T) {
	st := memory.NewStorage()
	store := func(o encoder) plumbing.Hash { return storeObject(t, st, o) }
	blob := st.NewEncodedObject()
	blob.SetType(plumbing.BlobObject)
	w, _ := blob.Writer()
	_, _ = w.Write([]byte(strings.Repeat("x", 500)))
	big, err := st.SetEncodedObject(blob)
	if err != nil {
		t.Fatal(err)
	}
	folder := store(&object.Tree{Entries: []object.TreeEntry{{Name: "big", Mode: filemode.Regular, Hash: big}}})
	sig := object.Signature{Name: "A", Email: "a@example.com", When: time.Unix(1, 0)}

	for name, c := range map[string]struct {
		hash          plumbing.Hash
		before, after filemode.FileMode
	}{
		"submodule then file": {big, filemode.Submodule, filemode.Regular},
		"file then folder":    {folder, filemode.Regular, filemode.Dir},
	} {
		var tip plumbing.Hash
		var parents []plumbing.Hash
		for _, mode := range []filemode.FileMode{c.before, c.after} {
			tree := store(&object.Tree{Entries: []object.TreeEntry{{Name: "x", Mode: mode, Hash: c.hash}}})
			tip = store(&object.Commit{Author: sig, Committer: sig, Message: "m", TreeHash: tree, ParentHashes: parents})
			parents = []plumbing.Hash{tip}
		}
		repo, err := gogit.Open(st, nil)
		if errors.Is(err, gogit.ErrRepositoryNotExists) {
			repo, err = gogit.Init(st, nil)
		}
		if err != nil {
			t.Fatal(err)
		}
		before, err := repo.CommitObject(tip)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.SetReference(plumbing.NewHashReference("refs/heads/before", before.ParentHashes[0])); err != nil {
			t.Fatal(err)
		}
		if err := pushRuleCheck(t, repo, model.PushRules{MaxFileBytes: 100}).Check(t.Context(), "refs/heads/main", tip); !errors.Is(err, ErrFileTooLarge) {
			t.Errorf("%s: err = %v, want ErrFileTooLarge", name, err)
		}
	}
}

func TestPushRuleCheckRefusesWhatItCannotFinish(t *testing.T) {
	st := memory.NewStorage()
	store := func(o encoder) plumbing.Hash { return storeObject(t, st, o) }
	tree := store(&object.Tree{})
	for range maxTreePath/200 + 1 {
		tree = store(&object.Tree{Entries: []object.TreeEntry{{Name: strings.Repeat("d", 200), Mode: filemode.Dir, Hash: tree}}})
	}
	sig := object.Signature{Name: "A", Email: "a@example.com", When: time.Unix(1, 0)}
	tip := store(&object.Commit{Author: sig, Committer: sig, Message: "deep", TreeHash: tree})
	repo, err := gogit.Init(st, nil)
	if err != nil {
		t.Fatal(err)
	}

	for name, rules := range map[string]model.PushRules{
		"size":  {MaxFileBytes: 1},
		"paths": {ProtectedPaths: []string{"a"}},
	} {
		if err := pushRuleCheck(t, repo, rules).Check(t.Context(), "refs/heads/main", tip); !errors.Is(err, ErrTooMuchToCheck) {
			t.Errorf("%s: err = %v, want ErrTooMuchToCheck", name, err)
		}
	}

	missing := plumbing.NewHash("abcd")
	if err := pushRuleCheck(t, repo, model.PushRules{MaxFileBytes: 1}).Check(t.Context(), "refs/heads/main", missing); !errors.Is(err, ErrRuleCheckFailed) {
		t.Errorf("missing object: err = %v, want ErrRuleCheckFailed", err)
	}
}
