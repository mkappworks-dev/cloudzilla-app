package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

var (
	ErrSCIMGroupExists   = errors.New("a group with that displayName or externalId exists")
	ErrSCIMMemberUnknown = errors.New("a member isn't a provisioned account")
)

const scimGroupColumns = `g.id, g.uuid, g.source, g.name, g.external_id, g.created_at, g.updated_at,
	(SELECT COUNT(*) FROM idp_group_members gm WHERE gm.group_id = g.id)`

const scimGroupFrom = ` FROM idp_groups g `

func scanIDPGroup(row rowScanner) (*model.IDPGroup, error) {
	g := &model.IDPGroup{}
	return g, row.Scan(&g.ID, &g.UUID, &g.Source, &g.Name, &g.ExternalID, &g.CreatedAt, &g.UpdatedAt, &g.Members)
}

func (s *GroupSyncStore) GetSCIMGroup(ctx context.Context, uuid string) (*model.IDPGroup, error) {
	g, err := scanIDPGroup(s.db.QueryRowContext(ctx, `SELECT `+scimGroupColumns+scimGroupFrom+`WHERE g.source = 'scim' AND g.uuid::text = lower($1)`, uuid))
	if err != nil {
		return nil, fmt.Errorf("scim group get: %w", err)
	}
	return g, nil
}

var scimGroupFilters = map[string]string{
	model.SCIMFieldID:          `g.uuid::text = lower(%s)`,
	model.SCIMFieldExternalID:  `g.external_id = %s`,
	model.SCIMFieldDisplayName: `lower(g.name) = lower(%s)`,
	model.SCIMFieldMember: `EXISTS (SELECT 1 FROM idp_group_members gm JOIN scim_users su ON su.user_id = gm.user_id
		WHERE gm.group_id = g.id AND su.id::text = lower(%s))`,
}

func (s *GroupSyncStore) ListSCIMGroups(ctx context.Context, q model.SCIMQuery) ([]model.IDPGroup, int, error) {
	where, args := scimWhere(scimGroupFilters, q.Terms)
	where += ` AND g.source = 'scim'`
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*)`+scimGroupFrom+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("scim group list count: %w", err)
	}
	if q.Limit == 0 || total == 0 {
		return nil, total, nil
	}
	n := len(args)
	rows, err := s.db.QueryContext(ctx, `SELECT `+scimGroupColumns+scimGroupFrom+where+
		fmt.Sprintf(` ORDER BY g.id LIMIT $%d OFFSET $%d`, n+1, n+2), append(args, q.Limit, q.Offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("scim group list: %w", err)
	}
	defer rows.Close()
	var out []model.IDPGroup
	for rows.Next() {
		g, err := scanIDPGroup(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scim group list: %w", err)
		}
		out = append(out, *g)
	}
	return out, total, rows.Err()
}

func (s *GroupSyncStore) SCIMGroupMembers(ctx context.Context, groupIDs []int64) (map[int64][]model.SCIMGroupMember, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT gm.group_id, su.id, su.idp_username FROM idp_group_members gm JOIN scim_users su ON su.user_id = gm.user_id
		  WHERE gm.group_id = ANY($1::bigint[]) ORDER BY gm.group_id, su.created_at, su.id`, groupIDs)
	if err != nil {
		return nil, fmt.Errorf("scim group members: %w", err)
	}
	defer rows.Close()
	out := map[int64][]model.SCIMGroupMember{}
	for rows.Next() {
		var group int64
		var m model.SCIMGroupMember
		if err := rows.Scan(&group, &m.ID, &m.UserName); err != nil {
			return nil, fmt.Errorf("scim group members: %w", err)
		}
		out[group] = append(out[group], m)
	}
	return out, rows.Err()
}

func (s *GroupSyncStore) CreateSCIMGroup(ctx context.Context, c model.SCIMGroupChange) (string, error) {
	var uuid string
	err := s.inTx(ctx, "scim group create", func(tx *sql.Tx) error {
		var id int64
		err := tx.QueryRowContext(ctx,
			`INSERT INTO idp_groups (source, name, external_id) VALUES ('scim', $1, COALESCE($2, '')) RETURNING id, uuid`, c.Name, c.ExternalID,
		).Scan(&id, &uuid)
		if isUniqueViolation(err) {
			return ErrSCIMGroupExists
		}
		if err != nil {
			return fmt.Errorf("scim group create: %w", err)
		}
		return changeGroupMembers(ctx, tx, id, c.Members)
	})
	return uuid, err
}

// UpdateSCIMGroup also reconciles everyone in the group's targets, while SCIM is the source of groups.
func (s *GroupSyncStore) UpdateSCIMGroup(ctx context.Context, uuid string, c model.SCIMGroupChange) ([]model.MembershipChange, error) {
	return s.changeSCIMGroup(ctx, "scim group update", uuid, func(tx *sql.Tx, id int64) error {
		if _, err := tx.ExecContext(ctx,
			`UPDATE idp_groups SET name = COALESCE($2, name), external_id = COALESCE($3, external_id), updated_at = NOW() WHERE id = $1`,
			id, c.Name, c.ExternalID); isUniqueViolation(err) {
			return ErrSCIMGroupExists
		} else if err != nil {
			return fmt.Errorf("scim group update: %w", err)
		}
		return changeGroupMembers(ctx, tx, id, c.Members)
	})
}

func (s *GroupSyncStore) DeleteSCIMGroup(ctx context.Context, uuid string) ([]model.MembershipChange, error) {
	return s.changeSCIMGroup(ctx, "scim group delete", uuid, func(tx *sql.Tx, id int64) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM idp_groups WHERE id = $1`, id); err != nil {
			return fmt.Errorf("scim group delete: %w", err)
		}
		return nil
	})
}

func (s *GroupSyncStore) changeSCIMGroup(ctx context.Context, op, uuid string, change func(*sql.Tx, int64) error) ([]model.MembershipChange, error) {
	var changes []model.MembershipChange
	err := s.inTx(ctx, op, func(tx *sql.Tx) error {
		source, err := groupSource(ctx, tx)
		if err != nil {
			return err
		}
		var id int64
		if err := tx.QueryRowContext(ctx,
			`SELECT id FROM idp_groups WHERE source = 'scim' AND uuid::text = lower($1) FOR UPDATE`, uuid).Scan(&id); err != nil {
			return fmt.Errorf("%s: %w", op, err)
		}
		scope, err := groupScope(ctx, tx, id)
		if err != nil {
			return err
		}
		// Before the change: deleting the group deletes its mappings, which a deletion of the organization locks after it.
		if err := lockOrgs(ctx, tx, scope.orgs); err != nil {
			return err
		}
		if err := change(tx, id); err != nil || source != model.GroupSourceSCIM {
			return err
		}
		changes, err = reconcile(ctx, tx, source, scope)
		return err
	})
	return changes, err
}

// groupScope is everyone in the targets of a group that is locked.
func groupScope(ctx context.Context, tx *sql.Tx, groupID int64) (syncScope, error) {
	var scope syncScope
	rows, err := tx.QueryContext(ctx, `SELECT org_id, team_id FROM group_mappings WHERE group_id = $1`, groupID)
	if err != nil {
		return scope, fmt.Errorf("group sync targets: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var org int64
		var team *int64
		if err := rows.Scan(&org, &team); err != nil {
			return scope, fmt.Errorf("group sync targets: %w", err)
		}
		scope.add(org, team)
	}
	return scope, rows.Err()
}

func changeGroupMembers(ctx context.Context, tx *sql.Tx, groupID int64, ops []model.SCIMMemberOp) error {
	exec := func(query string, args ...any) error {
		if _, err := tx.ExecContext(ctx, query, append([]any{groupID}, args...)...); err != nil {
			return fmt.Errorf("scim group change members: %w", err)
		}
		return nil
	}
	for _, op := range ops {
		if op.Op == model.SCIMMembersRemove {
			err := exec(`DELETE FROM idp_group_members WHERE group_id = $1
			     AND ($2 OR user_id IN (SELECT user_id FROM scim_users WHERE id = ANY($3::text[]::uuid[])))`, op.All, op.IDs)
			if err != nil {
				return err
			}
			continue
		}
		people, err := queryIDs(ctx, tx, `SELECT user_id FROM scim_users WHERE id = ANY($1::text[]::uuid[]) ORDER BY user_id`, op.IDs)
		if err != nil {
			return err
		}
		if len(people) != len(op.IDs) {
			return ErrSCIMMemberUnknown
		}
		if op.Op == model.SCIMMembersReplace {
			if err := exec(`DELETE FROM idp_group_members WHERE group_id = $1 AND NOT user_id = ANY($2::bigint[])`, people); err != nil {
				return err
			}
		}
		if err := exec(`INSERT INTO idp_group_members (group_id, user_id) SELECT $1, unnest($2::bigint[]) ON CONFLICT DO NOTHING`, people); err != nil {
			return err
		}
	}
	return nil
}
