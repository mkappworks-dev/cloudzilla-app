package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

var ErrTagPatternTaken = errors.New("a tag rule with this pattern already exists")

type TagProtectionStore struct{ db *sql.DB }

func NewTagProtectionStore(db *sql.DB) *TagProtectionStore { return &TagProtectionStore{db: db} }

const tagProtectionColumns = `id, repo_id, pattern, restrict_creation, allow_workflows, allow_admin_bypass, created_at, updated_at`

func scanTagProtection(row rowScanner, tp *model.TagProtection) error {
	return row.Scan(&tp.ID, &tp.RepoID, &tp.Pattern, &tp.RestrictCreation, &tp.AllowWorkflows, &tp.AllowAdminBypass, &tp.CreatedAt, &tp.UpdatedAt)
}

func (s *TagProtectionStore) inTx(ctx context.Context, fn func(q querier) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("tag protection: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *TagProtectionStore) Create(ctx context.Context, tp *model.TagProtection) error {
	return s.inTx(ctx, func(q querier) error { return createTagProtection(ctx, q, tp) })
}

func createTagProtection(ctx context.Context, q querier, tp *model.TagProtection) error {
	err := q.QueryRowContext(ctx,
		`INSERT INTO tag_protections (repo_id, pattern, restrict_creation, allow_workflows, allow_admin_bypass)
		 VALUES ($1, $2, $3, $4, $5) RETURNING id, created_at, updated_at`,
		tp.RepoID, tp.Pattern, tp.RestrictCreation, tp.AllowWorkflows, tp.AllowAdminBypass,
	).Scan(&tp.ID, &tp.CreatedAt, &tp.UpdatedAt)
	if err != nil {
		return tagProtectionError("create", err)
	}
	return replaceTagAllowances(ctx, q, tp)
}

func (s *TagProtectionStore) Update(ctx context.Context, tp *model.TagProtection) error {
	return s.inTx(ctx, func(q querier) error { return updateTagProtection(ctx, q, tp) })
}

func updateTagProtection(ctx context.Context, q querier, tp *model.TagProtection) error {
	_, err := q.ExecContext(ctx,
		`UPDATE tag_protections SET pattern=$3, restrict_creation=$4, allow_workflows=$5, allow_admin_bypass=$6, updated_at=NOW()
		 WHERE id=$1 AND repo_id=$2`,
		tp.ID, tp.RepoID, tp.Pattern, tp.RestrictCreation, tp.AllowWorkflows, tp.AllowAdminBypass)
	if err != nil {
		return tagProtectionError("update", err)
	}
	return replaceTagAllowances(ctx, q, tp)
}

func tagProtectionError(verb string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrTagPatternTaken
	}
	return fmt.Errorf("tag protection %s: %w", verb, err)
}

func replaceTagAllowances(ctx context.Context, q querier, tp *model.TagProtection) error {
	for _, l := range []struct {
		kind model.AllowanceKind
		list []model.BranchAllowance
	}{{model.AllowanceTagCreate, tp.CreateAllowances}, {model.AllowanceTagMove, tp.MoveAllowances}} {
		if l.list == nil {
			continue
		}
		if _, err := q.ExecContext(ctx, `DELETE FROM tag_protection_allowances WHERE protection_id=$1 AND kind=$2`, tp.ID, string(l.kind)); err != nil {
			return fmt.Errorf("tag protection allowances clear: %w", err)
		}
		for _, a := range l.list {
			if _, err := q.ExecContext(ctx,
				`INSERT INTO tag_protection_allowances (protection_id, kind, user_id, team_id) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`,
				tp.ID, string(l.kind), a.UserID, a.TeamID); err != nil {
				return fmt.Errorf("tag protection allowance add: %w", err)
			}
		}
	}
	return nil
}

func (s *TagProtectionStore) Delete(ctx context.Context, id, repoID int64) error {
	return deleteTagProtection(ctx, s.db, id, repoID)
}

func deleteTagProtection(ctx context.Context, q querier, id, repoID int64) error {
	_, err := q.ExecContext(ctx, `DELETE FROM tag_protections WHERE id=$1 AND repo_id=$2`, id, repoID)
	return err
}

func (s *TagProtectionStore) ListByRepo(ctx context.Context, repoID int64) ([]*model.TagProtection, error) {
	return listTagProtections(ctx, s.db, repoID)
}

func listTagProtections(ctx context.Context, q querier, repoID int64) ([]*model.TagProtection, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+tagProtectionColumns+` FROM tag_protections WHERE repo_id = $1 ORDER BY created_at, id`, repoID)
	if err != nil {
		return nil, fmt.Errorf("tag protection list: %w", err)
	}
	defer rows.Close()
	rules := []*model.TagProtection{}
	for rows.Next() {
		tp := &model.TagProtection{}
		if err := scanTagProtection(rows, tp); err != nil {
			return nil, err
		}
		rules = append(rules, tp)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return rules, loadTagAllowances(ctx, q, rules)
}

func (s *TagProtectionStore) Get(ctx context.Context, id, repoID int64) (*model.TagProtection, error) {
	tp := &model.TagProtection{}
	err := scanTagProtection(s.db.QueryRowContext(ctx,
		`SELECT `+tagProtectionColumns+` FROM tag_protections WHERE id = $1 AND repo_id = $2`, id, repoID), tp)
	if err != nil {
		return nil, fmt.Errorf("tag protection get: %w", err)
	}
	return tp, loadTagAllowances(ctx, s.db, []*model.TagProtection{tp})
}

func loadTagAllowances(ctx context.Context, q querier, rules []*model.TagProtection) error {
	if len(rules) == 0 {
		return nil
	}
	byID := make(map[int64]*model.TagProtection, len(rules))
	placeholders := make([]string, len(rules))
	args := make([]any, len(rules))
	for i, r := range rules {
		r.CreateAllowances, r.MoveAllowances = []model.BranchAllowance{}, []model.BranchAllowance{}
		byID[r.ID] = r
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = r.ID
	}
	rows, err := q.QueryContext(ctx,
		`SELECT a.protection_id, a.kind, a.user_id, u.username, a.team_id, o.name, t.slug
		 FROM tag_protection_allowances a
		 LEFT JOIN users u ON u.id = a.user_id
		 LEFT JOIN teams t ON t.id = a.team_id
		 LEFT JOIN organizations o ON o.id = t.org_id
		 WHERE a.protection_id IN (`+strings.Join(placeholders, ",")+`)
		 ORDER BY a.id`, args...)
	if err != nil {
		return fmt.Errorf("tag protection allowances list: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var kind string
		a, err := scanAllowance(rows, &id, &kind)
		if err != nil {
			return err
		}
		r := byID[id]
		if kind == string(model.AllowanceTagCreate) {
			r.CreateAllowances = append(r.CreateAllowances, a)
		} else {
			r.MoveAllowances = append(r.MoveAllowances, a)
		}
	}
	return rows.Err()
}

// lead is scanned before the user_id, username, team_id, organization name and team slug columns.
func scanAllowance(row rowScanner, lead ...any) (model.BranchAllowance, error) {
	var (
		userID, teamID      sql.NullInt64
		username, org, slug sql.NullString
	)
	if err := row.Scan(append(lead, &userID, &username, &teamID, &org, &slug)...); err != nil {
		return model.BranchAllowance{}, err
	}
	if userID.Valid {
		return model.BranchAllowance{UserID: &userID.Int64, Name: username.String}, nil
	}
	return model.BranchAllowance{TeamID: &teamID.Int64, Team: true, Name: org.String + "/" + slug.String}, nil
}

func (s *TagProtectionStore) IsAllowed(ctx context.Context, protectionID int64, kind model.AllowanceKind, userID int64) (bool, error) {
	var ok bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS (
		   SELECT 1 FROM tag_protection_allowances a
		   WHERE a.protection_id = $1 AND a.kind = $2
		     AND (a.user_id = $3 OR a.team_id IN (SELECT team_id FROM team_members WHERE user_id = $3))
		 )`, protectionID, string(kind), userID).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("tag protection allowance check: %w", err)
	}
	return ok, nil
}

func MatchTagProtection(rules []*model.TagProtection, tag string) *model.TagProtection {
	for _, r := range rules {
		if ok, err := filepath.Match(r.Pattern, tag); err == nil && ok {
			return r
		}
	}
	return nil
}
