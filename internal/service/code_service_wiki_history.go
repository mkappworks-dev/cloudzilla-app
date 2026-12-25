package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
)

type WikiRevision struct {
	SHA         string
	Message     string
	AuthorName  string
	AuthorEmail string
	AuthorTime  time.Time
	// Slug is the page's name in this revision; before a rename it is the old name.
	Slug        string
	RenamedFrom string

	blob     plumbing.Hash
	prevBlob plumbing.Hash
}

type WikiRevisionList struct {
	Revisions  []WikiRevision
	Total      int
	Page       int
	TotalPages int
}

const WikiRevisionsPerPage = 30

func newWikiRevision(c *object.Commit, slug string) WikiRevision {
	return WikiRevision{
		SHA:         c.Hash.String(),
		Message:     strings.TrimSpace(c.Message),
		AuthorName:  c.Author.Name,
		AuthorEmail: c.Author.Email,
		AuthorTime:  c.Author.When,
		Slug:        slug,
	}
}

// openWikiHistory returns a nil repo, without error, when the wiki does not exist yet.
func (s *CodeService) openWikiHistory(ctx context.Context, owner, repoName string) (*gogit.Repository, error) {
	repo, err := s.openWiki(ctx, owner, repoName)
	if err != nil {
		if errors.Is(err, gogit.ErrRepositoryNotExists) {
			return nil, nil
		}
		return nil, fmt.Errorf("wiki open: %w", err)
	}
	return repo, nil
}

// An imported wiki had these before the import gave every page a .md at the root.
var wikiPageExts = []string{".md", ".markdown", ".mdown", ".mkdn", ".mkd"}

// wikiPageName splits a page's extension off, false for a file that is no page.
func wikiPageName(file string) (string, bool) {
	for _, ext := range wikiPageExts {
		if name := strings.TrimSuffix(file, ext); name != file && name != "" && !strings.HasSuffix(name, "/") {
			return name, true
		}
	}
	return file, false
}

const (
	maxWikiFiles = 10_000
	maxWikiDepth = 8
	// Of one version. The history of an imported wiki can hold anything.
	maxWikiPageBytes = 10 << 20
	// How many entries the versions of a wiki may have together before its history is cut off there. A commit counts for
	// a hundred, so that empty ones come to an end too.
	maxWikiHistoryEntries = 5_000_000
	wikiCommitCost        = 100
)

var errWikiTooLarge = errors.New("wiki: too many files or folders")

// wikiFiles lists a commit's regular files by path. Only an imported wiki's past has folders, and a tree that names one
// subtree many times over could unfold without end. seen counts the entries read on the way.
func wikiFiles(ctx context.Context, repo *gogit.Repository, c *object.Commit) (files map[string]plumbing.Hash, seen int, err error) {
	files = map[string]plumbing.Hash{}
	var add func(tree plumbing.Hash, dir string, depth int) error
	add = func(hash plumbing.Hash, dir string, depth int) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		tree, err := repo.TreeObject(hash)
		if err != nil {
			return err
		}
		if seen += len(tree.Entries); seen > maxWikiFiles || depth > maxWikiDepth {
			return errWikiTooLarge
		}
		for _, e := range tree.Entries {
			// git itself refuses these names, so no real page has them.
			if strings.Contains(e.Name, "/") || e.Name == "." || e.Name == ".." || strings.EqualFold(e.Name, ".git") {
				continue
			}
			switch e.Mode {
			case filemode.Regular, filemode.Executable, filemode.Deprecated:
				files[dir+e.Name] = e.Hash
			case filemode.Dir:
				if err := add(e.Hash, dir+e.Name+"/", depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	err = add(c.TreeHash, "", 0)
	return files, seen, err
}

// wikiHeadCommit returns a nil commit, without error, for a wiki with no commits yet.
func wikiHeadCommit(repo *gogit.Repository) (*object.Commit, error) {
	head, err := repo.Head()
	if err != nil {
		if errors.Is(err, plumbing.ErrReferenceNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("wiki head: %w", err)
	}
	return repo.CommitObject(head.Hash())
}

// The web editor writes one parent per commit. A merge from before an import counts as one change, to its first parent.
func walkWikiHistory(ctx context.Context, repo *gogit.Repository, visit func(c *object.Commit, entries, parentEntries map[string]plumbing.Hash) bool) error {
	c, err := wikiHeadCommit(repo)
	if err != nil || c == nil {
		return err
	}
	entries, total, err := wikiFiles(ctx, repo, c)
	if err != nil {
		return err
	}
	for {
		var parent *object.Commit
		var parentEntries map[string]plumbing.Hash
		if c.NumParents() > 0 {
			if parent, err = c.Parent(0); err != nil {
				return err
			}
			var seen int
			parentEntries, seen, err = wikiFiles(ctx, repo, parent)
			if total += seen + wikiCommitCost; errors.Is(err, errWikiTooLarge) || total > maxWikiHistoryEntries {
				parent, parentEntries = nil, nil
			} else if err != nil {
				return err
			}
		}
		if !visit(c, entries, parentEntries) || parent == nil {
			return nil
		}
		c, entries = parent, parentEntries
	}
}

func renamedFromFile(entries, parentEntries map[string]plumbing.Hash, blob plumbing.Hash) string {
	var candidates []string
	for name, h := range parentEntries {
		if _, page := wikiPageName(name); h != blob || !page {
			continue
		}
		if _, still := entries[name]; !still {
			candidates = append(candidates, name)
		}
	}
	if len(candidates) == 0 {
		return ""
	}
	sort.Strings(candidates)
	return candidates[0]
}

func wikiPageHistory(ctx context.Context, repo *gogit.Repository, slug string) ([]WikiRevision, error) {
	var revs []WikiRevision
	current := slug + ".md"
	err := walkWikiHistory(ctx, repo, func(c *object.Commit, entries, parentEntries map[string]plumbing.Hash) bool {
		h, ok := entries[current]
		if !ok {
			return false
		}
		ph, inParent := parentEntries[current]
		if inParent && ph == h {
			return true
		}
		name, _ := wikiPageName(current)
		rev := newWikiRevision(c, name)
		rev.blob = h
		if inParent {
			rev.prevBlob = ph
			revs = append(revs, rev)
			return true
		}
		if old := renamedFromFile(entries, parentEntries, h); old != "" {
			rev.RenamedFrom, _ = wikiPageName(old)
			rev.prevBlob = h
			revs = append(revs, rev)
			current = old
			return true
		}
		revs = append(revs, rev)
		return false
	})
	return revs, err
}

func (s *CodeService) WikiPageRevisions(ctx context.Context, owner, repoName, slug string, page, perPage int) (WikiRevisionList, error) {
	list := WikiRevisionList{Page: 1, TotalPages: 1}
	repo, err := s.openWikiHistory(ctx, owner, repoName)
	if err != nil || repo == nil {
		return list, err
	}
	revs, err := wikiPageHistory(ctx, repo, slug)
	if err != nil {
		return list, err
	}
	list.Total = len(revs)
	list.TotalPages = max(1, (len(revs)+perPage-1)/perPage)
	list.Page = min(max(page, 1), list.TotalPages)
	start := (list.Page - 1) * perPage
	list.Revisions = revs[start:min(start+perPage, len(revs))]
	return list, nil
}

func (s *CodeService) WikiPageLastEdits(ctx context.Context, owner, repoName string, slugs []string) (map[string]WikiRevision, error) {
	repo, err := s.openWikiHistory(ctx, owner, repoName)
	if err != nil || repo == nil {
		return map[string]WikiRevision{}, err
	}
	return wikiPageLastEdits(ctx, repo, slugs)
}

func wikiPageLastEdits(ctx context.Context, repo *gogit.Repository, slugs []string) (map[string]WikiRevision, error) {
	out := make(map[string]WikiRevision, len(slugs))
	if len(slugs) == 0 {
		return out, nil
	}
	pending := make(map[string]bool, len(slugs))
	for _, slug := range slugs {
		pending[slug] = true
	}
	err := walkWikiHistory(ctx, repo, func(c *object.Commit, entries, parentEntries map[string]plumbing.Hash) bool {
		for slug := range pending {
			h, ok := entries[slug+".md"]
			if !ok {
				delete(pending, slug)
				continue
			}
			if ph, inParent := parentEntries[slug+".md"]; inParent && ph == h {
				continue
			}
			out[slug] = newWikiRevision(c, slug)
			delete(pending, slug)
		}
		return len(pending) > 0
	})
	return out, err
}

var ErrWikiRevisionNotFound = errors.New("wiki: revision not found")

var wikiRevisionSHA = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

type WikiRevisionDetail struct {
	Revision WikiRevision
	// Number counts from 1 for the page's first revision.
	Number   int
	Total    int
	Previous *WikiRevision
	Diff     FileDiff
	Content  string
}

func (s *CodeService) WikiPageRevision(ctx context.Context, owner, repoName, slug, sha string) (WikiRevisionDetail, error) {
	sha = strings.ToLower(sha)
	if !wikiRevisionSHA.MatchString(sha) {
		return WikiRevisionDetail{}, ErrWikiRevisionNotFound
	}
	repo, err := s.openWikiHistory(ctx, owner, repoName)
	if err != nil {
		return WikiRevisionDetail{}, err
	}
	if repo == nil {
		return WikiRevisionDetail{}, ErrWikiRevisionNotFound
	}
	revs, err := wikiPageHistory(ctx, repo, slug)
	if err != nil {
		return WikiRevisionDetail{}, err
	}
	idx := -1
	for i, rev := range revs {
		if strings.HasPrefix(rev.SHA, sha) {
			if idx >= 0 {
				return WikiRevisionDetail{}, ErrWikiRevisionNotFound
			}
			idx = i
		}
	}
	if idx < 0 {
		return WikiRevisionDetail{}, ErrWikiRevisionNotFound
	}

	rev := revs[idx]
	detail := WikiRevisionDetail{Revision: rev, Number: len(revs) - idx, Total: len(revs)}
	content, err := readWikiBlob(repo, rev.blob)
	if err != nil {
		return WikiRevisionDetail{}, err
	}
	detail.Content = content
	var oldContent, oldPath string
	if idx+1 < len(revs) {
		prev := revs[idx+1]
		detail.Previous = &prev
		oldPath = prev.Slug + ".md"
		if oldContent, err = readWikiBlob(repo, rev.prevBlob); err != nil {
			return WikiRevisionDetail{}, err
		}
	}
	detail.Diff = s.DiffContent(ctx, oldPath, rev.Slug+".md", []byte(oldContent), []byte(content))
	detail.Diff.IsNew = detail.Previous == nil
	return detail, nil
}

func readWikiBlob(repo *gogit.Repository, hash plumbing.Hash) (string, error) {
	if size, err := repo.Storer.EncodedObjectSize(hash); err != nil {
		return "", err
	} else if size > maxWikiPageBytes {
		return "This version is too large to show.", nil
	}
	blob, err := repo.BlobObject(hash)
	if err != nil {
		return "", err
	}
	return readBlobString(blob)
}

func readBlobString(blob *object.Blob) (string, error) {
	r, err := blob.Reader()
	if err != nil {
		return "", err
	}
	defer func() { _ = r.Close() }()
	b, err := io.ReadAll(r)
	return string(b), err
}
