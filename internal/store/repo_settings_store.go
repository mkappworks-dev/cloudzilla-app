package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type RepoSettingsStore struct{ db *sql.DB }

func NewRepoSettingsStore(db *sql.DB) *RepoSettingsStore { return &RepoSettingsStore{db: db} }

type RepoSettings struct {
	Features     model.FeatureSettings
	PullRequests model.PullSettings
	Labels       []model.Label
	BranchRules  []*model.BranchProtection
	Environments []model.CIEnvironment
}

func (s *RepoSettingsStore) Load(ctx context.Context, repoID int64) (*RepoSettings, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("repo settings load: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	return loadRepoSettings(ctx, tx, repoID)
}

func loadRepoSettings(ctx context.Context, q querier, repoID int64) (*RepoSettings, error) {
	var out RepoSettings
	f := &out.Features
	err := q.QueryRowContext(ctx,
		`SELECT allow_issues, allow_discussions, allow_projects, allow_wiki FROM repositories WHERE id = $1`, repoID,
	).Scan(&f.Issues, &f.Discussions, &f.Projects, &f.Wiki)
	if err != nil {
		return nil, fmt.Errorf("repo settings features: %w", err)
	}
	if out.PullRequests, err = getPullSettings(ctx, q, repoID); err != nil {
		return nil, err
	}
	if out.Labels, err = listLabels(ctx, q, repoID); err != nil {
		return nil, err
	}
	if out.BranchRules, err = listBranchProtections(ctx, q, repoID); err != nil {
		return nil, err
	}
	if out.Environments, err = listEnvironments(ctx, q, repoID); err != nil {
		return nil, err
	}
	return &out, nil
}

type RepoSettingsChanges struct {
	Features     *model.FeatureSettings
	PullRequests *model.PullSettings

	NewLabels     []model.Label
	ChangedLabels []model.Label
	RemovedLabels []model.Label

	NewBranchRules     []*model.BranchProtection
	ChangedBranchRules []*model.BranchProtection
	RemovedBranchRules []*model.BranchProtection

	NewEnvironments     []model.CIEnvironment
	ChangedEnvironments []model.CIEnvironment
	RemovedEnvironments []model.CIEnvironment
}
