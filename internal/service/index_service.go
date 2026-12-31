package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// The DEL control character (0x7f) is present in ELF and other binary formats.
func isBinaryContent(data []byte) bool {
	for _, b := range data {
		if b == 0 || b == 0x7f {
			return true
		}
	}
	return false
}

// maxIndexedFiles keeps a run within its time limit. Files past it stay as an earlier run left them.
const maxIndexedFiles = 200_000

type IndexService struct {
	codeSearch *store.CodeSearchStore
	code       *CodeService
	turns      sync.Map // repo ID -> *indexTurn
	maxFiles   int
}

type indexTurn struct {
	busy    chan struct{}
	waiting atomic.Bool
}

func NewIndexService(codeSearch *store.CodeSearchStore, code *CodeService) *IndexService {
	return &IndexService{codeSearch: codeSearch, code: code, maxFiles: maxIndexedFiles}
}

// IndexRepo makes the index hold the files of the default branch and nothing else. Runs of one repository take turns, or a
// slow one would put back what a later one removed. With one already waiting it returns at once: that one reads the newest
// commit.
func (s *IndexService) IndexRepo(ctx context.Context, repo *model.Repository) error {
	v, _ := s.turns.LoadOrStore(repo.ID, &indexTurn{busy: make(chan struct{}, 1)})
	turn := v.(*indexTurn)
	if !turn.waiting.CompareAndSwap(false, true) {
		return nil
	}
	select {
	case turn.busy <- struct{}{}:
		turn.waiting.Store(false)
	case <-ctx.Done():
		turn.waiting.Store(false)
		return ctx.Err()
	}
	defer func() { <-turn.busy }()
	return s.indexRepo(ctx, repo)
}

func (s *IndexService) indexRepo(ctx context.Context, repo *model.Repository) error {
	branch, private, started, err := s.codeSearch.DefaultBranch(ctx, repo.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	gitRepo, err := s.code.openRepo(ctx, repo.OwnerName, repo.Name)
	if err != nil {
		return fmt.Errorf("index repo open: %w", err)
	}
	// Builds between v0.13.0 and v0.14.0 could make a private branch the default one.
	if private {
		return s.codeSearch.DeleteByRepo(ctx, repo.ID)
	}
	ref, err := gitRepo.Reference(plumbing.NewBranchReferenceName(branch), true)
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return s.codeSearch.DeleteByRepo(ctx, repo.ID)
	}
	if err != nil {
		return fmt.Errorf("index repo ref: %w", err)
	}
	commit, err := gitRepo.CommitObject(ref.Hash())
	if err != nil {
		return fmt.Errorf("index repo commit: %w", err)
	}
	if err := s.codeSearch.DeleteOtherRefs(ctx, repo.ID, branch); err != nil {
		return err
	}
	// Before the walk, which a limit can end early.
	if err := s.dropMissing(ctx, repo.ID, commit); err != nil {
		return err
	}
	tree, err := commit.Tree()
	if err != nil {
		return fmt.Errorf("index repo tree: %w", err)
	}
	whole, err := walkFiles(ctx, tree, s.maxFiles, func(f *object.File) error {
		isBin, err := f.IsBinary()
		if err != nil || isBin {
			return nil
		}
		contents, err := f.Contents()
		if err != nil || isBinaryContent([]byte(contents)) {
			return nil
		}
		err = s.codeSearch.Index(ctx, repo.ID, branch, f.Name, contents)
		if errors.Is(err, store.ErrNotIndexable) {
			slog.Warn("index: file skipped", "repo_id", repo.ID, "error", err)
			return nil
		}
		return err
	})
	if err != nil {
		return err
	}
	if !whole {
		slog.Warn("index: too many files; the rest stay as they were", "repo_id", repo.ID, "limit", s.maxFiles)
		return nil
	}
	// Files that are still there but can't be indexed any more, such as one that became binary.
	return s.codeSearch.DeleteOlder(ctx, repo.ID, started)
}

// walkFiles reports whether it reached every file.
func walkFiles(ctx context.Context, tree *object.Tree, limit int, visit func(*object.File) error) (whole bool, err error) {
	files := tree.Files()
	defer files.Close()
	for n := 0; ; n++ {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		f, err := files.Next()
		if errors.Is(err, io.EOF) {
			return true, nil
		}
		if err != nil {
			return false, fmt.Errorf("walk files: %w", err)
		}
		if n == limit {
			return false, nil
		}
		if err := visit(f); err != nil {
			return false, err
		}
	}
}

func (s *IndexService) dropMissing(ctx context.Context, repoID int64, commit *object.Commit) error {
	const page = 1000
	for after := ""; ; {
		paths, err := s.codeSearch.Paths(ctx, repoID, after, page)
		if err != nil || len(paths) == 0 {
			return err
		}
		// A tree keeps every subtree it looked into, so each page starts with a new one.
		tree, err := commit.Tree()
		if err != nil {
			return fmt.Errorf("index repo tree: %w", err)
		}
		var gone []string
		for _, path := range paths {
			entry, err := tree.FindEntry(path)
			switch {
			case errors.Is(err, object.ErrEntryNotFound), errors.Is(err, object.ErrDirectoryNotFound), errors.Is(err, object.ErrFileNotFound),
				err == nil && !entry.Mode.IsFile():
				gone = append(gone, path)
			}
		}
		if err := s.codeSearch.DeletePaths(ctx, repoID, gone); err != nil {
			return err
		}
		after = paths[len(paths)-1]
	}
}

func (s *IndexService) Search(ctx context.Context, query string, viewer, repoID *int64, lang string, page, pageSize int) ([]model.CodeSearchResult, int, error) {
	return s.codeSearch.Search(ctx, query, viewer, repoID, lang, page, pageSize)
}

func (s *IndexService) DeleteRepo(ctx context.Context, repoID int64) error {
	return s.codeSearch.DeleteByRepo(ctx, repoID)
}
