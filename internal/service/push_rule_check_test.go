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

func TestPushRuleCheckRefusesWhatItCannotFinish(t *testing.T) {
	st := memory.NewStorage()
	store := func(o interface {
		Encode(plumbing.EncodedObject) error
	}) plumbing.Hash {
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
