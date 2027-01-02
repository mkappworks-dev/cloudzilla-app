package service

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/storage/filesystem/dotgit"
	"github.com/mkappworks-dev/cloudzilla-app/internal/gitref"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// An annotated tag's Hash is its tag object's: peeling costs an object read per tag, and most callers only want names.
func (s *CodeService) ListRefs(ctx context.Context, v RefView, defaultBranch string) (*RefsResult, error) {
	return s.listRefs(ctx, v, defaultBranch, false)
}

func (s *CodeService) ListRefsPeeled(ctx context.Context, v RefView, defaultBranch string) (*RefsResult, error) {
	return s.listRefs(ctx, v, defaultBranch, true)
}

func (s *CodeService) listRefs(ctx context.Context, v RefView, defaultBranch string, peel bool) (*RefsResult, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return nil, err
	}

	var branches []BranchInfo
	branchIter, err := repo.Branches()
	if err != nil {
		return nil, err
	}
	_ = branchIter.ForEach(func(ref *plumbing.Reference) error {
		hash := ref.Hash().String()
		if len(hash) > 7 {
			hash = hash[:7]
		}
		branches = append(branches, BranchInfo{
			Name:      ref.Name().Short(),
			Hash:      hash,
			IsDefault: ref.Name().Short() == defaultBranch,
		})
		return nil
	})
	sort.Slice(branches, func(i, j int) bool { return branches[i].Name < branches[j].Name })

	var tags []TagInfo
	tagIter, err := repo.Tags()
	if err != nil {
		return nil, err
	}
	_ = tagIter.ForEach(func(ref *plumbing.Reference) error {
		target := ref.Hash()
		var when time.Time
		if peel {
			if tag, err := repo.TagObject(target); err == nil {
				when = tag.Tagger.When
			}
			target = peelTag(repo, target)
			if c, err := repo.CommitObject(target); err == nil && when.IsZero() {
				when = c.Committer.When
			}
		}
		hash := target.String()
		if len(hash) > 7 {
			hash = hash[:7]
		}
		tags = append(tags, TagInfo{
			Name: ref.Name().Short(),
			Hash: hash,
			When: when,
		})
		return nil
	})
	sort.Slice(tags, func(i, j int) bool {
		if !tags[i].When.Equal(tags[j].When) {
			return tags[i].When.After(tags[j].When)
		}
		return tags[i].Name < tags[j].Name
	})

	return &RefsResult{Branches: branches, Tags: tags}, nil
}

func (s *CodeService) HasBranch(ctx context.Context, v RefView, name string) bool {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return false
	}
	_, err = repo.Reference(plumbing.NewBranchReferenceName(name), true)
	return err == nil
}

// The longest branch or tag ending at a segment boundary wins, since a ref like feature/x spans segments. Otherwise the
// first segment is the ref, so SHAs and unknown refs still resolve (or fail).
func (s *CodeService) SplitRefPath(ctx context.Context, v RefView, refPath string) (ref, path string) {
	ref, path, _ = strings.Cut(refPath, "/")
	if path == "" {
		return ref, path
	}
	repo, err := s.openView(ctx, v)
	if err != nil {
		return ref, path
	}
	iter, err := repo.References()
	if err != nil {
		return ref, path
	}
	_ = iter.ForEach(func(r *plumbing.Reference) error {
		name := r.Name()
		if !name.IsBranch() && !name.IsTag() {
			return nil
		}
		short := name.Short()
		if len(short) > len(ref) && (refPath == short || strings.HasPrefix(refPath, short+"/")) {
			ref = short
			path = strings.TrimPrefix(refPath[len(short):], "/")
		}
		return nil
	})
	return ref, path
}

func (s *CodeService) CreateBranch(ctx context.Context, v RefView, name, fromRef string, checks ...RefCheck) error {
	if err := gitref.ValidateBranchName(name); err != nil {
		return err
	}
	repo, err := s.openView(ctx, v)
	if err != nil {
		return err
	}
	if _, err := repo.Reference(plumbing.NewBranchReferenceName(name), true); err == nil {
		return errors.New("branch already exists: " + name)
	}
	commit, _, err := v.resolve(ctx, repo, fromRef)
	if err != nil {
		return fmt.Errorf("from ref not found: %w", err)
	}
	return s.createRef(ctx, v, repo, plumbing.NewBranchReferenceName(name), commit.Hash, checks)
}

// hash must name a commit already in the repository.
func (s *CodeService) CreateBranchAt(ctx context.Context, v RefView, name string, hash plumbing.Hash, checks ...RefCheck) error {
	if err := gitref.ValidateBranchName(name); err != nil {
		return err
	}
	repo, err := s.openView(ctx, v)
	if err != nil {
		return err
	}
	if _, err := repo.Reference(plumbing.NewBranchReferenceName(name), true); err == nil {
		return errors.New("branch already exists: " + name)
	}
	if _, err := v.commitAt(ctx, repo, hash.String()); err != nil {
		return fmt.Errorf("from ref not found: %w", err)
	}
	return s.createRef(ctx, v, repo, plumbing.NewBranchReferenceName(name), hash, checks)
}

// createRef runs the checks once a private branch has its row, so that what they record is on its Invite list.
func (s *CodeService) createRef(ctx context.Context, v RefView, repo *gogit.Repository, name plumbing.ReferenceName, to plumbing.Hash, checks []RefCheck) error {
	err := s.moveRef(ctx, v, repo, name, to, func() error {
		if err := runChecks(repo, plumbing.ZeroHash, to, checks); err != nil {
			return err
		}
		if err := gitref.Move(repo.Storer, name, plumbing.ZeroHash, to); !errors.Is(err, ErrRefMoved) {
			return err
		}
		return fmt.Errorf("%s already exists", name.Short())
	})
	if err == nil && name.IsBranch() {
		var creator int64
		if v.viewer != nil {
			creator = *v.viewer
		}
		s.refAccess.branchMoved(ctx, v.repoID(), creator, name.Short(), plumbing.ZeroHash, to)
	}
	return err
}

func (s *CodeService) ResolveBranchOrTag(ctx context.Context, v RefView, short string) (*object.Commit, plumbing.ReferenceName, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return nil, "", err
	}
	for _, name := range []plumbing.ReferenceName{plumbing.NewBranchReferenceName(short), plumbing.NewTagReferenceName(short)} {
		ref, err := repo.Reference(name, true)
		if err != nil {
			continue
		}
		if commit, err := repo.CommitObject(peelTag(repo, ref.Hash())); err == nil {
			return commit, name, nil
		}
	}
	return nil, "", fmt.Errorf("%w: %s", ErrRefNotFound, short)
}

func (s *CodeService) RefHash(ctx context.Context, v RefView, name plumbing.ReferenceName) string {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return ""
	}
	ref, err := repo.Reference(name, true)
	if err != nil {
		return ""
	}
	return ref.Hash().String()
}

// isBranchName refuses what a pull request can't name as its branch: a commit, and a name that other lookups of a pull
// request's head would read as a full ref. git lets somebody push a branch with either name. NewHash, which older versions
// used, ignores what follows a full SHA.
func isBranchName(name string) bool {
	return !plumbing.IsHash(name[:min(len(name), 40)]) && !strings.HasPrefix(strings.ToLower(name), "refs/") && plumbing.NewBranchReferenceName(name).Validate() == nil
}

// BranchTip is zero when name is no branch that the viewer of v can see. Unlike ResolveRef it never answers with a tag, a
// commit or a ref of the server.
func (s *CodeService) BranchTip(ctx context.Context, v RefView, name string) (plumbing.Hash, error) {
	if !isBranchName(name) {
		return plumbing.ZeroHash, nil
	}
	repo, err := s.openView(ctx, v)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	ref, err := repo.Reference(plumbing.NewBranchReferenceName(name), true)
	if errors.Is(err, plumbing.ErrReferenceNotFound) || errors.Is(err, dotgit.ErrReferenceNameEscape) {
		return plumbing.ZeroHash, nil
	}
	if err != nil {
		return plumbing.ZeroHash, fmt.Errorf("branch %q: %w", name, err)
	}
	return ref.Hash(), nil
}

func (s *CodeService) branchGone(ctx context.Context, repo *model.Repository, branch string) bool {
	r, err := s.openView(ctx, FullView(repo))
	if err != nil {
		return false
	}
	_, err = r.Reference(plumbing.NewBranchReferenceName(branch), true)
	return errors.Is(err, plumbing.ErrReferenceNotFound)
}

// DeleteBranch also says whether the branch was private, which nothing can tell afterwards.
func (s *CodeService) DeleteBranch(ctx context.Context, v RefView, name string) (wasPrivate bool, err error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return false, err
	}
	ref := plumbing.NewBranchReferenceName(name)
	return s.moveRefTold(ctx, v, repo, ref, plumbing.ZeroHash, func() error { return repo.Storer.RemoveReference(ref) })
}

// DeleteBranchAt removes branch name only while it still points at at, so a push since the caller read it keeps its
// commits: ErrRefMoved otherwise.
func (s *CodeService) DeleteBranchAt(ctx context.Context, v RefView, name string, at plumbing.Hash) (wasPrivate bool, err error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return false, err
	}
	ref := plumbing.NewBranchReferenceName(name)
	return s.moveRefTold(ctx, v, repo, ref, plumbing.ZeroHash, func() error { return gitref.Move(repo.Storer, ref, at, plumbing.ZeroHash) })
}

func (s *CodeService) CreateTag(ctx context.Context, v RefView, name, fromRef string) error {
	return s.CreateTagAs(ctx, v, name, fromRef, 0)
}

func (s *CodeService) CreateTagAs(ctx context.Context, v RefView, name, fromRef string, userID int64, checks ...RefCheck) error {
	if err := gitref.ValidateName(name); err != nil {
		return err
	}
	repo, err := s.openView(ctx, v)
	if err != nil {
		return err
	}
	if _, err := repo.Reference(plumbing.NewTagReferenceName(name), true); err == nil {
		return errors.New("tag already exists: " + name)
	}
	commit, _, err := v.resolve(ctx, repo, fromRef)
	if err != nil {
		return fmt.Errorf("from ref not found: %w", err)
	}
	ref := plumbing.NewHashReference(plumbing.NewTagReferenceName(name), commit.Hash)
	if err := checkWorkflowFiles(ctx, repo, userID, &packp.Command{Name: ref.Name(), New: ref.Hash()}); err != nil {
		return err
	}
	return s.createRef(ctx, v, repo, ref.Name(), ref.Hash(), checks)
}

func (s *CodeService) DeleteTag(ctx context.Context, v RefView, name string) error {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return err
	}
	return repo.Storer.RemoveReference(plumbing.NewTagReferenceName(name))
}

func (s *CodeService) GetCodeOwners(ctx context.Context, v RefView, defaultBranch string) ([]model.CodeOwnerRule, error) {
	var raw []byte
	var err error
	for _, path := range []string{"CODEOWNERS", ".github/CODEOWNERS"} {
		raw, err = s.GetRawBlob(ctx, v, defaultBranch, path)
		if err == nil {
			break
		}
	}
	if raw == nil {
		return nil, nil
	}
	var rules []model.CodeOwnerRule
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		rule := model.CodeOwnerRule{Pattern: fields[0]}
		for _, owner := range fields[1:] {
			rule.Owners = append(rule.Owners, strings.TrimPrefix(owner, "@"))
		}
		rules = append(rules, rule)
	}
	return rules, nil
}

func (s *CodeService) MatchCodeOwners(ctx context.Context, rules []model.CodeOwnerRule, changedFiles []string) []string {
	seen := make(map[string]bool)
	var owners []string
	for _, rule := range rules {
		for _, file := range changedFiles {
			if codeOwnerMatches(rule.Pattern, file) {
				for _, o := range rule.Owners {
					if !seen[o] {
						seen[o] = true
						owners = append(owners, o)
					}
				}
				break
			}
		}
	}
	return owners
}

// codeOwnerMatches reports whether a CODEOWNERS pattern covers file: a pattern with no slash matches a name at any
// depth, a leading slash anchors it to the root, a trailing slash or "/**" covers a directory's whole tree, and a
// leading "**/" lets the rest sit at any depth. A malformed pattern matches nothing.
func codeOwnerMatches(pattern, file string) bool {
	anchored := strings.HasPrefix(pattern, "/")
	pattern = strings.TrimPrefix(pattern, "/")
	if rest, ok := strings.CutPrefix(pattern, "**/"); ok {
		pattern, anchored = rest, false
	}
	dir, tree := strings.CutSuffix(pattern, "/")
	if !tree {
		// A slash inside the pattern anchors it to the root, as in .gitignore.
		dir, tree = strings.CutSuffix(pattern, "/**")
		anchored = anchored || tree
	}
	if tree {
		anchored = anchored || strings.Contains(dir, "/")
		for _, parent := range parentDirs(file) {
			if parent == dir || !anchored && strings.HasSuffix(parent, "/"+dir) {
				return true
			}
		}
		return false
	}
	if !anchored && !strings.Contains(pattern, "/") {
		for _, name := range strings.Split(file, "/") {
			if ok, err := filepath.Match(pattern, name); err == nil && ok {
				return true
			}
		}
		return false
	}
	ok, err := filepath.Match(pattern, file)
	return err == nil && ok
}

func parentDirs(file string) []string {
	parts := strings.Split(file, "/")
	var out []string
	for i := 1; i < len(parts); i++ {
		out = append(out, strings.Join(parts[:i], "/"))
	}
	return out
}
