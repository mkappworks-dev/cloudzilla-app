package service

import (
	"path/filepath"
	"reflect"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestRangeDiff_LeavesOutWhatTheBaseBroughtIn(t *testing.T) {
	t.Parallel()
	type files = map[string]string
	const mid = "2\n3\n4\n5\n6\n7\n8\n"
	root := t.TempDir()
	dir := filepath.Join(root, "alice", "range.git")
	testutil.InitBareRepo(t, dir)
	repo, err := gogit.PlainOpen(dir)
	if err != nil {
		t.Fatal(err)
	}
	st := repo.Storer
	init := commitFiles(t, st, files{"a": "1\n" + mid + "9\n", "b": "1\n" + mid + "9\n", "c": "c\n"})
	first := commitFiles(t, st, files{"a": "one\n" + mid + "9\n", "b": "one\n" + mid + "9\n", "c": "c2\n"}, init)
	base := commitFiles(t, st, files{"a": "1\n" + mid + "NINE\n", "b": "1\n" + mid + "NINE\n", "c": "c\n"}, init)
	merge := commitFiles(t, st, files{"a": "one\n" + mid + "NINE\n", "b": "one\n" + mid + "NINE\n", "c": "c2\n"}, first, base)
	last := commitFiles(t, st, files{"a": "ONE\n" + mid + "NINE\n", "b": "one\n" + mid + "NINE\n", "c": "c\n"}, merge)
	setRef(t, st, "refs/heads/main", base)
	setRef(t, st, "refs/heads/feature", last)
	svc := NewCodeService(config.GitConfig{ReposRoot: root})

	for name, tc := range map[string]struct {
		from, to plumbing.Hash
		want     []string
	}{
		"the merge alone":        {first, merge, nil},
		"after the merge":        {merge, last, []string{"a -one +ONE", "c dropped -c2 +c"}},
		"across the merge":       {first, last, []string{"a base:hidden -one +ONE", "c dropped -c2 +c"}},
		"nothing between a pair": {last, last, nil},
	} {
		whole, err := svc.GetPullDiff(t.Context(), FullViewOf("alice", "range"), "main", tc.to.String())
		if err != nil {
			t.Fatal(err)
		}
		diff, err := svc.RangeDiff(t.Context(), FullViewOf("alice", "range"), "main", tc.from.String(), tc.to.String(), whole)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var got []string
		for _, f := range diff.Files {
			got = append(got, sinceSummary(f))
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}
