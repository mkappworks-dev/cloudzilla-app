package service

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	czconfig "github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/gitref"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

var tipTestAuthor = GitAuthor{Name: "Tester", Email: "tester@example.com"}

// mainPushed and featurePushed are commits on top of each tip that no branch points at yet: the pushes a test lands.
type tipTestRepo struct {
	svc                       *CodeService
	root, owner, name, gitDir string
	repo                      *gogit.Repository
	mainTip, mainPushed       plumbing.Hash
	featureTip, featurePushed plumbing.Hash
}

func newTipTestRepo(t *testing.T) *tipTestRepo {
	t.Helper()
	r := &tipTestRepo{root: t.TempDir(), owner: "alice", name: "tips"}
	r.svc = NewCodeService(czconfig.GitConfig{ReposRoot: r.root})
	r.gitDir = filepath.Join(r.root, r.owner, r.name+".git")
	repo, err := gogit.PlainInit(r.gitDir, true)
	if err != nil {
		t.Fatalf("init bare repo: %v", err)
	}
	r.repo = repo

	r.commit(t, "main", "a.txt", "a\n")
	if err := r.svc.CreateBranch(context.Background(), FullViewOf(r.owner, r.name), "feature", "main"); err != nil {
		t.Fatalf("create feature: %v", err)
	}
	r.featureTip = r.commit(t, "feature", "f.txt", "one\ntwo\n")
	r.featurePushed = pushedOnto(t, r.repo, "feature", func() { r.commit(t, "feature", "pushed.txt", "pushed\n") })
	r.mainTip = r.commit(t, "main", "m.txt", "m\n")
	r.mainPushed = pushedOnto(t, r.repo, "main", func() { r.commit(t, "main", "pushed.txt", "pushed\n") })
	return r
}

func (r *tipTestRepo) commit(t *testing.T, branch, path, content string) plumbing.Hash {
	t.Helper()
	if _, err := r.svc.CommitFile(context.Background(), FullViewOf(r.owner, r.name), branch, path, []byte(content), tipTestAuthor, "Add "+path); err != nil {
		t.Fatalf("commit %s on %s: %v", path, branch, err)
	}
	return branchTip(t, r.repo, branch)
}

func pushedOnto(t *testing.T, repo *gogit.Repository, branch string, commit func()) plumbing.Hash {
	t.Helper()
	tip := branchTip(t, repo, branch)
	commit()
	pushed := branchTip(t, repo, branch)
	setBranch(t, repo, branch, tip)
	return pushed
}

func branchTip(t *testing.T, repo *gogit.Repository, branch string) plumbing.Hash {
	t.Helper()
	ref, err := repo.Reference(plumbing.NewBranchReferenceName(branch), true)
	if err != nil {
		t.Fatalf("resolve %s: %v", branch, err)
	}
	return ref.Hash()
}

func setBranch(t *testing.T, repo *gogit.Repository, branch string, h plumbing.Hash) {
	t.Helper()
	if err := repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(branch), h)); err != nil {
		t.Fatalf("set %s: %v", branch, err)
	}
}

func TestWebCommits_PushLandsMidCommit(t *testing.T) {
	tests := []struct {
		name   string
		branch string
		commit func(r *tipTestRepo) error
	}{
		{"apply suggestion", "feature", func(r *tipTestRepo) error {
			_, err := r.svc.ApplySuggestion(context.Background(), FullViewOf(r.owner, r.name), "feature", SuggestionEdit{Path: "f.txt", Line: 1, Replacement: "uno"}, tipTestAuthor, nil)
			return err
		}},
		{"commit file", "main", func(r *tipTestRepo) error {
			_, err := r.svc.CommitFile(context.Background(), FullViewOf(r.owner, r.name), "main", "web.txt", []byte("web\n"), tipTestAuthor, "Add web.txt")
			return err
		}},
		{"three-way merge", "main", func(r *tipTestRepo) error {
			_, err := r.svc.ThreeWayMergePullRequest(context.Background(), FullViewOf(r.owner, r.name), "main", "feature", r.featureTip, tipTestAuthor, "")
			return err
		}},
		{"squash merge", "main", func(r *tipTestRepo) error {
			_, err := r.svc.SquashMergePullRequest(context.Background(), FullViewOf(r.owner, r.name), "main", "feature", r.featureTip, tipTestAuthor, "")
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newTipTestRepo(t)
			from, pushed := r.mainTip, r.mainPushed
			if tt.branch == "feature" {
				from, pushed = r.featureTip, r.featurePushed
			}

			var err error
			testutil.PushDuringCommit(t, r.gitDir, plumbing.NewBranchReferenceName(tt.branch), from, pushed,
				func() { err = tt.commit(r) })

			if !errors.Is(err, ErrRefMoved) {
				t.Errorf("err = %v, want ErrRefMoved", err)
			}
			if got := branchTip(t, r.repo, tt.branch); got != pushed {
				t.Errorf("%s = %s, want pushed commit %s", tt.branch, got, pushed)
			}
		})
	}
}

func TestPullMerges_HeadMovedSinceCheck(t *testing.T) {
	tests := []struct {
		name  string
		merge func(r *tipTestRepo, checked plumbing.Hash) error
	}{
		{"fast-forward", func(r *tipTestRepo, checked plumbing.Hash) error {
			_, err := r.svc.MergePullRequest(context.Background(), FullViewOf(r.owner, r.name), "main", "feature", checked)
			return err
		}},
		{"three-way", func(r *tipTestRepo, checked plumbing.Hash) error {
			_, err := r.svc.ThreeWayMergePullRequest(context.Background(), FullViewOf(r.owner, r.name), "main", "feature", checked, tipTestAuthor, "")
			return err
		}},
		{"squash", func(r *tipTestRepo, checked plumbing.Hash) error {
			_, err := r.svc.SquashMergePullRequest(context.Background(), FullViewOf(r.owner, r.name), "main", "feature", checked, tipTestAuthor, "")
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newTipTestRepo(t)
			setBranch(t, r.repo, "feature", r.featurePushed)

			if err := tt.merge(r, r.featureTip); !errors.Is(err, ErrRefMoved) {
				t.Errorf("err = %v, want ErrRefMoved", err)
			}
			if got := branchTip(t, r.repo, "main"); got != r.mainTip {
				t.Errorf("main = %s, want it left at %s", got, r.mainTip)
			}
		})
	}
}

func TestLandBuilt_HeadMovedWhileBuilding(t *testing.T) {
	r := newTipTestRepo(t)
	v, ctx := FullViewOf(r.owner, r.name), context.Background()
	members := []StackMergeMember{{Branch: "feature", Head: r.featureTip}}
	built, err := r.svc.BuildStack(ctx, v, "main", r.mainTip, "squash", tipTestAuthor, members)
	if err != nil {
		t.Fatal(err)
	}
	setBranch(t, r.repo, "feature", r.featurePushed)

	if err := r.svc.landBuilt(ctx, v, "main", r.mainTip, built, members); !errors.Is(err, errHeadLeft) {
		t.Errorf("err = %v, want errHeadLeft", err)
	}
	if got := branchTip(t, r.repo, "main"); got != r.mainTip {
		t.Errorf("main = %s, want it left at %s", got, r.mainTip)
	}
}

func TestWikiEdits_PushLandsMidCommit(t *testing.T) {
	tests := []struct {
		name   string
		commit func(svc *CodeService) error
	}{
		{"save", func(svc *CodeService) error {
			return svc.WikiPageSave(context.Background(), "alice", "tips", "web", "# Web", tipTestAuthor, "")
		}},
		{"rename", func(svc *CodeService) error {
			return svc.WikiPageRename(context.Background(), "alice", "tips", "home", "start", tipTestAuthor, "")
		}},
		{"delete", func(svc *CodeService) error {
			return svc.WikiPageDelete(context.Background(), "alice", "tips", "home", tipTestAuthor)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newTipTestRepo(t)
			if err := r.svc.WikiPageSave(context.Background(), r.owner, r.name, "home", "# Home", tipTestAuthor, ""); err != nil {
				t.Fatalf("seed wiki: %v", err)
			}
			wikiDir := filepath.Join(r.root, r.owner, r.name+".wiki.git")
			wiki, err := gogit.PlainOpen(wikiDir)
			if err != nil {
				t.Fatalf("open wiki: %v", err)
			}
			from := branchTip(t, wiki, "main")
			pushed := pushedOnto(t, wiki, "main", func() {
				if err := r.svc.WikiPageSave(context.Background(), r.owner, r.name, "pushed", "# Pushed", tipTestAuthor, ""); err != nil {
					t.Fatalf("pushed wiki commit: %v", err)
				}
			})

			testutil.PushDuringCommit(t, wikiDir, plumbing.NewBranchReferenceName("main"), from, pushed,
				func() { err = tt.commit(r.svc) })

			if !errors.Is(err, ErrRefMoved) {
				t.Errorf("err = %v, want ErrRefMoved", err)
			}
			if got := branchTip(t, wiki, "main"); got != pushed {
				t.Errorf("wiki main = %s, want pushed commit %s", got, pushed)
			}
		})
	}
}

func TestCreateBranch_KeepsOneThatAPushCreatesMeanwhile(t *testing.T) {
	r := newTipTestRepo(t)
	pushed := func(*gogit.Repository, plumbing.Hash, plumbing.Hash) error {
		return gitref.Move(r.repo.Storer, plumbing.NewBranchReferenceName("new"), plumbing.ZeroHash, r.featureTip)
	}

	err := r.svc.CreateBranch(context.Background(), FullViewOf(r.owner, r.name), "new", "main", pushed)
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("err = %v, want one that says that the branch already exists", err)
	}
	if got := branchTip(t, r.repo, "new"); got != r.featureTip {
		t.Errorf("new = %s, want the pushed %s", got, r.featureTip)
	}
}
