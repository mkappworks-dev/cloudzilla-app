package service

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"
)

const (
	apiCompareCommitLimit = 250
	apiCompareFileLimit   = 300
)

var ErrPathNotFound = errors.New("path not found")

type APIPerson struct {
	Name  string    `json:"name"`
	Email string    `json:"email"`
	Date  time.Time `json:"date"`
}

type APIBranch struct {
	Name string `json:"name"`
	// Private and InviteListID are set by the handler, like Protected.
	Private      bool   `json:"private"`
	InviteListID int64  `json:"invite_list_id,omitempty"`
	SHA          string `json:"sha"`
	Default      bool   `json:"default"`
	Protected    bool   `json:"protected"`
}

// APITag's SHA is the tagged commit, peeled through annotated tags.
type APITag struct {
	Name string `json:"name"`
	SHA  string `json:"sha"`
}

type APICommit struct {
	SHA       string    `json:"sha"`
	Message   string    `json:"message"`
	Author    APIPerson `json:"author"`
	Committer APIPerson `json:"committer"`
	Parents   []string  `json:"parents"`
}

type APIFileChange struct {
	Filename         string `json:"filename"`
	PreviousFilename string `json:"previous_filename,omitempty"`
	Status           string `json:"status"`
	Additions        int    `json:"additions"`
	Deletions        int    `json:"deletions"`
	Binary           bool   `json:"binary"`
	Generated        bool   `json:"generated,omitempty"`
	TooLarge         bool   `json:"too_large,omitempty"`
}

type APICommitDetail struct {
	APICommit
	Additions int `json:"additions"`
	Deletions int `json:"deletions"`
	// TooLarge says a file was not counted, so the totals are too low.
	TooLarge bool            `json:"too_large,omitempty"`
	Files    []APIFileChange `json:"files"`
}

type APIComparison struct {
	Status       string      `json:"status"`
	AheadBy      int         `json:"ahead_by"`
	BehindBy     int         `json:"behind_by"`
	BaseSHA      string      `json:"base_sha"`
	HeadSHA      string      `json:"head_sha"`
	MergeBaseSHA string      `json:"merge_base_sha,omitempty"`
	TotalCommits int         `json:"total_commits"`
	Commits      []APICommit `json:"commits"`
	TotalFiles   int         `json:"total_files"`
	Additions    int         `json:"additions"`
	Deletions    int         `json:"deletions"`
	// TooLarge says a file was not counted, which may be one past the end of Files.
	TooLarge bool            `json:"too_large,omitempty"`
	Files    []APIFileChange `json:"files"`
}

type APIContentEntry struct {
	Type string `json:"type"`
	Name string `json:"name"`
	Path string `json:"path"`
	SHA  string `json:"sha"`
	Size int64  `json:"size"`
}

type APIFile struct {
	Type     string `json:"type"`
	Name     string `json:"name"`
	Path     string `json:"path"`
	Ref      string `json:"ref"`
	SHA      string `json:"sha"`
	Size     int64  `json:"size"`
	Encoding string `json:"encoding,omitempty"`
	Content  string `json:"content,omitempty"`
	// DownloadURL is set by the handler on a file whose content was left out.
	DownloadURL string `json:"download_url,omitempty"`
}

type APIDir struct {
	Type    string            `json:"type"`
	Name    string            `json:"name"`
	Path    string            `json:"path"`
	Ref     string            `json:"ref"`
	SHA     string            `json:"sha"`
	Entries []APIContentEntry `json:"entries"`
}

func apiPerson(s object.Signature) APIPerson {
	return APIPerson{Name: s.Name, Email: s.Email, Date: s.When}
}

func apiCommit(c *object.Commit) APICommit {
	parents := make([]string, len(c.ParentHashes))
	for i, p := range c.ParentHashes {
		parents[i] = p.String()
	}
	return APICommit{
		SHA:       c.Hash.String(),
		Message:   strings.TrimRight(c.Message, "\n"),
		Author:    apiPerson(c.Author),
		Committer: apiPerson(c.Committer),
		Parents:   parents,
	}
}

func isTooLarge(f FileDiff) bool { return f.TooLarge }

func apiFileChanges(files []FileDiff) []APIFileChange {
	out := make([]APIFileChange, len(files))
	for i, f := range files {
		c := APIFileChange{Filename: f.DisplayPath(), Additions: f.Added, Deletions: f.Deleted, Binary: f.IsBinary && !f.TooLarge, Generated: f.Generated, TooLarge: f.TooLarge, Status: "modified"}
		switch {
		case f.IsNew:
			c.Status = "added"
		case f.IsDelete:
			c.Status = "removed"
		case f.OldPath != f.NewPath:
			c.Status, c.PreviousFilename = "renamed", f.OldPath
		}
		out[i] = c
	}
	return out
}

// Protected is left for the caller to fill.
func (s *CodeService) APIBranches(ctx context.Context, v RefView, defaultBranch string) ([]APIBranch, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return nil, err
	}
	iter, err := repo.Branches()
	if err != nil {
		return nil, err
	}
	branches := []APIBranch{}
	_ = iter.ForEach(func(ref *plumbing.Reference) error {
		name := ref.Name().Short()
		branches = append(branches, APIBranch{Name: name, SHA: ref.Hash().String(), Default: name == defaultBranch})
		return nil
	})
	sort.Slice(branches, func(i, j int) bool { return branches[i].Name < branches[j].Name })
	return branches, nil
}

func (s *CodeService) APIBranch(ctx context.Context, v RefView, name, defaultBranch string) (*APIBranch, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return nil, err
	}
	ref, err := repo.Reference(plumbing.NewBranchReferenceName(name), true)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrRefNotFound, name)
	}
	return &APIBranch{Name: name, SHA: ref.Hash().String(), Default: name == defaultBranch}, nil
}

func (s *CodeService) APITags(ctx context.Context, v RefView) ([]APITag, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return nil, err
	}
	iter, err := repo.Tags()
	if err != nil {
		return nil, err
	}
	tags := []APITag{}
	_ = iter.ForEach(func(ref *plumbing.Reference) error {
		tags = append(tags, APITag{Name: ref.Name().Short(), SHA: peelTag(repo, ref.Hash()).String()})
		return nil
	})
	sort.Slice(tags, func(i, j int) bool { return tags[i].Name < tags[j].Name })
	return tags, nil
}

func (s *CodeService) APICommits(ctx context.Context, v RefView, ref, path string, page, perPage int) (commits []APICommit, hasNext bool, err error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return nil, false, err
	}
	head, _, err := v.resolve(ctx, repo, ref)
	if err != nil {
		return nil, false, err
	}
	opts := &gogit.LogOptions{From: head.Hash, Order: gogit.LogOrderCommitterTime}
	if path = strings.Trim(path, "/"); path != "" {
		opts.PathFilter = func(p string) bool { return p == path || strings.HasPrefix(p, path+"/") }
	}
	iter, err := repo.Log(opts)
	if err != nil {
		return nil, false, err
	}
	defer iter.Close()

	skip := (page - 1) * perPage
	seen := 0
	commits = []APICommit{}
	err = iter.ForEach(func(c *object.Commit) error {
		seen++
		if seen <= skip {
			return nil
		}
		if len(commits) == perPage {
			hasNext = true
			return storer.ErrStop
		}
		commits = append(commits, apiCommit(c))
		return nil
	})
	if err != nil && !errors.Is(err, storer.ErrStop) {
		return nil, false, err
	}
	return commits, hasNext, nil
}

func (s *CodeService) APICommitDetail(ctx context.Context, v RefView, ref string) (*APICommitDetail, error) {
	commit, _, err := s.ResolveRef(ctx, v, ref)
	if err != nil {
		return nil, err
	}
	detail, _, err := s.loadCommit(ctx, v, commit.Hash.String(), countChanges, true)
	if err != nil {
		return nil, err
	}
	if detail.DiffTooLarge {
		return nil, ErrDiffTooLarge
	}
	return &APICommitDetail{
		APICommit: apiCommit(commit),
		Additions: detail.TotalAdded,
		Deletions: detail.TotalDeleted,
		TooLarge:  slices.ContainsFunc(detail.Files, isTooLarge),
		Files:     apiFileChanges(detail.Files),
	}, nil
}

// APICompare summarises head against base the way a pull request from head into base would: commits head has that base
// lacks, and the diff from their merge base.
func (s *CodeService) APICompare(ctx context.Context, v, headView RefView, base, head string) (*APIComparison, error) {
	repo, headHash, err := s.openForCompare(ctx, v, headView, head)
	if err != nil {
		return nil, err
	}
	baseCommit, _, err := v.resolve(ctx, repo, base)
	if err != nil {
		return nil, err
	}
	headCommit, err := compareHead(ctx, v, repo, head, headHash)
	if err != nil {
		return nil, err
	}
	ahead, err := commitRange(repo, baseCommit.Hash, headCommit.Hash)
	if err != nil {
		return nil, err
	}
	behind, err := commitRange(repo, headCommit.Hash, baseCommit.Hash)
	if err != nil {
		return nil, err
	}
	diff, from, err := readPullDiff(ctx, repo, baseCommit, headCommit, countChanges)
	if err != nil {
		return nil, err
	}
	out := &APIComparison{
		Status:       "diverged",
		AheadBy:      len(ahead),
		BehindBy:     len(behind),
		BaseSHA:      baseCommit.Hash.String(),
		HeadSHA:      headCommit.Hash.String(),
		TotalCommits: len(ahead),
		Commits:      []APICommit{},
		TotalFiles:   len(diff.Files),
		Additions:    diff.TotalAdded,
		Deletions:    diff.TotalDeleted,
		TooLarge:     slices.ContainsFunc(diff.Files, isTooLarge),
	}
	switch {
	case len(ahead) == 0 && len(behind) == 0:
		out.Status = "identical"
	case len(behind) == 0:
		out.Status = "ahead"
	case len(ahead) == 0:
		out.Status = "behind"
	}
	if mb, err := findMergeBase(repo, baseCommit, headCommit); err == nil {
		out.MergeBaseSHA = mb.Hash.String()
	} else if !errors.Is(err, ErrNoCommonAncestor) {
		return nil, err
	}
	for _, c := range ahead[:min(len(ahead), apiCompareCommitLimit)] {
		out.Commits = append(out.Commits, apiCommit(c))
	}
	listed := diff.Files[:min(len(diff.Files), apiCompareFileLimit)]
	markFiles(ctx, repo.Storer, from.TreeHash, listed)
	out.Files = apiFileChanges(listed)
	return out, nil
}

func (s *CodeService) APIContents(ctx context.Context, v RefView, ref, path string, maxInline int64) (file *APIFile, dir *APIDir, err error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return nil, nil, err
	}
	commit, resolved, err := v.resolve(ctx, repo, ref)
	if err != nil {
		return nil, nil, err
	}
	root, err := commit.Tree()
	if err != nil {
		return nil, nil, err
	}
	path = strings.Trim(path, "/")
	if path == "" {
		d, err := apiDir(repo.Storer, root, "", resolved, root.Hash.String())
		return nil, d, err
	}
	if hasDotSegment(path) {
		return nil, nil, ErrPathNotFound
	}
	entry, err := root.FindEntry(path)
	if err != nil {
		return nil, nil, ErrPathNotFound
	}
	name := path[strings.LastIndex(path, "/")+1:]
	switch entry.Mode {
	case filemode.Dir:
		tree, err := repo.TreeObject(entry.Hash)
		if err != nil {
			return nil, nil, err
		}
		d, err := apiDir(repo.Storer, tree, path, resolved, entry.Hash.String())
		return nil, d, err
	case filemode.Submodule:
		return &APIFile{Type: "submodule", Name: name, Path: path, Ref: resolved, SHA: entry.Hash.String()}, nil, nil
	}
	f, err := commit.File(path)
	if err != nil {
		return nil, nil, err
	}
	typ := "file"
	if entry.Mode == filemode.Symlink {
		typ = "symlink"
	}
	if f.Size > maxInline {
		return &APIFile{Type: typ, Name: name, Path: path, Ref: resolved, SHA: entry.Hash.String(), Size: f.Size, Encoding: "none"}, nil, nil
	}
	r, err := f.Reader()
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = r.Close() }()
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, nil, err
	}
	return &APIFile{
		Type: typ, Name: name, Path: path, Ref: resolved, SHA: entry.Hash.String(), Size: f.Size,
		Encoding: "base64", Content: base64.StdEncoding.EncodeToString(data),
	}, nil, nil
}

func hasDotSegment(path string) bool {
	for _, seg := range strings.Split(path, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return true
		}
	}
	return false
}

func apiDir(st storer.EncodedObjectStorer, tree *object.Tree, path, ref, sha string) (*APIDir, error) {
	d := &APIDir{Type: "dir", Name: path[strings.LastIndex(path, "/")+1:], Path: path, Ref: ref, SHA: sha, Entries: []APIContentEntry{}}
	for _, e := range tree.Entries {
		ce := APIContentEntry{Name: e.Name, Path: joinPath(path, e.Name), SHA: e.Hash.String()}
		switch e.Mode {
		case filemode.Dir:
			ce.Type = "dir"
		case filemode.Submodule:
			ce.Type = "submodule"
		default:
			ce.Type = "file"
			if e.Mode == filemode.Symlink {
				ce.Type = "symlink"
			}
			size, err := objectSize(st, e.Hash)
			if err != nil {
				return nil, err
			}
			ce.Size = size
		}
		d.Entries = append(d.Entries, ce)
	}
	sort.SliceStable(d.Entries, func(i, j int) bool {
		di, dj := d.Entries[i].Type == "dir", d.Entries[j].Type == "dir"
		if di != dj {
			return di
		}
		return d.Entries[i].Name < d.Entries[j].Name
	})
	return d, nil
}
