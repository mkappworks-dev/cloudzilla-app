package service

import (
	"context"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type AdminPage[T any] struct {
	Rows  []T
	Total int
	Page  int
}

// An action can empty the last page, so a page past the end answers with the last one.
func adminPage[T any](page, perPage int, count func() (int, error), list func(limit, offset int) ([]T, error)) (AdminPage[T], error) {
	total, err := count()
	if err != nil {
		return AdminPage[T]{}, err
	}
	page = max(1, min(page, (total+perPage-1)/perPage))
	rows, err := list(perPage, (page-1)*perPage)
	return AdminPage[T]{Rows: rows, Total: total, Page: page}, err
}

// ListForAdmin needs no admin mode: the caller has checked for a superadmin, and a row holds nothing from inside the
// repository.
func (s *RepoService) ListForAdmin(ctx context.Context, viewerID int64, f model.AdminRepoFilter, page, perPage int) (AdminPage[model.AdminRepoRow], error) {
	return adminPage(page, perPage,
		func() (int, error) { return s.repos.CountForAdmin(ctx, f) },
		func(limit, offset int) ([]model.AdminRepoRow, error) {
			return s.repos.ListForAdmin(ctx, viewerID, f, limit, offset)
		})
}

// ListForAdmin needs no admin mode, as for repositories.
func (s *OrgService) ListForAdmin(ctx context.Context, viewerID int64, f model.AdminOrgFilter, page, perPage int) (AdminPage[model.AdminOrgRow], error) {
	return adminPage(page, perPage,
		func() (int, error) { return s.orgs.CountForAdmin(ctx, f) },
		func(limit, offset int) ([]model.AdminOrgRow, error) {
			return s.orgs.ListForAdmin(ctx, viewerID, f, limit, offset)
		})
}
