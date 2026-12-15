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
	"github.com/go-git/go-git/v5/plumbing/object"
)

// WikiRevision is one commit that changed a page's file.
type WikiRevision struct {
	SHA         string
	Message     string
	AuthorName  string
	AuthorEmail string
	AuthorTime  time.Time
	// Slug is the page's name in this revision; before a rename it is the old name.
	Slug string
	// RenamedFrom is set on the revision that renamed the page.
	RenamedFrom string

	blob     plumbing.Hash
	prevBlob plumbing.Hash
}

// WikiRevisionList is one page of a wiki page's revisions, newest first.
type WikiRevisionList struct {
	Revisions  []WikiRevision
	Total      int
	Page       int
	TotalPages int
}

// WikiRevisionsPerPage is the page size of a wiki page's history.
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

func wikiRootEntries(c *object.Commit) (map[string]plumbing.Hash, error) {
	tree, err := c.Tree()
	if err != nil {
		return nil, err
	}
	entries := make(map[string]plumbing.Hash, len(tree.Entries))
	for _, e := range tree.Entries {
		entries[e.Name] = e.Hash
	}
	return entries, nil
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

// walkWikiHistory visits each commit from HEAD with its root entries and its
// parent's (nil for the root commit) until visit returns false. Each commit and
// tree is read once and no blob is read. Only the web editor writes the wiki, one
// parent per commit, so following the first parent walks the whole history.
func walkWikiHistory(repo *gogit.Repository, visit func(c *object.Commit, entries, parentEntries map[string]plumbing.Hash) bool) error {
	c, err := wikiHeadCommit(repo)
	if err != nil || c == nil {
		return err
	}
	entries, err := wikiRootEntries(c)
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
			if parentEntries, err = wikiRootEntries(parent); err != nil {
				return err
			}
		}
		if !visit(c, entries, parentEntries) || parent == nil {
			return nil
		}
		c, entries = parent, parentEntries
	}
}

// renamedFromSlug names the page a commit renamed to a file with blob: a page
// with that blob in the parent that the commit removed.
func renamedFromSlug(entries, parentEntries map[string]plumbing.Hash, blob plumbing.Hash) string {
	var candidates []string
	for name, h := range parentEntries {
		if h != blob || !strings.HasSuffix(name, ".md") {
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
	return strings.TrimSuffix(candidates[0], ".md")
}

// wikiPageHistory returns every revision of slug, newest first, following
// renames back to the page's creation. A page missing at HEAD has none.
func wikiPageHistory(repo *gogit.Repository, slug string) ([]WikiRevision, error) {
	var revs []WikiRevision
	current := slug
	err := walkWikiHistory(repo, func(c *object.Commit, entries, parentEntries map[string]plumbing.Hash) bool {
		h, ok := entries[current+".md"]
		if !ok {
			return false
		}
		ph, inParent := parentEntries[current+".md"]
		if inParent && ph == h {
			return true
		}
		rev := newWikiRevision(c, current)
		rev.blob = h
		if inParent {
			rev.prevBlob = ph
			revs = append(revs, rev)
			return true
		}
		if old := renamedFromSlug(entries, parentEntries, h); old != "" {
			rev.RenamedFrom = old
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

// WikiPageRevisions returns one page of a wiki page's revisions, newest first;
// a page past the end is clamped to the last one. A missing page or wiki has none.
func (s *CodeService) WikiPageRevisions(ctx context.Context, owner, repoName, slug string, page, perPage int) (WikiRevisionList, error) {
	list := WikiRevisionList{Page: 1, TotalPages: 1}
	repo, err := s.openWikiHistory(ctx, owner, repoName)
	if err != nil || repo == nil {
		return list, err
	}
	revs, err := wikiPageHistory(repo, slug)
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

// WikiPageLastEdits maps each slug that exists at HEAD to its newest revision,
// from a single walk that stops once every slug has one.
func (s *CodeService) WikiPageLastEdits(ctx context.Context, owner, repoName string, slugs []string) (map[string]WikiRevision, error) {
	repo, err := s.openWikiHistory(ctx, owner, repoName)
	if err != nil || repo == nil {
		return map[string]WikiRevision{}, err
	}
	return wikiPageLastEdits(repo, slugs)
}

func wikiPageLastEdits(repo *gogit.Repository, slugs []string) (map[string]WikiRevision, error) {
	out := make(map[string]WikiRevision, len(slugs))
	if len(slugs) == 0 {
		return out, nil
	}
	pending := make(map[string]bool, len(slugs))
	for _, slug := range slugs {
		pending[slug] = true
	}
	err := walkWikiHistory(repo, func(c *object.Commit, entries, parentEntries map[string]plumbing.Hash) bool {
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

// ErrWikiRevisionNotFound is returned when a SHA names no revision of the page.
var ErrWikiRevisionNotFound = errors.New("wiki: revision not found")

var wikiRevisionSHA = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

// WikiRevisionDetail is one revision of a page: its changes against the page's
// previous revision and the page's Markdown as it was.
type WikiRevisionDetail struct {
	Revision WikiRevision
	// Number counts from 1 for the page's first revision.
	Number int
	Total  int
	// Previous is nil for the page's first revision, whose diff adds the whole file.
	Previous *WikiRevision
	Diff     FileDiff
	Content  string
}

// WikiPageRevision finds the revision of slug whose SHA starts with sha (7 to 40
// hex characters); a SHA that names a commit of another page is not found.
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
	revs, err := wikiPageHistory(repo, slug)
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
