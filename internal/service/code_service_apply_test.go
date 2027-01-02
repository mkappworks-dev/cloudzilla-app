package service

import (
	"context"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

var reverter = GitAuthor{Name: "rae", Email: "rae@example.test"}

func pullsView() RefView { return FullViewOf("alice", "pulls") }

func (r *pullRepo) at(t *testing.T, h plumbing.Hash) *object.Commit {
	t.Helper()
	c, err := r.repo.CommitObject(h)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (r *pullRepo) tip(t *testing.T, branch string) *object.Commit {
	t.Helper()
	return r.at(t, branchTip(t, r.repo, branch))
}

func (r *pullRepo) branch(t *testing.T, name, from string) {
	t.Helper()
	if err := r.svc.CreateBranch(context.Background(), pullsView(), name, from); err != nil {
		t.Fatal(err)
	}
}

func (r *pullRepo) apply(t *testing.T, c *Change, err error, name string) *object.Commit {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	upd, err := r.svc.ApplyChange(context.Background(), pullsView(), c, name, reverter)
	if err != nil {
		t.Fatal(err)
	}
	if got := branchTip(t, r.repo, name); got != upd.New || upd.Branch != name {
		t.Fatalf("%s is at %s, the update says %+v", name, got, upd)
	}
	return r.at(t, upd.New)
}

func mergedPull(base, head, result plumbing.Hash) *model.PullRequest {
	return &model.PullRequest{
		Number: 12, Title: "Add two", State: model.PRStateMerged, BaseBranch: "main", HeadBranch: "feature",
		MergedBaseSHA: base.String(), MergedHeadSHA: head.String(), MergedCommitSHA: result.String(),
	}
}

func TestRevertOfPull_RestoresTheBaseForEveryMergeMethod(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, merge := range map[string]func(r *pullRepo, head plumbing.Hash) (plumbing.Hash, error){
		"merge": func(r *pullRepo, head plumbing.Hash) (plumbing.Hash, error) {
			return r.svc.ThreeWayMergePullRequest(ctx, pullsView(), "main", "feature", head, tipTestAuthor, "")
		},
		"squash": func(r *pullRepo, head plumbing.Hash) (plumbing.Hash, error) {
			return r.svc.SquashMergePullRequest(ctx, pullsView(), "main", "feature", head, tipTestAuthor, "")
		},
		"rebase": func(r *pullRepo, head plumbing.Hash) (plumbing.Hash, error) {
			return r.svc.RebaseMergePullRequest(ctx, pullsView(), "main", "feature", head)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newDivergedPull(t)
			r.commit(t, "feature", "c.txt", "c\n")
			before, head := r.tip(t, "main"), branchTip(t, r.repo, "feature")
			result, err := merge(r, head)
			if err != nil {
				t.Fatal(err)
			}
			c, err := r.svc.RevertOfPull(ctx, pullsView(), mergedPull(before.Hash, head, result), true)
			got := r.apply(t, c, err, "revert-pull-12")
			if got.TreeHash != before.TreeHash {
				t.Error("the revert doesn't leave the files the base had before the merge")
			}
			if len(got.ParentHashes) != 1 || got.ParentHashes[0] != result {
				t.Errorf("parents = %v, want only %s", got.ParentHashes, result)
			}
			if c.Title != `Revert "Add two"` || c.Body != "Reverts #12" {
				t.Errorf("defaults = %q, %q", c.Title, c.Body)
			}
			if want := "Revert \"Add two\"\n\nThis reverts pull request #12.\n"; got.Message != want {
				t.Errorf("message = %q, want %q", got.Message, want)
			}
			if got.Author.Name != reverter.Name || got.Author.Email != reverter.Email {
				t.Errorf("author = %v", got.Author)
			}
		})
	}
}

func TestRevertOfPull_FastForward(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := newPullRepo(t)
	r.commit(t, "main", "a.txt", "one\n")
	before := r.tip(t, "main")
	r.branch(t, "feature", "main")
	r.commit(t, "feature", "a.txt", "one\ntwo\n")
	r.commit(t, "feature", "c.txt", "c\n")
	head := branchTip(t, r.repo, "feature")
	result, err := r.svc.MergePullRequest(ctx, pullsView(), "main", "feature", head)
	if err != nil {
		t.Fatal(err)
	}
	r.commit(t, "main", "later.txt", "later\n")
	c, err := r.svc.RevertOfPull(ctx, pullsView(), mergedPull(before.Hash, head, result), true)
	got := r.apply(t, c, err, "undo")
	if want := []string{"a.txt", "later.txt"}; !reflect.DeepEqual(pathsIn(t, got), want) {
		t.Errorf("files = %v, want %v", pathsIn(t, got), want)
	}
	if f, err := got.File("a.txt"); err != nil {
		t.Fatal(err)
	} else if text, _ := f.Contents(); text != "one\n" {
		t.Errorf("a.txt = %q", text)
	}
}

func pathsIn(t *testing.T, c *object.Commit) []string {
	t.Helper()
	files, err := c.Files()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	if err := files.ForEach(func(f *object.File) error { out = append(out, f.Name); return nil }); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRevertOfPull_StackMember(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, strategy := range []string{"merge", "squash", "rebase", "fast-forward"} {
		t.Run(strategy, func(t *testing.T) {
			t.Parallel()
			r := newPullRepo(t)
			r.commit(t, "main", "a.txt", "a\n")
			r.branch(t, "one", "main")
			r.commit(t, "one", "one.txt", "1\n")
			r.branch(t, "two", "one")
			r.commit(t, "two", "two.txt", "2\n")
			r.commit(t, "two", "two-b.txt", "2b\n")
			if strategy != "fast-forward" {
				r.commit(t, "main", "b.txt", "b\n")
			}
			baseTip := branchTip(t, r.repo, "main")
			merged, err := r.svc.MergeStack(ctx, pullsView(), "main", baseTip, strategy, tipTestAuthor, []StackMergeMember{
				{Branch: "one", Head: branchTip(t, r.repo, "one"), Message: "One"},
				{Branch: "two", Head: branchTip(t, r.repo, "two"), Recorded: branchTip(t, r.repo, "one"), Message: "Two"},
			})
			if err != nil {
				t.Fatal(err)
			}
			for i, want := range []struct{ has, hasNot []string }{
				{[]string{"a.txt", "two.txt", "two-b.txt"}, []string{"one.txt"}},
				{[]string{"a.txt", "one.txt"}, []string{"two.txt", "two-b.txt"}},
			} {
				m := merged[i]
				c, err := r.svc.RevertOfPull(ctx, pullsView(), mergedPull(m.Base, m.Head, m.Result), true)
				got := " " + strings.Join(pathsIn(t, r.apply(t, c, err, "undo-"+string(rune('a'+i)))), " ") + " "
				for _, p := range want.has {
					if !strings.Contains(got, " "+p+" ") {
						t.Errorf("member %d: %s is gone: %s", i, p, got)
					}
				}
				for _, p := range want.hasNot {
					if strings.Contains(got, " "+p+" ") {
						t.Errorf("member %d: %s is still there: %s", i, p, got)
					}
				}
			}
		})
	}
}

func TestRevertOfPull_Refusals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := newDivergedPull(t)
	before, head := branchTip(t, r.repo, "main"), branchTip(t, r.repo, "feature")
	result, err := r.svc.SquashMergePullRequest(ctx, pullsView(), "main", "feature", head, tipTestAuthor, "")
	if err != nil {
		t.Fatal(err)
	}
	r.branch(t, "old", before.String())
	for name, tc := range map[string]struct {
		set  func(pr *model.PullRequest)
		want error
	}{
		"open":         {func(pr *model.PullRequest) { pr.State = model.PRStateOpen }, ErrPullNotMerged},
		"not recorded": {func(pr *model.PullRequest) { pr.MergedCommitSHA = "" }, ErrMergeNotRecorded},
		"commit gone":  {func(pr *model.PullRequest) { pr.MergedCommitSHA = strings.Repeat("1", 40) }, ErrMergeNotRecorded},
		"head gone":    {func(pr *model.PullRequest) { pr.MergedHeadSHA = strings.Repeat("1", 40) }, ErrMergeNotRecorded},
		"base gone":    {func(pr *model.PullRequest) { pr.BaseBranch = "nowhere" }, ErrRefNotFound},
		"base rewound": {func(pr *model.PullRequest) { pr.BaseBranch = "old" }, ErrNotOnBranch},
	} {
		pr := mergedPull(before, head, result)
		tc.set(pr)
		if _, err := r.svc.RevertOfPull(ctx, pullsView(), pr, true); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}
}

// An import can record a base that is older than the commits the rebase copied.
func TestRevertOfPull_RefusesARebaseItOnlyPartlyRecognizes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := newDivergedPull(t)
	older := r.tip(t, "feature").ParentHashes[0]
	r.branch(t, "side", "feature")
	r.commit(t, "side", "c.txt", "c\n")
	recorded, head := older, branchTip(t, r.repo, "side")
	result, err := r.svc.replayOnto(ctx, r.repo, r.tip(t, "main"), r.tip(t, "side"))
	if err != nil {
		t.Fatal(err)
	}
	setBranch(t, r.repo, "main", result)
	if _, err := r.svc.RevertOfPull(ctx, pullsView(), mergedPull(recorded, head, result), true); !errors.Is(err, ErrMergeNotRecorded) {
		t.Errorf("err = %v, want %v", err, ErrMergeNotRecorded)
	}
}

func (s *CodeService) replayOnto(ctx context.Context, repo *gogit.Repository, tip, c *object.Commit) (plumbing.Hash, error) {
	return s.replay(ctx, repo, tip, []*object.Commit{c}, func(*object.Commit) bool { return false }, nil)
}

func TestRevertOfPull_UnnamedTellsNothingOfThePullRequest(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := newDivergedPull(t)
	before, head := branchTip(t, r.repo, "main"), branchTip(t, r.repo, "feature")
	result, err := r.svc.SquashMergePullRequest(ctx, pullsView(), "main", "feature", head, tipTestAuthor, "Plain words")
	if err != nil {
		t.Fatal(err)
	}
	c, err := r.svc.RevertOfPull(ctx, pullsView(), mergedPull(before, head, result), false)
	got := r.apply(t, c, err, "undo")
	if c.Title != `Revert "Plain words"` || c.Body != "Reverts commit "+result.String() {
		t.Errorf("defaults = %q, %q", c.Title, c.Body)
	}
	if strings.Contains(got.Message, "#12") || strings.Contains(got.Message, "Add two") {
		t.Errorf("message = %q", got.Message)
	}
}

func TestRevertOfCommit_RevertAndReapply(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := newPullRepo(t)
	r.commit(t, "main", "a.txt", "one\n")
	r.commit(t, "main", "b.txt", "b\n")
	with := r.tip(t, "main")
	c, err := r.svc.RevertOfCommit(ctx, pullsView(), with.Hash.String(), "main")
	undone := r.apply(t, c, err, "undo")
	if got := pathsIn(t, undone); !reflect.DeepEqual(got, []string{"a.txt"}) {
		t.Errorf("files = %v", got)
	}
	again, err := r.svc.RevertOfCommit(ctx, pullsView(), undone.Hash.String(), "undo")
	redone := r.apply(t, again, err, "redo")
	if redone.TreeHash != with.TreeHash {
		t.Error("the revert of a revert doesn't bring the change back")
	}
	if again.Title != `Reapply "Add b.txt"` {
		t.Errorf("title = %q", again.Title)
	}
	r.branch(t, "elsewhere", with.ParentHashes[0].String())
	if _, err := r.svc.RevertOfCommit(ctx, pullsView(), with.Hash.String(), "elsewhere"); !errors.Is(err, ErrNotOnBranch) {
		t.Errorf("on a branch without it: err = %v", err)
	}
	if _, err := r.svc.RevertOfCommit(ctx, pullsView(), with.ParentHashes[0].String(), "main"); !errors.Is(err, ErrRootCommit) {
		t.Errorf("first commit: err = %v", err)
	}
	gone, err := r.svc.RevertOfCommit(ctx, pullsView(), with.Hash.String(), "undo")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.ApplyChange(ctx, pullsView(), gone, "twice", reverter); !errors.Is(err, ErrNothingToRevert) {
		t.Errorf("already reverted: err = %v", err)
	}
}

func TestPickOf_KeepsTheAuthorAndSaysWhereItCameFrom(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := newDivergedPull(t)
	src := r.tip(t, "feature")
	c, err := r.svc.PickOf(ctx, pullsView(), src.Hash.String(), "main")
	got := r.apply(t, c, err, "pick")
	if want := []string{"a.txt", "b.txt"}; !reflect.DeepEqual(pathsIn(t, got), want) {
		t.Errorf("files = %v, want %v", pathsIn(t, got), want)
	}
	if !got.Author.When.Equal(src.Author.When) || got.Author.Email != src.Author.Email {
		t.Errorf("author = %v, want %v", got.Author, src.Author)
	}
	if want := "Add a.txt\n\n(cherry picked from commit " + src.Hash.String() + ")\n"; got.Message != want {
		t.Errorf("message = %q, want %q", got.Message, want)
	}
	if c.Title != "Add a.txt" || c.Body != "Cherry-picks commit "+src.Hash.String() {
		t.Errorf("defaults = %q, %q", c.Title, c.Body)
	}
	if _, err := r.svc.PickOf(ctx, pullsView(), src.Hash.String(), "feature"); !errors.Is(err, ErrOnBranch) {
		t.Errorf("onto its own branch: err = %v", err)
	}
	same, err := r.svc.PickOf(ctx, pullsView(), src.Hash.String(), "pick")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.ApplyChange(ctx, pullsView(), same, "again", reverter); !errors.Is(err, ErrNothingToApply) {
		t.Errorf("already picked: err = %v", err)
	}
	if _, err := r.svc.ApplyChange(ctx, pullsView(), c, "pick", reverter); !errors.Is(err, ErrBranchExists) {
		t.Errorf("taken name: err = %v", err)
	}
}

func TestPickOf_MergeCommitIsTakenAgainstItsFirstParent(t *testing.T) {
	t.Parallel()
	r := newDivergedPull(t)
	r.branch(t, "release", "main")
	r.mergeMainIntoFeature(t)
	merge := r.tip(t, "feature")
	r.branch(t, "older", merge.ParentHashes[0].String())
	c, err := r.svc.PickOf(context.Background(), pullsView(), merge.Hash.String(), "older")
	got := r.apply(t, c, err, "pick")
	if !c.Merge || got.TreeHash != merge.TreeHash {
		t.Errorf("merge = %v, files = %v", c.Merge, pathsIn(t, got))
	}
}

func TestApplyChange_MergesLineByLineAndNamesOnlyWhatOverlaps(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := newPullRepo(t)
	const lines = "1\n2\n3\n4\n5\n6\n7\n8\n9\n"
	files := func(t *testing.T, branch, msg string, set map[string]string) {
		t.Helper()
		var up []UploadedFile
		for p, text := range set {
			up = append(up, UploadedFile{Path: p, Open: func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(text)), nil }})
		}
		if _, err := r.svc.CommitFiles(ctx, pullsView(), branch, up, tipTestAuthor, msg); err != nil {
			t.Fatal(err)
		}
	}
	files(t, "main", "init", map[string]string{"x.txt": lines, "y.txt": lines, "z.txt": lines})
	r.branch(t, "fix", "main")
	files(t, "fix", "apart", map[string]string{"x.txt": strings.Replace(lines, "9", "nine", 1)})
	apart := branchTip(t, r.repo, "fix")
	files(t, "fix", "overlap", map[string]string{"x.txt": strings.Replace(strings.Replace(lines, "9", "nine", 1), "5", "five", 1), "y.txt": strings.Replace(lines, "1", "uno", 1), "z.txt": strings.Replace(lines, "1", "uno", 1)})
	overlap := branchTip(t, r.repo, "fix")
	files(t, "main", "ours", map[string]string{"x.txt": strings.Replace(lines, "1", "one", 1), "y.txt": strings.Replace(lines, "1", "one", 1), "z.txt": strings.Replace(lines, "1", "one", 1)})

	c, err := r.svc.PickOf(ctx, pullsView(), apart.String(), "main")
	got := r.apply(t, c, err, "pick")
	f, err := got.File("x.txt")
	if err != nil {
		t.Fatal(err)
	}
	if text, _ := f.Contents(); text != "one\n2\n3\n4\n5\n6\n7\n8\nnine\n" {
		t.Errorf("x.txt = %q", text)
	}

	c, err = r.svc.PickOf(ctx, pullsView(), overlap.String(), "pick")
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.svc.ApplyChange(ctx, pullsView(), c, "clash", reverter)
	var conflict *ConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("err = %v, want a conflict", err)
	}
	if !reflect.DeepEqual(conflict.Paths, []string{"y.txt", "z.txt"}) {
		t.Errorf("paths = %v", conflict.Paths)
	}
	if exists, err := r.svc.BranchExists(ctx, pullsView(), "clash"); err != nil || exists {
		t.Errorf("a refused change left its branch: %v, %v", exists, err)
	}
}

func TestApplyChange_RefusedByACheckLeavesNoBranch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := newDivergedPull(t)
	c, err := r.svc.PickOf(ctx, pullsView(), branchTip(t, r.repo, "feature").String(), "main")
	if err != nil {
		t.Fatal(err)
	}
	refused := errors.New("no")
	_, err = r.svc.ApplyChange(ctx, pullsView(), c, "pick", reverter, func(repo *gogit.Repository, _, at plumbing.Hash) error {
		if _, err := repo.CommitObject(at); err != nil {
			t.Errorf("the check can't read the commit: %v", err)
		}
		return refused
	})
	if !errors.Is(err, refused) {
		t.Errorf("err = %v", err)
	}
	if exists, err := r.svc.BranchExists(ctx, pullsView(), "pick"); err != nil || exists {
		t.Errorf("exists = %v, %v", exists, err)
	}
}

func TestRevertTitle(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"Add x":                `Revert "Add x"`,
		`Revert "Add x"`:       `Reapply "Add x"`,
		`Reapply "Add x"`:      `Revert "Reapply "Add x""`,
		`Revert "Add x" (#20)`: `Revert "Revert "Add x" (#20)"`,
	} {
		if got := revertTitle(in); got != want {
			t.Errorf("revertTitle(%q) = %q, want %q", in, got, want)
		}
	}
	long := revertTitle("Fix #5 " + strings.Repeat("é", 300))
	if len(long) > MaxTitleLen || !strings.HasSuffix(long, `…"`) {
		t.Errorf("long title: %d bytes, %q", len(long), long)
	}
	if refs := ParseClosingRefs(long); len(refs) != 0 {
		t.Errorf("a cut title closes %v", refs)
	}
}

func TestApplyChange_SignsAPickOnlyWhenTheOriginalWasVerified(t *testing.T) {
	stack := newInstanceStack(t, testBox(t, testSecretKey))
	ctx := context.Background()
	r := newTipTestRepo(t)
	v := FullViewOf(r.owner, r.name)
	unsigned := r.featureTip
	r.svc.WithServerCommits(ctx, newServerCommitter(stack.signer, serverCommitBaseURL)).WithSignatures(ctx, stack.sigs)
	signed := r.commit(t, "feature", "signed.txt", "x\n")
	revert, err := r.svc.RevertOfCommit(ctx, v, r.mainTip.String(), "main")
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		change func() (*Change, error)
		want   bool
	}{
		"unsigned": {func() (*Change, error) { return r.svc.PickOf(ctx, v, unsigned.String(), "main") }, false},
		"verified": {func() (*Change, error) { return r.svc.PickOf(ctx, v, signed.String(), "main") }, true},
		"revert":   {func() (*Change, error) { return revert, nil }, true},
	} {
		c, err := tc.change()
		if err != nil {
			t.Fatal(err)
		}
		upd, err := r.svc.ApplyChange(ctx, v, c, "new-"+name, reverter)
		if err != nil {
			t.Fatal(err)
		}
		made, err := r.repo.CommitObject(upd.New)
		if err != nil {
			t.Fatal(err)
		}
		if made.Committer.Name != instanceSignerName {
			t.Errorf("%s: committer = %v", name, made.Committer)
		}
		if got := r.svc.verifySignatures(ctx, []*object.Commit{made})[made.Hash].Status == SignatureVerified; got != tc.want {
			t.Errorf("%s: verified = %v, want %v", name, got, tc.want)
		}
	}
}

func TestGitCommand(t *testing.T) {
	commit := func(c string, parents ...string) *object.Commit {
		out := &object.Commit{Hash: plumbing.NewHash(strings.Repeat(c, 40))}
		for _, p := range parents {
			out.ParentHashes = append(out.ParentHashes, plumbing.NewHash(strings.Repeat(p, 40)))
		}
		return out
	}
	one, merge := commit("b", "a"), commit("c", "a", "b")
	for want, c := range map[string]*Change{
		"git revert bbbbbbbbbbbb":                                        {from: one, to: commit("a")},
		"git revert -m 1 cccccccccccc":                                   {from: merge, to: commit("a")},
		"git cherry-pick -x bbbbbbbbbbbb":                                {from: commit("a"), to: one, picked: one},
		"git cherry-pick -x -m 1 cccccccccccc":                           {from: commit("a"), to: merge, picked: merge},
		"git diff --binary bbbbbbbbbbbb dddddddddddd | git apply --3way": {from: one, to: commit("d")},
	} {
		if got := c.GitCommand(); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestApplyChange_AMergeTooLargeToWriteIsAConflict(t *testing.T) {
	r := newPullRepo(t)
	line := strings.Repeat("x", 99) + "\n"
	body := strings.Repeat(line, 10400)
	extra := strings.Repeat("y", 6000) + "\n"
	r.commit(t, "main", "big.txt", body)
	r.branch(t, "old", "main")
	r.commit(t, "main", "big.txt", extra+body)
	picked := r.tip(t, "main").Hash.String()
	r.commit(t, "old", "big.txt", body+extra)
	c, err := r.svc.PickOf(context.Background(), pullsView(), picked, "old")
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.svc.ApplyChange(context.Background(), pullsView(), c, "copy", GitAuthor{Name: "T", Email: "t@example.test"})
	var conflict *ConflictError
	if !errors.As(err, &conflict) || len(conflict.Paths) != 1 || conflict.Paths[0] != "big.txt" {
		t.Errorf("err = %v", err)
	}
}
