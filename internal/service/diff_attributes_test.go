package service

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"
)

type fileMark struct{ generated, diffOff bool }

func marksOf(files []FileDiff) map[string]fileMark {
	marks := map[string]fileMark{}
	for _, f := range files {
		marks[f.DisplayPath()] = fileMark{f.Generated, f.DiffOff}
	}
	return marks
}

func TestDiffs_FollowGitattributes(t *testing.T) {
	t.Parallel()
	ctx, v := context.Background(), FullViewOf("alice", "pulls")
	r := newPullRepo(t)
	r.commit(t, "main", ".gitattributes", "*.lock -diff\n*.gen linguist-generated\n")
	if err := r.svc.CreateBranch(ctx, v, "feature", "main"); err != nil {
		t.Fatal(err)
	}
	r.commit(t, "main", ".gitattributes", "* linguist-generated\n")
	r.commit(t, "feature", "a.lock", "one\n")
	r.commit(t, "feature", "a.gen", "one\n")
	from := headOf(t, r, "feature")
	r.commit(t, "feature", ".gitattributes", "* -diff\n")
	r.commit(t, "feature", "evil.js", "steal()\n")
	r.commit(t, "feature", "b.gen", "one\n")
	head := headOf(t, r, "feature")

	whole, err := r.svc.GetPullDiff(ctx, v, "main", "feature")
	if err != nil {
		t.Fatal(err)
	}
	marks := marksOf(whole.Files)
	for path, want := range map[string]fileMark{"a.lock": {diffOff: true}, "a.gen": {generated: true}, "evil.js": {}, ".gitattributes": {}} {
		if got, listed := marks[path]; !listed || got != want {
			t.Errorf("pull request: %s is %+v (listed %v), want %+v, as at the merge base", path, got, listed, want)
		}
	}
	if whole.TotalAdded == 0 || len(whole.Files[0].Hunks) == 0 {
		t.Error("a marked file lost its lines")
	}

	part, err := r.svc.RangeDiff(ctx, v, "main", from, head, whole)
	if err != nil {
		t.Fatal(err)
	}
	marks = marksOf(part.Files)
	if marks["evil.js"] != (fileMark{}) || marks["b.gen"] != (fileMark{generated: true}) {
		t.Errorf("range: got %+v, want only b.gen marked", marks)
	}

	api, err := r.svc.APICompare(ctx, v, RefView{}, "main", "feature")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range api.Files {
		if want := strings.HasSuffix(f.Filename, ".gen"); f.Generated != want || f.Binary {
			t.Errorf("API: %s has generated %v and binary %v, want %v and false", f.Filename, f.Generated, f.Binary, want)
		}
	}

	commit, err := r.svc.GetVerifiedCommit(ctx, v, head)
	if err != nil {
		t.Fatal(err)
	}
	if got := marksOf(commit.Files)["b.gen"]; got != (fileMark{diffOff: true}) {
		t.Errorf("commit: b.gen is %+v, want what the commit's own file says", got)
	}
}

func TestPatch_IgnoresGitattributes(t *testing.T) {
	t.Parallel()
	ctx, v := context.Background(), FullViewOf("alice", "pulls")
	var patches []string
	for _, attributes := range []string{"# none\n", "* -diff linguist-generated\n"} {
		r := newPullRepo(t)
		r.commit(t, "main", ".gitattributes", attributes)
		r.commit(t, "main", "a.lock", "one\n")
		r.commit(t, "main", "a.lock", "two\n")
		var out bytes.Buffer
		if err := r.svc.WriteCommitPatch(ctx, v, headOf(t, r, "main"), PatchFormatDiff, &out); err != nil {
			t.Fatal(err)
		}
		patches = append(patches, out.String())
	}
	if patches[0] != patches[1] || !strings.Contains(patches[0], "+two") {
		t.Errorf("patches differ or are empty:\n%s\n%s", patches[0], patches[1])
	}
}

func TestContextLines_TakeTheLanguageFromTheMergeBase(t *testing.T) {
	t.Parallel()
	ctx, v := context.Background(), FullViewOf("alice", "pulls")
	r := newPullRepo(t)
	r.commit(t, "main", ".gitattributes", "*.inc linguist-language=C\n")
	if err := r.svc.CreateBranch(ctx, v, "feature", "main"); err != nil {
		t.Fatal(err)
	}
	r.commit(t, "main", ".gitattributes", "# none\n")
	r.commit(t, "feature", ".gitattributes", "# no languages\n")
	r.commit(t, "feature", "a.inc", "int x = 1;\n")
	diff, err := r.svc.GetPullDiff(ctx, v, "main", "feature")
	if err != nil {
		t.Fatal(err)
	}
	f := diff.Files[slices.IndexFunc(diff.Files, func(f FileDiff) bool { return f.NewPath == "a.inc" })]
	lines, err := r.svc.ContextLines(ctx, v, "feature", "a.inc", f.NewBlob.String(), f.Language, 1, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(lines[0].HTML); !strings.Contains(got, `class="hl-kt"`) {
		t.Errorf("the line is %q, want the C colours that the merge base asks for", got)
	}
}

func TestHighlight_FollowsLinguistLanguage(t *testing.T) {
	t.Parallel()
	ctx, v := context.Background(), FullViewOf("alice", "pulls")
	for name, want := range map[string]bool{"C": true, "No-Such-Language": false} {
		r := newPullRepo(t)
		r.commit(t, "main", ".gitattributes", "*.inc linguist-language="+name+"\n")
		r.commit(t, "main", "a.inc", "int x = 1;\n")
		commit, err := r.svc.GetVerifiedCommit(ctx, v, headOf(t, r, "main"))
		if err != nil {
			t.Fatal(err)
		}
		r.svc.HighlightDiffs(ctx, v, commit.Files)
		inDiff := string(commit.Files[0].Hunks[0].Lines[0].HTML)
		lines, err := r.svc.ContextLines(ctx, v, "main", "a.inc", commit.Files[0].NewBlob.String(), commit.Files[0].Language, 1, 1, 0)
		if err != nil {
			t.Fatal(err)
		}
		if expanded := string(lines[0].HTML); strings.Contains(inDiff, `class="hl-kt"`) != want || inDiff != expanded {
			t.Errorf("%s: the diff has %q and the expanded line %q, want C colours %v in both", name, inDiff, expanded, want)
		}
	}
}
