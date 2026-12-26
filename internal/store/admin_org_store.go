package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

const adminOrgOwnersShown = 3

func adminOrgOrder(f model.AdminOrgFilter) string {
	key, desc := f.Sort, f.Desc
	if key == "" {
		key, desc = model.AdminOrgSort[0].Key, model.AdminOrgSort[0].DescFirst
	}
	dir := sortDirection(desc)
	col := `o.created_at`
	switch key {
	case "name":
		col = `lower(o.name)`
	case "members":
		col = `COALESCE(m.members, 0)`
	case "repos":
		col = `COALESCE(r.live, 0)`
	case "size":
		col = `COALESCE(r.bytes, 0)`
	}
	return col + ` ` + dir + `, o.id ` + dir
}

func (s *OrgStore) ListForAdmin(ctx context.Context, viewerID int64, f model.AdminOrgFilter, limit, offset int) ([]model.AdminOrgRow, error) {
	where, args := adminOrgWhere(f)
	args = append(args, viewerID, limit, offset)
	n := len(args)
	rows, err := s.db.QueryContext(ctx,
		`SELECT o.id, o.name, o.display_name, o.created_at,
		        COALESCE(m.members, 0), COALESCE(m.owners, 0), COALESCE(m.active_owners, 0), COALESCE(m.owned, false),
		        COALESCE(r.live, 0), COALESCE(r.deleted, 0), COALESCE(r.bytes, 0)::bigint,
		        COALESCE((SELECT string_agg(first.username, ',' ORDER BY lower(first.username)) FROM (
		            SELECT u.username FROM org_members om JOIN users u ON u.id = om.user_id
		             WHERE om.org_id = o.id AND om.role = 'owner' ORDER BY lower(u.username) LIMIT `+fmt.Sprint(adminOrgOwnersShown)+`) first), '')
		   FROM organizations o
		   LEFT JOIN (
		        SELECT om.org_id, COUNT(*) AS members, COUNT(*) FILTER (WHERE om.role = 'owner') AS owners,
		               COUNT(*) FILTER (WHERE om.role = 'owner' AND u.suspended_at IS NULL) AS active_owners,
		               bool_or(om.role = 'owner' AND om.user_id = `+fmt.Sprintf("$%d", n-2)+`) AS owned
		          FROM org_members om JOIN users u ON u.id = om.user_id GROUP BY om.org_id) m ON m.org_id = o.id
		   LEFT JOIN (
		        SELECT org_id, COUNT(*) FILTER (WHERE deleted_at IS NULL) AS live, COUNT(*) FILTER (WHERE deleted_at IS NOT NULL) AS deleted,
		               SUM(size_bytes) FILTER (WHERE deleted_at IS NULL) AS bytes
		          FROM repositories WHERE org_id IS NOT NULL GROUP BY org_id) r ON r.org_id = o.id
		  WHERE `+where+` ORDER BY `+adminOrgOrder(f)+fmt.Sprintf(` LIMIT $%d OFFSET $%d`, n-1, n), args...)
	if err != nil {
		return nil, fmt.Errorf("org list for admin: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []model.AdminOrgRow
	for rows.Next() {
		var o model.AdminOrgRow
		var owners string
		if err := rows.Scan(&o.ID, &o.Name, &o.DisplayName, &o.CreatedAt, &o.Members, &o.OwnerCount, &o.ActiveOwners, &o.Owned,
			&o.Repos, &o.DeletedRepos, &o.SizeBytes, &owners); err != nil {
			return nil, fmt.Errorf("org list for admin scan: %w", err)
		}
		if owners != "" {
			o.Owners = strings.Split(owners, ",")
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *OrgStore) CountForAdmin(ctx context.Context, f model.AdminOrgFilter) (int, error) {
	where, args := adminOrgWhere(f)
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM organizations o WHERE `+where, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("org count for admin: %w", err)
	}
	return n, nil
}

func adminOrgWhere(f model.AdminOrgFilter) (string, []any) {
	where := []string{`true`}
	var args []any
	if q := strings.TrimSpace(f.Query); q != "" {
		args = append(args, "%"+escapeLike(strings.ToLower(q))+"%")
		where = append(where, `(lower(o.name) LIKE $1 OR lower(o.display_name) LIKE $1)`)
	}
	if f.Owners == model.AdminOrgOwnersNone {
		where = append(where, `NOT EXISTS (SELECT 1 FROM org_members om JOIN users u ON u.id = om.user_id
			WHERE om.org_id = o.id AND om.role = 'owner' AND u.suspended_at IS NULL)`)
	}
	return strings.Join(where, " AND "), args
}
