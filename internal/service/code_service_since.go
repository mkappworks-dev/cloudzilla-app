package service

import (
	"context"
	"errors"
	"slices"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/textmerge"
)

type DiffPaths struct{ Old, New string }

func PathsOf(files []FileDiff) []DiffPaths {
	paths := make([]DiffPaths, len(files))
	for i, f := range files {
		paths[i] = DiffPaths{Old: f.OldPath, New: f.DisplayPath()}
	}
	return paths
}

type ReviewChange struct {
	Path       string
	ReviewedAs string
	Dropped    bool
}

type BaseChanges string

const (
	BaseUntouched BaseChanges = ""
	BaseHidden    BaseChanges = "hidden"
	BaseOnly      BaseChanges = "only"
	BaseMixed     BaseChanges = "mixed"
)

type FileSince struct {
	Dropped bool
	Base    BaseChanges
}

func (f FileDiff) ShowsPullLines() bool {
	return f.Since == nil || !f.Since.Dropped && f.Since.Base == BaseMixed
}

type sinceTrees struct {
	repo                               *gogit.Repository
	reviewed, reviewedBase, base, head *object.Tree
	reviewedSHA, baseSHA, headSHA      string
}

func (s *CodeService) PullBaseSHA(ctx context.Context, v RefView, base, head string) (string, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return "", err
	}
	baseCommit, _, err := v.resolve(ctx, repo, base)
	if err != nil {
		return "", err
	}
	headCommit, err := v.commitAt(ctx, repo, head)
	if err != nil {
		return "", err
	}
	from, err := pullBaseCommit(repo, baseCommit, headCommit)
	if err != nil {
		return "", err
	}
	return from.Hash.String(), nil
}

func (s *CodeService) ChangedSince(ctx context.Context, v RefView, reviewed model.ReviewedCommit, base, head string, files []DiffPaths) (changed []ReviewChange, known bool, err error) {
	if reviewed.SHA == "" {
		return nil, false, nil
	}
	if reviewed.SHA == head {
		return nil, true, nil
	}
	t, known, err := s.sinceTrees(ctx, v, reviewed, base, head)
	if err != nil || !known {
		return nil, false, err
	}
	changed, err = t.changes(ctx, files)
	return changed, err == nil, err
}

func (s *CodeService) DiffSince(ctx context.Context, v RefView, reviewed model.ReviewedCommit, base, head string, whole []FileDiff, changed []ReviewChange) (*PRDiffResult, error) {
	t, known, err := s.sinceTrees(ctx, v, reviewed, base, head)
	if err != nil {
		return nil, err
	}
	if !known {
		return nil, errReviewUnreadable
	}
	byPath := make(map[string]FileDiff, len(whole))
	for _, f := range whole {
		byPath[f.DisplayPath()] = f
	}
	ctx, free := HoldDiffSlot(ctx)
	defer free()
	diff, err := t.diff(newDiffBudget(ctx, t.repo.Storer), changed, byPath)
	if err != nil {
		return nil, err
	}
	markFiles(ctx, t.repo.Storer, t.base.Hash, diff.Files)
	return diff, nil
}

func (t sinceTrees) diff(b *diffBudget, changed []ReviewChange, byPath map[string]FileDiff) (*PRDiffResult, error) {
	out := &PRDiffResult{}
	for _, c := range changed {
		// Merging a file with its new base reads it outside b.
		if err := b.timeLeft(); err != nil {
			return nil, err
		}
		f, err := t.diffFile(b, c, byPath[c.Path])
		if err != nil {
			return nil, err
		}
		out.TotalAdded += f.Added
		out.TotalDeleted += f.Deleted
		out.Files = append(out.Files, f)
	}
	return out, nil
}

func (s *CodeService) sinceTrees(ctx context.Context, v RefView, reviewed model.ReviewedCommit, base, head string) (t sinceTrees, known bool, err error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return t, false, err
	}
	reviewedCommit, err := v.commitAt(ctx, repo, reviewed.SHA)
	if err != nil {
		return t, false, nil
	}
	headCommit, err := v.commitAt(ctx, repo, head)
	if err != nil {
		return t, false, err
	}
	baseCommit, _, err := v.resolve(ctx, repo, base)
	if err != nil {
		return t, false, err
	}
	from, err := pullBaseCommit(repo, baseCommit, headCommit)
	if err != nil {
		return t, false, err
	}
	reviewedFrom, err := v.commitAt(ctx, repo, reviewed.BaseSHA)
	if err != nil {
		if reviewedFrom, err = pullBaseCommit(repo, baseCommit, reviewedCommit); err != nil {
			return t, false, err
		}
	}
	t.repo = repo
	t.reviewedSHA, t.baseSHA, t.headSHA = reviewedCommit.Hash.String(), from.Hash.String(), headCommit.Hash.String()
	for _, x := range []struct {
		tree   **object.Tree
		commit *object.Commit
	}{{&t.reviewed, reviewedCommit}, {&t.reviewedBase, reviewedFrom}, {&t.base, from}, {&t.head, headCommit}} {
		if *x.tree, err = x.commit.Tree(); err != nil {
			return t, false, err
		}
	}
	return t, true, nil
}

func (t sinceTrees) changes(ctx context.Context, files []DiffPaths) ([]ReviewChange, error) {
	inDiff := map[string]bool{}
	for _, f := range files {
		inDiff[f.Old], inDiff[f.New] = true, true
	}
	dropped, err := t.dropped(ctx, inDiff)
	if err != nil {
		return nil, err
	}
	var changed []ReviewChange
	for _, f := range files {
		c := ReviewChange{Path: f.New, ReviewedAs: f.New}
		was, err := fileAt(t.reviewed, f.New)
		if err != nil {
			return nil, err
		}
		if was == (mergeFile{}) && f.Old != f.New {
			c.ReviewedAs = f.Old
			if was, err = fileAt(t.reviewed, f.Old); err != nil {
				return nil, err
			}
		}
		is, err := fileAt(t.head, f.New)
		if err != nil {
			return nil, err
		}
		if was != is || c.ReviewedAs != c.Path {
			changed = append(changed, c)
		}
	}
	return t.pairRenames(ctx, append(changed, dropped...))
}

func (t sinceTrees) dropped(ctx context.Context, inDiff map[string]bool) ([]ReviewChange, error) {
	diffs, err := diffTrees(ctx, t.repo.Storer, t.reviewedBase, t.reviewed, false)
	if err != nil {
		return nil, err
	}
	var out []ReviewChange
	b := newDiffBudget(ctx, t.repo.Storer)
	for _, d := range diffs {
		if err := b.timeLeft(); err != nil {
			return nil, err
		}
		path := d.To.Name
		if path == "" {
			path = d.From.Name
		}
		if inDiff[path] {
			continue
		}
		sides, err := t.sides(path, path, path)
		if err != nil {
			return nil, err
		}
		if sides.reviewed == sides.head {
			continue
		}
		expected, _, ok, err := t.withBase(sides)
		if err != nil {
			return nil, err
		}
		if !ok || expected != sides.head {
			out = append(out, ReviewChange{Path: path, ReviewedAs: path, Dropped: true})
		}
	}
	return out, nil
}

func (t sinceTrees) pairRenames(ctx context.Context, changed []ReviewChange) ([]ReviewChange, error) {
	var gone, added object.Changes
	for _, c := range changed {
		was, err := fileAt(t.reviewed, c.ReviewedAs)
		if err != nil {
			return nil, err
		}
		is, err := fileAt(t.head, c.Path)
		if err != nil {
			return nil, err
		}
		entry := func(tree *object.Tree, f mergeFile) object.ChangeEntry {
			return object.ChangeEntry{Name: c.Path, Tree: tree, TreeEntry: object.TreeEntry{Name: c.Path, Mode: f.mode, Hash: f.hash}}
		}
		switch {
		case c.Dropped && was.mode.IsFile() && is == (mergeFile{}):
			gone = append(gone, &object.Change{From: entry(t.reviewed, was)})
		case was == (mergeFile{}) && is.mode.IsFile():
			added = append(added, &object.Change{To: entry(t.head, is)})
		}
	}
	if len(gone) == 0 || len(added) == 0 {
		return changed, nil
	}
	paired, err := pairRenames(ctx, t.repo.Storer, slices.Concat(gone, added))
	if err != nil {
		return nil, err
	}
	reviewedAs, renamed := map[string]string{}, map[string]bool{}
	for _, p := range paired {
		if p.From.Name != "" && p.To.Name != "" {
			reviewedAs[p.To.Name], renamed[p.From.Name] = p.From.Name, true
		}
	}
	var out []ReviewChange
	for _, c := range changed {
		if c.Dropped && renamed[c.Path] {
			continue
		}
		if from := reviewedAs[c.Path]; from != "" {
			c.ReviewedAs = from
		}
		out = append(out, c)
	}
	return out, nil
}

type fileSides struct{ reviewedBase, reviewed, base, head mergeFile }

func (t sinceTrees) sides(basePath, reviewedPath, headPath string) (s fileSides, err error) {
	for _, x := range []struct {
		file *mergeFile
		tree *object.Tree
		path string
	}{{&s.reviewedBase, t.reviewedBase, basePath}, {&s.reviewed, t.reviewed, reviewedPath}, {&s.base, t.base, basePath}, {&s.head, t.head, headPath}} {
		if *x.file, err = fileAt(x.tree, x.path); err != nil {
			return s, err
		}
	}
	return s, nil
}

func (t sinceTrees) withBase(s fileSides) (f mergeFile, merged *string, ok bool, err error) {
	switch {
	case s.reviewedBase == s.base, s.reviewed == s.base:
		return s.reviewed, nil, true, nil
	case s.reviewed == s.reviewedBase:
		return s.base, nil, true, nil
	}
	for _, f := range []mergeFile{s.reviewedBase, s.reviewed, s.base} {
		if f.mode != filemode.Regular && f.mode != filemode.Executable {
			return mergeFile{}, nil, false, nil
		}
		size, err := blobSize(t.repo, f.hash)
		if err != nil {
			return mergeFile{}, nil, false, err
		}
		if size > maxResolvableBytes {
			return mergeFile{}, nil, false, nil
		}
	}
	was, reviewed, base, binary, err := readTexts(t.repo, s.reviewedBase.hash, true, s.reviewed.hash, s.base.hash)
	if err != nil || binary {
		return mergeFile{}, nil, false, err
	}
	res := textmerge.Merge(was, reviewed, base, "")
	if res.Conflicts > 0 {
		return mergeFile{}, nil, false, nil
	}
	f = mergeFile{hash: plumbing.ComputeHash(plumbing.BlobObject, []byte(res.Text)), mode: s.reviewed.mode}
	if s.reviewed.mode == s.reviewedBase.mode {
		f.mode = s.base.mode
	}
	return f, &res.Text, true, nil
}

func (t sinceTrees) diffFile(b *diffBudget, c ReviewChange, whole FileDiff) (FileDiff, error) {
	basePath := c.ReviewedAs
	if !c.Dropped && !whole.IsNew {
		basePath = whole.OldPath
	}
	sides, err := t.sides(basePath, c.ReviewedAs, c.Path)
	if err != nil {
		return FileDiff{}, err
	}
	since := &FileSince{Dropped: c.Dropped}
	before, merged, ok, err := t.withBase(sides)
	switch {
	case err != nil:
		return FileDiff{}, err
	case !ok && !c.Dropped:
		since.Base = BaseMixed
		whole.Since = since
		return whole, nil
	case !ok:
		since.Base, before = BaseMixed, sides.reviewed
	case before == sides.head && c.ReviewedAs == c.Path:
		since.Base = BaseOnly
	case before != sides.reviewed:
		since.Base = BaseHidden
	}

	f := FileDiff{
		OldPath: c.ReviewedAs, NewPath: c.Path, Since: since,
		IsNew: before == mergeFile{}, IsDelete: sides.head == mergeFile{},
		OldBlob: before.hash, NewBlob: sides.head.hash, NewCommit: t.headSHA,
	}
	switch {
	case merged != nil:
	case before == sides.reviewed:
		f.OldCommit = t.reviewedSHA
	case before == sides.base && basePath == c.ReviewedAs:
		f.OldCommit = t.baseSHA
	}
	if f.IsNew {
		f.OldPath = c.Path
	}
	if f.IsDelete {
		f.NewPath = f.OldPath
	}
	if before.hash != sides.head.hash {
		if err := t.fillHunks(b, &f, before, merged, sides.head); err != nil {
			return FileDiff{}, err
		}
	}
	if f.IsDelete && !c.Dropped {
		f.OldBlob = whole.OldBlob
	}
	return f, nil
}

func (t sinceTrees) fillHunks(b *diffBudget, f *FileDiff, before mergeFile, merged *string, after mergeFile) error {
	var old, now sideText
	var err error
	if merged != nil {
		old.text = *merged
		b.bytes -= len(*merged)
		f.oldText = *merged
	} else if old, err = b.side(before); err != nil {
		return err
	} else if f.IsDelete {
		f.oldText = old.text
	}
	if now, err = b.side(after); err != nil {
		return err
	}
	return b.show(f, old, now)
}

func (b *diffBudget) side(f mergeFile) (sideText, error) {
	switch f.mode {
	case filemode.Empty:
		return sideText{}, nil
	case filemode.Submodule:
		return sideText{binary: true}, nil
	}
	return b.read(f.hash)
}

var errReviewUnreadable = errors.New("the reviewed commit can't be read")
