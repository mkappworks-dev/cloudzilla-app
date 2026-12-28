package service

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func sinceSummary(f FileDiff) string {
	var b strings.Builder
	if f.OldPath != f.NewPath {
		b.WriteString(f.OldPath + " > ")
	}
	b.WriteString(f.NewPath)
	if f.Since.Dropped {
		b.WriteString(" dropped")
	}
	if f.Since.Base != BaseUntouched {
		b.WriteString(" base:" + string(f.Since.Base))
	}
	if f.IsBinary {
		b.WriteString(" binary")
	}
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			switch l.Type {
			case "add":
				b.WriteString(" +" + l.Content)
			case "del":
				b.WriteString(" -" + l.Content)
			}
		}
	}
	return b.String()
}

func TestDiffSince(t *testing.T) {
	t.Parallel()
	type files = map[string]string
	const mid = "2\n3\n4\n5\n6\n7\n8\n"
	const long = "one line\nanother line\na third line\na fourth line\n"
	restack := func(_, base plumbing.Hash) []plumbing.Hash { return []plumbing.Hash{base} }
	for name, tc := range map[string]struct {
		init, reviewed, base, head files
		parents                    func(reviewed, base plumbing.Hash) []plumbing.Hash
		want                       []string
	}{
		"push": {
			init:     files{"a": "1\n" + mid + "9\n", "b": "b\n"},
			reviewed: files{"a": "one\n" + mid + "9\n", "b": "b2\n"},
			head:     files{"a": "one\n" + mid + "nine\n", "b": "b2\n"},
			want:     []string{"a -9 +nine"},
		},
		"nothing pushed": {
			init:     files{"a": "a\n"},
			reviewed: files{"a": "a2\n"},
			head:     files{"a": "a2\n"},
		},
		"update from the base": {
			init:     files{"a": "1\n" + mid + "9\n"},
			reviewed: files{"a": "one\n" + mid + "9\n"},
			base:     files{"a": "1\n" + mid + "NINE\n"},
			head:     files{"a": "one\n" + strings.Replace(mid, "5", "five", 1) + "NINE\n"},
			want:     []string{"a base:hidden -5 +five"},
		},
		"restack": {
			init:     files{"a": "1\n" + mid + "9\n"},
			reviewed: files{"a": "one\n" + mid + "9\n"},
			base:     files{"a": "1\n" + mid + "NINE\n"},
			head:     files{"a": "ONE\n" + mid + "NINE\n"},
			parents:  restack,
			want:     []string{"a base:hidden -one +ONE"},
		},
		"only the base changed it": {
			init:     files{"a": "1\n" + mid + "9\n"},
			reviewed: files{"a": "one\n" + mid + "9\n"},
			base:     files{"a": "1\n" + mid + "NINE\n"},
			head:     files{"a": "one\n" + mid + "NINE\n"},
			want:     []string{"a base:only"},
		},
		"both changed the same line": {
			init:     files{"a": "1\n" + mid},
			reviewed: files{"a": "one\n" + mid},
			base:     files{"a": "uno\n" + mid},
			head:     files{"a": "eins\n" + mid},
			want:     []string{"a base:mixed -uno +eins"},
		},
		"dropped": {
			init:     files{"a": "a\n", "b": "b\n"},
			reviewed: files{"a": "a2\n", "b": "b2\n"},
			head:     files{"a": "a\n", "b": "b2\n"},
			want:     []string{"a dropped -a2 +a"},
		},
		"dropped, never landed": {
			init:     files{"b": "b\n"},
			reviewed: files{"new": "n\n", "b": "b2\n"},
			head:     files{"b": "b2\n"},
			want:     []string{"new dropped -n"},
		},
		"landed on the base": {
			init:     files{"a": "a\n", "b": "b\n"},
			reviewed: files{"a": "a2\n", "b": "b2\n"},
			base:     files{"a": "a2\n", "b": "b\n"},
			head:     files{"a": "a2\n", "b": "b2\n"},
		},
		"landed, then changed on the base": {
			init:     files{"a": "1\n" + mid + "9\n", "b": "b\n"},
			reviewed: files{"a": "one\n" + mid + "9\n", "b": "b2\n"},
			base:     files{"a": "one\n" + mid + "nine\n", "b": "b\n"},
			head:     files{"a": "one\n" + mid + "nine\n", "b": "b2\n"},
		},
		"dropped where the base changed the same line": {
			init:     files{"a": "1\n" + mid},
			reviewed: files{"a": "one\n" + mid},
			base:     files{"a": "uno\n" + mid},
			head:     files{"a": "uno\n" + mid},
			want:     []string{"a dropped base:mixed -one +uno"},
		},
		"undone rename": {
			init:     files{"old": long},
			reviewed: files{"new": long, "b": "b\n"},
			head:     files{"old": long, "b": "b\n"},
			want:     []string{"new > old dropped"},
		},
		"renamed since": {
			init:     files{"old": long},
			reviewed: files{"old": long + "x\n"},
			head:     files{"new": long + "x\ny\n"},
			want:     []string{"old > new +y"},
		},
		"added file renamed": {
			init:     files{"b": "b\n"},
			reviewed: files{"b": "b\n", "draft": long},
			head:     files{"b": "b\n", "final": long},
			want:     []string{"draft > final"},
		},
		"deleted since": {
			init:     files{"a": "a\n", "b": "b\n"},
			reviewed: files{"a": "a2\n", "b": "b\n"},
			head:     files{"b": "b\n"},
			want:     []string{"a -a2"},
		},
		"added since": {
			init:     files{"b": "b\n"},
			reviewed: files{"b": "b2\n"},
			head:     files{"b": "b2\n", "a": "a\n"},
			want:     []string{"a +a"},
		},
		"binary": {
			init:     files{"a": "\x00a"},
			reviewed: files{"a": "\x00b"},
			head:     files{"a": "\x00c"},
			want:     []string{"a binary"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			dir := filepath.Join(root, "alice", "since.git")
			testutil.InitBareRepo(t, dir)
			repo, err := gogit.PlainOpen(dir)
			if err != nil {
				t.Fatal(err)
			}
			st := repo.Storer
			init := commitFiles(t, st, tc.init)
			reviewed := commitFiles(t, st, tc.reviewed, init)
			base, parents := init, []plumbing.Hash{reviewed}
			if tc.base != nil {
				base = commitFiles(t, st, tc.base, init)
				parents = append(parents, base)
			}
			if tc.parents != nil {
				parents = tc.parents(reviewed, base)
			}
			head := commitFiles(t, st, tc.head, parents...)
			setRef(t, st, "refs/heads/main", base)
			setRef(t, st, "refs/heads/feature", head)

			svc := NewCodeService(config.GitConfig{ReposRoot: root})
			if got := changesAndDiff(t, svc, model.ReviewedCommit{SHA: reviewed.String()}, head); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

func changesAndDiff(t *testing.T, svc *CodeService, reviewed model.ReviewedCommit, head plumbing.Hash) []string {
	t.Helper()
	ctx := context.Background()
	whole, err := svc.GetPullDiff(ctx, FullViewOf("alice", "since"), "main", "feature")
	if err != nil {
		t.Fatal(err)
	}
	stats, err := svc.PullDiffStats(ctx, FullViewOf("alice", "since"), "main", "feature")
	if err != nil {
		t.Fatal(err)
	}
	changed, known, err := svc.ChangedSince(ctx, FullViewOf("alice", "since"), reviewed, "main", head.String(), stats.Files)
	if err != nil || !known {
		t.Fatalf("ChangedSince: known %v, %v", known, err)
	}
	diff, err := svc.DiffSince(ctx, FullViewOf("alice", "since"), reviewed, "main", head.String(), whole.Files, changed)
	if err != nil {
		t.Fatal(err)
	}
	if len(diff.Files) != len(changed) {
		t.Errorf("%d files listed, %d counted", len(diff.Files), len(changed))
	}
	var got []string
	for _, f := range diff.Files {
		got = append(got, sinceSummary(f))
		linesAreInCommits(t, svc, f)
	}
	return got
}

func linesAreInCommits(t *testing.T, svc *CodeService, f FileDiff) {
	t.Helper()
	read := func(sha, path string) []string {
		if sha == "" {
			return nil
		}
		blob, err := svc.GetBlob(context.Background(), FullViewOf("alice", "since"), sha, path)
		if err != nil {
			t.Fatalf("%s at %s: %v", path, sha, err)
		}
		var out []string
		for _, l := range blob.Lines {
			out = append(out, l.Text)
		}
		return out
	}
	if f.NewCommit == "" {
		t.Errorf("%s: no commit for the new side", f.NewPath)
	}
	var before, after []string
	if !f.IsNew && !f.IsBinary {
		before = read(f.OldCommit, f.OldPath)
	}
	if !f.IsDelete && !f.IsBinary {
		after = read(f.NewCommit, f.NewPath)
	}
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			if l.OldNum > 0 && before != nil && (l.OldNum > len(before) || before[l.OldNum-1] != l.Content) {
				t.Errorf("%s: old line %d is not %q at %s", f.OldPath, l.OldNum, l.Content, f.OldCommit)
			}
			if l.NewNum > 0 && after != nil && (l.NewNum > len(after) || after[l.NewNum-1] != l.Content) {
				t.Errorf("%s: new line %d is not %q at %s", f.NewPath, l.NewNum, l.Content, f.NewCommit)
			}
		}
	}
}

func TestDiffSince_RewrittenBaseBranch(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dir := filepath.Join(root, "alice", "since.git")
	testutil.InitBareRepo(t, dir)
	repo, err := gogit.PlainOpen(dir)
	if err != nil {
		t.Fatal(err)
	}
	st := repo.Storer
	init := commitFiles(t, st, map[string]string{"r": "r\n"})
	below := commitFiles(t, st, map[string]string{"r": "r\n", "p": "p\n"}, init)
	reviewed := commitFiles(t, st, map[string]string{"r": "r\n", "p": "p\n", "f": "f\n"}, below)
	setRef(t, st, "refs/heads/main", below)
	svc := NewCodeService(config.GitConfig{ReposRoot: root})
	recorded, err := svc.PullBaseSHA(context.Background(), FullViewOf("alice", "since"), "main", reviewed.String())
	if err != nil || recorded != below.String() {
		t.Fatalf("PullBaseSHA = %q, %v; want %s", recorded, err, below)
	}

	belowNow := commitFiles(t, st, map[string]string{"r": "r\n", "p": "p2\n"}, init)
	head := commitFiles(t, st, map[string]string{"r": "r\n", "p": "p2\n", "f": "f\nmore\n"}, belowNow)
	setRef(t, st, "refs/heads/main", belowNow)
	setRef(t, st, "refs/heads/feature", head)
	got := changesAndDiff(t, svc, model.ReviewedCommit{SHA: reviewed.String(), BaseSHA: recorded}, head)
	if want := []string{"f +more"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
