package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func sortDirection(desc bool) string {
	if desc {
		return "DESC"
	}
	return "ASC"
}

func adminRepoOrder(f model.AdminRepoFilter) string {
	key, desc := f.Sort, f.Desc
	if key == "" {
		key, desc = model.AdminRepoSort[0].Key, model.AdminRepoSort[0].DescFirst
	}
	dir := sortDirection(desc)
	switch key {
	case "name":
		return `lower(r.owner_name) ` + dir + `, lower(r.name) ` + dir + `, r.id ` + dir
	case "size":
		return `r.size_bytes ` + dir + ` NULLS LAST, r.id ` + dir
	case "created":
		return `r.created_at ` + dir + `, r.id ` + dir
	}
	return `r.updated_at ` + dir + `, r.id ` + dir
}

func (s *RepoStore) ListForAdmin(ctx context.Context, viewerID int64, f model.AdminRepoFilter, limit, offset int) ([]model.AdminRepoRow, error) {
	where, args := adminRepoWhere(f)
	args = append(args, viewerID, limit, offset)
	n := len(args)
	// The correlated subqueries run for the page's rows only, after the limit.
	rows, err := s.db.QueryContext(ctx,
		`SELECT r.id, r.owner_name, r.name, r.private, r.is_archived, r.size_bytes, r.created_at, r.updated_at, r.deleted_at,
		        COALESCE((SELECT u.username FROM users u WHERE u.id = r.deleted_by), ''),
		        COALESCE((SELECT SUM(b.size) FROM lfs_objects o JOIN lfs_blobs b ON b.oid = o.oid WHERE o.repo_id = r.id), 0)::bigint,
		        COALESCE(r.owner_id = `+fmt.Sprintf("$%d", n-2)+`, false) OR EXISTS (
		            SELECT 1 FROM org_members m WHERE m.org_id = r.org_id AND m.user_id = `+fmt.Sprintf("$%d", n-2)+` AND m.role = 'owner'),
		        COALESCE((SELECT u.username FROM repo_transfers t JOIN users u ON u.id = t.recipient_id
		                   WHERE t.repo_id = r.id AND t.expires_at > NOW()), '')
		   FROM repositories r WHERE `+where+`
		  ORDER BY `+adminRepoOrder(f)+fmt.Sprintf(` LIMIT $%d OFFSET $%d`, n-1, n), args...)
	if err != nil {
		return nil, fmt.Errorf("repo list for admin: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []model.AdminRepoRow
	for rows.Next() {
		var r model.AdminRepoRow
		var size sql.NullInt64
		var deletedAt sql.NullTime
		if err := rows.Scan(&r.ID, &r.OwnerName, &r.Name, &r.Private, &r.Archived, &size, &r.CreatedAt, &r.UpdatedAt, &deletedAt,
			&r.DeletedBy, &r.LFSBytes, &r.Owned, &r.OfferedTo); err != nil {
			return nil, fmt.Errorf("repo list for admin scan: %w", err)
		}
		if size.Valid {
			r.SizeBytes = &size.Int64
		}
		if deletedAt.Valid {
			r.DeletedAt = &deletedAt.Time
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *RepoStore) CountForAdmin(ctx context.Context, f model.AdminRepoFilter) (int, error) {
	where, args := adminRepoWhere(f)
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM repositories r WHERE `+where, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("repo count for admin: %w", err)
	}
	return n, nil
}

func adminRepoWhere(f model.AdminRepoFilter) (string, []any) {
	var args []any
	where := []string{`r.deleted_at IS NULL`}
	switch f.State {
	case model.AdminRepoStateActive:
		where = append(where, `NOT r.is_archived`)
	case model.AdminRepoStateArchived:
		where = append(where, `r.is_archived`)
	case model.AdminRepoStateDeleted:
		where[0] = `r.deleted_at IS NOT NULL`
	}
	switch f.Visibility {
	case model.AdminRepoPublic:
		where = append(where, `NOT r.private`)
	case model.AdminRepoPrivate:
		where = append(where, `r.private`)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		args = append(args, "%"+escapeLike(strings.ToLower(q))+"%")
		where = append(where, `lower(r.owner_name || '/' || r.name) LIKE $1`)
	}
	return strings.Join(where, " AND "), args
}
