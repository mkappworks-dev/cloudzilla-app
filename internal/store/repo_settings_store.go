package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"

	"github.com/jackc/pgx/v5/pgconn"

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
	TagRules     []*model.TagProtection
	PushRules    *model.PushRules
	Environments []model.CIEnvironment

	Contributions RepoContributionSettings
}

type RepoContributionSettings struct {
	Levels   model.ContributionLevels
	Approved []model.BranchAllowance
	Banned   []int64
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
		`SELECT allow_issues, allow_discussions, allow_projects, allow_wiki, allow_code_navigation FROM repositories WHERE id = $1`, repoID,
	).Scan(&f.Issues, &f.Discussions, &f.Projects, &f.Wiki, &f.CodeNavigation)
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
	if out.TagRules, err = listTagProtections(ctx, q, repoID); err != nil {
		return nil, err
	}
	if out.PushRules, err = getPushRules(ctx, q, repoID); err != nil {
		return nil, err
	}
	if out.Environments, err = listEnvironments(ctx, q, repoID); err != nil {
		return nil, err
	}
	if out.Contributions, err = loadContributionSettings(ctx, q, repoID); err != nil {
		return nil, err
	}
	return &out, nil
}

func loadContributionSettings(ctx context.Context, q querier, repoID int64) (RepoContributionSettings, error) {
	var (
		out RepoContributionSettings
		err error
	)
	if out.Levels, err = getContributionLevels(ctx, q, repoID); err != nil {
		return out, err
	}
	approved, err := listApprovedContributors(ctx, q, repoID)
	if err != nil {
		return out, err
	}
	for _, c := range approved {
		out.Approved = append(out.Approved, c.BranchAllowance)
	}
	bans, err := listRepoBans(ctx, q, repoID)
	if err != nil {
		return out, err
	}
	for _, b := range bans {
		out.Banned = append(out.Banned, b.UserID)
	}
	return out, nil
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

	NewTagRules     []*model.TagProtection
	ChangedTagRules []*model.TagProtection
	RemovedTagRules []*model.TagProtection

	PushRules *model.PushRules

	NewEnvironments     []model.CIEnvironment
	ChangedEnvironments []model.CIEnvironment
	RemovedEnvironments []model.CIEnvironment

	ContributionLevels *model.ContributionLevels
	NewApproved        []model.BranchAllowance
	RemovedApproved    []model.BranchAllowance
	ApprovedBy         int64
}

var ErrRepoSettingsChanged = errors.New("repository settings changed")

func (s *RepoSettingsStore) Apply(ctx context.Context, repoID int64, planned *RepoSettings, c RepoSettingsChanges) error {
	err := s.apply(ctx, repoID, planned, c)
	if errors.Is(err, ErrTagPatternTaken) {
		return fmt.Errorf("%w: %w", ErrRepoSettingsChanged, err)
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "40001", "40P01", "23503", "23505":
			return fmt.Errorf("%w: %w", ErrRepoSettingsChanged, err)
		}
	}
	return err
}

func (s *RepoSettingsStore) apply(ctx context.Context, repoID int64, planned *RepoSettings, c RepoSettingsChanges) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return fmt.Errorf("repo settings apply: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	stored, err := loadRepoSettings(ctx, tx, repoID)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(stored, planned) {
		return ErrRepoSettingsChanged
	}
	if c.Features != nil {
		if err := updateFeatureToggles(ctx, tx, repoID, *c.Features); err != nil {
			return err
		}
	}
	if c.PullRequests != nil {
		if err := updatePullSettings(ctx, tx, repoID, *c.PullRequests); err != nil {
			return err
		}
	}
	if err := applyLabels(ctx, tx, repoID, c); err != nil {
		return err
	}
	if err := applyBranchRules(ctx, tx, repoID, c); err != nil {
		return err
	}
	if err := applyTagRules(ctx, tx, repoID, c); err != nil {
		return err
	}
	if c.PushRules != nil {
		if err := savePushRules(ctx, tx, c.PushRules); err != nil {
			return err
		}
	}
	if err := applyEnvironments(ctx, tx, c); err != nil {
		return err
	}
	if err := applyContributions(ctx, tx, repoID, c); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("repo settings apply: %w", err)
	}
	return nil
}

func applyContributions(ctx context.Context, q querier, repoID int64, c RepoSettingsChanges) error {
	if c.ContributionLevels != nil {
		if err := saveContributionLevels(ctx, q, repoID, *c.ContributionLevels); err != nil {
			return err
		}
	}
	for _, a := range c.RemovedApproved {
		if _, err := q.ExecContext(ctx,
			`DELETE FROM repo_approved_contributors WHERE repo_id = $1 AND (user_id = $2 OR team_id = $3)`, repoID, a.UserID, a.TeamID); err != nil {
			return fmt.Errorf("approved contributor remove: %w", err)
		}
	}
	for _, a := range c.NewApproved {
		added, err := addApprovedContributor(ctx, q, repoID, a, c.ApprovedBy)
		if err != nil {
			return err
		}
		if !added {
			return ErrRepoSettingsChanged
		}
	}
	return nil
}

func applyLabels(ctx context.Context, q querier, repoID int64, c RepoSettingsChanges) error {
	for _, l := range c.RemovedLabels {
		if err := deleteLabel(ctx, q, l.ID, repoID); err != nil {
			return fmt.Errorf("label delete: %w", err)
		}
	}
	for _, l := range c.ChangedLabels {
		if err := updateLabel(ctx, q, &l); err != nil {
			return err
		}
	}
	for _, l := range c.NewLabels {
		if err := createLabel(ctx, q, &l); err != nil {
			return err
		}
	}
	return nil
}

func applyBranchRules(ctx context.Context, q querier, repoID int64, c RepoSettingsChanges) error {
	for _, r := range c.RemovedBranchRules {
		if err := deleteBranchProtection(ctx, q, r.ID, repoID); err != nil {
			return fmt.Errorf("branch protection delete: %w", err)
		}
	}
	for _, r := range c.ChangedBranchRules {
		if err := updateBranchProtection(ctx, q, r); err != nil {
			return err
		}
		if err := replaceBothAllowances(ctx, q, r); err != nil {
			return err
		}
	}
	for _, r := range c.NewBranchRules {
		if err := createBranchProtection(ctx, q, r); err != nil {
			return err
		}
	}
	return nil
}

func applyTagRules(ctx context.Context, q querier, repoID int64, c RepoSettingsChanges) error {
	for _, r := range c.RemovedTagRules {
		if err := deleteTagProtection(ctx, q, r.ID, repoID); err != nil {
			return err
		}
	}
	for _, r := range c.ChangedTagRules {
		if err := updateTagProtection(ctx, q, r); err != nil {
			return err
		}
	}
	for _, r := range c.NewTagRules {
		if err := createTagProtection(ctx, q, r); err != nil {
			return err
		}
	}
	return nil
}

func applyEnvironments(ctx context.Context, q querier, c RepoSettingsChanges) error {
	for _, e := range c.RemovedEnvironments {
		if err := deleteEnvironment(ctx, q, e.ID); err != nil {
			return err
		}
	}
	for _, e := range c.ChangedEnvironments {
		if err := updateEnvironmentRules(ctx, q, e.ID, e.CIEnvironmentRules); err != nil {
			return err
		}
	}
	for _, e := range c.NewEnvironments {
		ok, err := createEnvironment(ctx, q, &e)
		if err != nil {
			return err
		}
		if !ok {
			return ErrRepoSettingsChanged
		}
		if err := updateEnvironmentRules(ctx, q, e.ID, e.CIEnvironmentRules); err != nil {
			return err
		}
	}
	return nil
}
