package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type dbExec interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

type RepoAliasStore struct {
	db txConn
}

func NewRepoAliasStore(database *sql.DB) *RepoAliasStore {
	return &RepoAliasStore{db: txConn{database}}
}

func (s *RepoAliasStore) Resolve(ctx context.Context, ownerName, name string) (*model.Repository, error) {
	var repoID int64
	err := s.db.QueryRowContext(ctx,
		`SELECT a.repo_id
		   FROM repo_aliases a
		   JOIN repositories r ON r.id = a.repo_id AND r.deleted_at IS NULL
		  WHERE lower(a.owner_name) = lower($1) AND lower(a.name) = lower($2)
		    AND NOT EXISTS (SELECT 1 FROM user_aliases ua
		                     WHERE lower(ua.name) = lower(a.owner_name) AND ua.user_id = r.owner_id AND NOT ua.redirects)`,
		ownerName, name,
	).Scan(&repoID)
	if errors.Is(err, sql.ErrNoRows) {
		err = s.db.QueryRowContext(ctx,
			`SELECT r.id
			   FROM org_aliases oa
			   JOIN repositories r ON r.org_id = oa.org_id AND r.deleted_at IS NULL
			  WHERE lower(oa.name) = lower($1) AND lower(r.name) = lower($2)`,
			ownerName, name,
		).Scan(&repoID)
	}
	if errors.Is(err, sql.ErrNoRows) {
		// The repository may have been renamed since the user was, which left an alias under the user's newer name.
		err = s.db.QueryRowContext(ctx,
			`SELECT r.id
			   FROM user_aliases ua
			   JOIN users u ON u.id = ua.user_id
			   JOIN repositories r ON r.owner_id = u.id AND r.deleted_at IS NULL
			   LEFT JOIN repo_aliases a ON a.repo_id = r.id AND lower(a.owner_name) = lower(u.username) AND lower(a.name) = lower($2)
			  WHERE lower(ua.name) = lower($1) AND ua.redirects AND (lower(r.name) = lower($2) OR a.id IS NOT NULL)
			    AND NOT (u.username = $1 AND r.name = $2)
			  ORDER BY a.id NULLS FIRST LIMIT 1`,
			ownerName, name,
		).Scan(&repoID)
	}
	if err != nil {
		return nil, fmt.Errorf("repo alias resolve: %w", err)
	}
	return NewRepoStore(s.db.DB).GetByID(ctx, repoID)
}

func (s *RepoAliasStore) Add(ctx context.Context, repoID int64, ownerName, name string) error {
	return AddRepoAlias(ctx, s.db, repoID, ownerName, name)
}

func AddRepoAlias(ctx context.Context, x dbExec, repoID int64, ownerName, name string) error {
	_, err := x.ExecContext(ctx,
		`INSERT INTO repo_aliases (repo_id, owner_name, name) VALUES ($1, $2, $3)
		 ON CONFLICT (lower(owner_name), lower(name))
		 DO UPDATE SET repo_id = EXCLUDED.repo_id, owner_name = EXCLUDED.owner_name, name = EXCLUDED.name, created_at = NOW()`,
		repoID, ownerName, name,
	)
	if err != nil {
		return fmt.Errorf("repo alias add: %w", err)
	}
	return nil
}

func (s *RepoAliasStore) Drop(ctx context.Context, ownerName, name string) error {
	return DropRepoAlias(ctx, s.db, ownerName, name)
}

func DropRepoAlias(ctx context.Context, x dbExec, ownerName, name string) error {
	_, err := x.ExecContext(ctx,
		`DELETE FROM repo_aliases WHERE lower(owner_name) = lower($1) AND lower(name) = lower($2)`,
		ownerName, name,
	)
	if err != nil {
		return fmt.Errorf("repo alias drop: %w", err)
	}
	return nil
}

func (s *RepoAliasStore) DropByRepo(ctx context.Context, repoID int64) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM repo_aliases WHERE repo_id = $1`, repoID); err != nil {
		return fmt.Errorf("repo alias drop by repo: %w", err)
	}
	return nil
}
