package service

import (
	"context"
	"fmt"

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

type IndexService struct {
	codeSearch *store.CodeSearchStore
	code       *CodeService
}

func NewIndexService(codeSearch *store.CodeSearchStore, code *CodeService) *IndexService {
	return &IndexService{codeSearch: codeSearch, code: code}
}

func (s *IndexService) IndexRepo(ctx context.Context, repo *model.Repository) error {
	gitRepo, err := s.code.openRepo(ctx, repo.OwnerName, repo.Name)
	if err != nil {
		return fmt.Errorf("index repo open: %w", err)
	}

	commit, ref, err := resolveRef(gitRepo, repo.DefaultBranch)
	if err != nil {
		// Empty repo — nothing to index.
		return nil
	}

	tree, err := commit.Tree()
	if err != nil {
		return fmt.Errorf("index repo tree: %w", err)
	}

	return tree.Files().ForEach(func(f *object.File) error {
		isBin, err := f.IsBinary()
		if err != nil || isBin {
			return nil
		}
		contents, err := f.Contents()
		if err != nil {
			return nil // skip unreadable files
		}
		if isBinaryContent([]byte(contents)) {
			return nil
		}
		return s.codeSearch.Index(ctx, repo.ID, ref, f.Name, contents)
	})
}

func (s *IndexService) Search(ctx context.Context, query string, viewer, repoID *int64, lang string, page, pageSize int) ([]model.CodeSearchResult, int, error) {
	return s.codeSearch.Search(ctx, query, viewer, repoID, lang, page, pageSize)
}

func (s *IndexService) DeleteRepo(ctx context.Context, repoID int64) error {
	return s.codeSearch.DeleteByRepo(ctx, repoID)
}
