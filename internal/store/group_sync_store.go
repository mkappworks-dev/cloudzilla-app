package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

var (
	ErrSyncedMember  = errors.New("the membership comes from a group at the identity provider")
	ErrMappingExists = errors.New("the group already gives that membership")
	ErrMappingTarget = errors.New("no such organization or team")
	ErrGroupUnknown  = errors.New("no such group")
	ErrGroupSyncOff  = errors.New("group mapping is off")
)

type GroupSyncStore struct{ db *sql.DB }

func NewGroupSyncStore(db *sql.DB) *GroupSyncStore { return &GroupSyncStore{db: db} }

func (s *GroupSyncStore) inTx(ctx context.Context, op string, fn func(*sql.Tx) error) error {
	return inTx(ctx, s.db, op, fn)
}

func (s *GroupSyncStore) Settings(ctx context.Context) (model.GroupSyncSettings, error) {
	return groupSyncSettings(ctx, s.db, "")
}

func groupSyncSettings(ctx context.Context, db querier, lock string) (model.GroupSyncSettings, error) {
	out := model.GroupSyncSettings{Source: model.GroupSourceOff}
	err := db.QueryRowContext(ctx,
		`SELECT COALESCE(NULLIF(config->>$2, ''), 'off'), COALESCE(config->>$3, '') FROM sso_configs WHERE provider = $1 `+lock,
		model.SSOProviderGroups, model.GroupKeySource, model.GroupKeyAttribute).Scan(&out.Source, &out.Attribute)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, fmt.Errorf("group sync settings: %w", err)
	}
	return out, nil
}

// groupSource holds the setting until tx ends, so nothing syncs from the old source after a switch.
func groupSource(ctx context.Context, tx *sql.Tx) (string, error) {
	s, err := groupSyncSettings(ctx, tx, "FOR SHARE")
	return s.Source, err
}

// SaveSettings changes no membership: those already synced follow the new source once it reports.
func (s *GroupSyncStore) SaveSettings(ctx context.Context, set model.GroupSyncSettings) error {
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO sso_configs (provider, config, enabled, updated_at)
		 VALUES ($1, jsonb_build_object($2::text, $3::text, $4::text, $5::text), $3 <> 'off', NOW())
		 ON CONFLICT (provider) DO UPDATE SET config = EXCLUDED.config, enabled = EXCLUDED.enabled, updated_at = NOW()`,
		model.SSOProviderGroups, model.GroupKeySource, set.Source, model.GroupKeyAttribute, set.Attribute); err != nil {
		return fmt.Errorf("group sync save settings: %w", err)
	}
	return nil
}

func (s *GroupSyncStore) ListMappings(ctx context.Context, source string) ([]model.GroupMapping, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT m.id, g.id, g.uuid, g.source, g.name, (SELECT COUNT(*) FROM idp_group_members gm WHERE gm.group_id = g.id),
		        o.id, o.name, t.id, COALESCE(t.name, ''), COALESCE(t.slug, '')
		 FROM group_mappings m JOIN idp_groups g ON g.id = m.group_id JOIN organizations o ON o.id = m.org_id LEFT JOIN teams t ON t.id = m.team_id
		 WHERE g.source = $1 ORDER BY lower(g.name), o.name, t.name NULLS FIRST, m.id`, source)
	if err != nil {
		return nil, fmt.Errorf("group mapping list: %w", err)
	}
	defer rows.Close()
	var out []model.GroupMapping
	for rows.Next() {
		var m model.GroupMapping
		if err := rows.Scan(&m.ID, &m.Group.ID, &m.Group.UUID, &m.Group.Source, &m.Group.Name, &m.Group.Members,
			&m.OrgID, &m.OrgName, &m.TeamID, &m.TeamName, &m.TeamSlug); err != nil {
			return nil, fmt.Errorf("group mapping list: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// AddMapping maps group, a SAML value or the UUID of a SCIM group, to an organization or one of its teams.
func (s *GroupSyncStore) AddMapping(ctx context.Context, source, group, org, team string) (*model.GroupMapping, []model.MembershipChange, error) {
	m := &model.GroupMapping{}
	var changes []model.MembershipChange
	err := s.inTx(ctx, "group mapping add", func(tx *sql.Tx) error {
		current, err := groupSource(ctx, tx)
		if err != nil {
			return err
		}
		if current != source || source == model.GroupSourceOff {
			return ErrGroupSyncOff
		}
		if source == model.GroupSourceSAML {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO idp_groups (source, name) VALUES ('saml', $1) ON CONFLICT DO NOTHING`, group); err != nil {
				return fmt.Errorf("group mapping add group: %w", err)
			}
		}
		// Locked against a change of the group's members, which would otherwise look for mappings before this one exists.
		err = tx.QueryRowContext(ctx,
			`SELECT id, uuid, source, name FROM idp_groups
			  WHERE source = $1 AND CASE WHEN source = 'saml' THEN name = $2 ELSE uuid::text = lower($2) END FOR UPDATE`, source, group,
		).Scan(&m.Group.ID, &m.Group.UUID, &m.Group.Source, &m.Group.Name)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrGroupUnknown
		}
		if err != nil {
			return fmt.Errorf("group mapping add lock: %w", err)
		}
		err = tx.QueryRowContext(ctx,
			`SELECT o.id, o.name, t.id, COALESCE(t.name, ''), COALESCE(t.slug, '')
			 FROM organizations o LEFT JOIN teams t ON t.org_id = o.id AND $2 <> '' AND lower(t.slug) = lower($2)
			 WHERE lower(o.name) = lower($1) AND ($2 = '' OR t.id IS NOT NULL)`, org, team,
		).Scan(&m.OrgID, &m.OrgName, &m.TeamID, &m.TeamName, &m.TeamSlug)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrMappingTarget
		}
		if err != nil {
			return fmt.Errorf("group mapping add target: %w", err)
		}
		// Before the insert, whose foreign keys lock the organization and team that a deletion of either locks in this order.
		if err := lockOrgs(ctx, tx, []int64{m.OrgID}); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx,
			`INSERT INTO group_mappings (group_id, org_id, team_id) VALUES ($1, $2, $3) RETURNING id`, m.Group.ID, m.OrgID, m.TeamID,
		).Scan(&m.ID); isUniqueViolation(err) {
			return ErrMappingExists
		} else if isForeignKeyViolation(err) {
			return ErrMappingTarget
		} else if err != nil {
			return fmt.Errorf("group mapping add: %w", err)
		}
		people, err := groupMembers(ctx, tx, m.Group.ID)
		if err != nil {
			return err
		}
		scope := syncScope{people: people}
		scope.add(m.OrgID, m.TeamID)
		changes, err = reconcile(ctx, tx, source, scope)
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	return m, changes, nil
}

func (s *GroupSyncStore) DeleteMapping(ctx context.Context, id int64) (*model.GroupMapping, []model.MembershipChange, error) {
	m := &model.GroupMapping{ID: id}
	var changes []model.MembershipChange
	err := s.inTx(ctx, "group mapping delete", func(tx *sql.Tx) error {
		source, err := groupSource(ctx, tx)
		if err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx,
			`SELECT g.id, g.source, g.name, o.id, o.name, t.id, COALESCE(t.name, ''), COALESCE(t.slug, '')
			 FROM group_mappings m JOIN idp_groups g ON g.id = m.group_id JOIN organizations o ON o.id = m.org_id LEFT JOIN teams t ON t.id = m.team_id
			 WHERE m.id = $1 FOR UPDATE OF g`, id,
		).Scan(&m.Group.ID, &m.Group.Source, &m.Group.Name, &m.OrgID, &m.OrgName, &m.TeamID, &m.TeamName, &m.TeamSlug); err != nil {
			return fmt.Errorf("group mapping delete: %w", err)
		}
		scope := syncScope{}
		scope.add(m.OrgID, m.TeamID)
		if err := lockOrgs(ctx, tx, scope.orgs); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM group_mappings WHERE id = $1`, id)
		if err != nil {
			return fmt.Errorf("group mapping delete: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return sql.ErrNoRows
		}
		if source == model.GroupSourceSAML {
			// Someone who hasn't signed in since a switch to SAML has no groups yet. While another group still gives the
			// target, only the people of this one are looked at.
			var others bool
			if err := tx.QueryRowContext(ctx,
				`SELECT EXISTS (SELECT 1 FROM group_mappings m JOIN idp_groups g ON g.id = m.group_id
				  WHERE g.source = 'saml' AND m.org_id = $1 AND m.team_id IS NOT DISTINCT FROM $2)`, m.OrgID, m.TeamID).Scan(&others); err != nil {
				return fmt.Errorf("group mapping delete: %w", err)
			}
			if others {
				if scope.people, err = groupMembers(ctx, tx, m.Group.ID); err != nil {
					return err
				}
			}
		}
		if m.Group.Source == source {
			if changes, err = reconcile(ctx, tx, source, scope); err != nil {
				return err
			}
		}
		return dropUnmappedGroups(ctx, tx, []int64{m.Group.ID})
	})
	if err != nil {
		return nil, nil, err
	}
	return m, changes, nil
}

func groupMembers(ctx context.Context, tx *sql.Tx, groupID int64) ([]int64, error) {
	return queryIDs(ctx, tx, `SELECT user_id FROM idp_group_members WHERE group_id = $1`, groupID)
}

// queryIDs never returns nil, which a syncScope reads as everyone.
func queryIDs(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("group sync ids: %w", err)
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("group sync ids: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// SetSAMLGroups replaces the person's SAML groups with values and applies them. Only values that a mapping uses are
// stored. It does nothing unless SAML is the source.
func (s *GroupSyncStore) SetSAMLGroups(ctx context.Context, userID int64, values []string) ([]model.MembershipChange, error) {
	if values == nil {
		// As SQL NULL it would match nothing, and nobody would leave a group.
		values = []string{}
	}
	var changes []model.MembershipChange
	err := s.inTx(ctx, "saml groups", func(tx *sql.Tx) error {
		source, err := groupSource(ctx, tx)
		if err != nil || source != model.GroupSourceSAML {
			return err
		}
		// Two sign-ins at once take turns, so the later assertion is applied whole.
		if _, err := tx.ExecContext(ctx, `SELECT 1 FROM users WHERE id = $1 FOR NO KEY UPDATE`, userID); err != nil {
			return fmt.Errorf("saml groups lock: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM idp_group_members gm USING idp_groups g
			  WHERE g.id = gm.group_id AND g.source = 'saml' AND gm.user_id = $1 AND NOT g.name = ANY($2::text[])`, userID, values); err != nil {
			return fmt.Errorf("saml groups remove: %w", err)
		}
		// The share lock makes a mapping being added wait, or this insert see it.
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO idp_group_members (group_id, user_id)
			 SELECT id, $1 FROM (SELECT id FROM idp_groups WHERE source = 'saml' AND name = ANY($2::text[]) ORDER BY id FOR KEY SHARE) g
			 ON CONFLICT DO NOTHING`, userID, values); err != nil {
			return fmt.Errorf("saml groups add: %w", err)
		}
		changes, err = reconcilePerson(ctx, tx, source, userID)
		return err
	})
	return changes, err
}

func reconcilePerson(ctx context.Context, tx *sql.Tx, source string, userID int64) ([]model.MembershipChange, error) {
	orgs, err := queryIDs(ctx, tx,
		`SELECT m.org_id FROM group_mappings m JOIN idp_group_members gm ON gm.group_id = m.group_id WHERE gm.user_id = $1
		 UNION SELECT org_id FROM org_members WHERE user_id = $1 AND synced
		 UNION SELECT t.org_id FROM team_members tm JOIN teams t ON t.id = tm.team_id WHERE tm.user_id = $1 AND tm.synced`, userID)
	if err != nil {
		return nil, err
	}
	return reconcile(ctx, tx, source, syncScope{orgs: orgs, whole: orgs, everyTeam: true, people: []int64{userID}})
}

// syncScope is what one reconcile looks at.
type syncScope struct {
	// orgs is every organization touched; whole is those whose own membership is a target, not just a team's.
	orgs, whole []int64
	teams       []int64
	everyTeam   bool
	// people is nil for everyone in the targets.
	people []int64
}

func (s *syncScope) add(org int64, team *int64) {
	if !slices.Contains(s.orgs, org) {
		s.orgs = append(s.orgs, org)
	}
	if team == nil {
		s.whole = append(s.whole, org)
	} else {
		s.teams = append(s.teams, *team)
	}
}

const (
	givenTeam = `EXISTS (SELECT 1 FROM group_mappings m JOIN idp_groups g ON g.id = m.group_id JOIN idp_group_members gm ON gm.group_id = g.id
	              WHERE g.source = $1 AND m.team_id = tm.team_id AND gm.user_id = tm.user_id)`
	givenOrg = `EXISTS (SELECT 1 FROM group_mappings m JOIN idp_groups g ON g.id = m.group_id JOIN idp_group_members gm ON gm.group_id = g.id
	              WHERE g.source = $1 AND m.org_id = om.org_id AND gm.user_id = om.user_id)`
	// chosenSource stands in for $1 where the setting isn't locked.
	chosenSource = `(SELECT config->>'group_source' FROM sso_configs WHERE provider = 'groups')`

	inAnyTeam = `EXISTS (SELECT 1 FROM team_members tm JOIN teams t ON t.id = tm.team_id WHERE t.org_id = om.org_id AND tm.user_id = om.user_id)`
)

// lockedOrgMember and lockedTeamMember are true for a membership that a group gives, one added by hand too: removing it
// would last only until the next sync.
var (
	lockedOrgMember  = strings.ReplaceAll(givenOrg, "$1", chosenSource)
	lockedTeamMember = strings.ReplaceAll(givenTeam, "$1", chosenSource)
)

// reconcile makes the synced memberships in scope those that source's groups give, and is the only writer of them. It
// never touches a row added by hand, an owner or a role.
func reconcile(ctx context.Context, tx *sql.Tx, source string, scope syncScope) ([]model.MembershipChange, error) {
	if source == model.GroupSourceOff || len(scope.orgs) == 0 {
		return nil, nil
	}
	if err := lockOrgs(ctx, tx, scope.orgs); err != nil {
		return nil, err
	}
	var changes []model.MembershipChange
	run := func(added bool, query string, args ...any) ([]int64, error) {
		more, people, err := queryChanges(ctx, tx, model.MembershipChange{Source: source, Added: added}, query, args...)
		changes = append(changes, more...)
		return people, err
	}

	const teamsInScope = `t.org_id = ANY($2::bigint[]) AND ($3 OR t.id = ANY($4::bigint[])) AND ($5::bigint[] IS NULL OR gm.user_id = ANY($5))`
	if _, err := run(true,
		`WITH given AS (
		   SELECT m.org_id, gm.user_id, string_agg(DISTINCT g.name, ', ') AS groups
		     FROM group_mappings m JOIN idp_groups g ON g.id = m.group_id JOIN idp_group_members gm ON gm.group_id = g.id
		    WHERE g.source = $1 AND m.org_id = ANY($2::bigint[])
		      AND (m.org_id = ANY($6::bigint[]) OR $3 OR m.team_id = ANY($4::bigint[])) AND ($5::bigint[] IS NULL OR gm.user_id = ANY($5))
		    GROUP BY m.org_id, gm.user_id
		 ), added AS (
		   INSERT INTO org_members (org_id, user_id, role, synced) SELECT org_id, user_id, 'member', TRUE FROM given
		   ON CONFLICT (org_id, user_id) DO NOTHING RETURNING org_id, user_id
		 )
		 SELECT u.id, u.username, o.name, '', given.groups
		   FROM added a JOIN given USING (org_id, user_id) JOIN users u ON u.id = a.user_id JOIN organizations o ON o.id = a.org_id ORDER BY u.id, o.id`,
		source, scope.orgs, scope.everyTeam, scope.teams, scope.people, scope.whole); err != nil {
		return nil, err
	}
	if _, err := run(true,
		`WITH given AS (
		   SELECT t.id AS team_id, gm.user_id, string_agg(DISTINCT g.name, ', ') AS groups
		     FROM group_mappings m JOIN idp_groups g ON g.id = m.group_id JOIN idp_group_members gm ON gm.group_id = g.id JOIN teams t ON t.id = m.team_id
		    WHERE g.source = $1 AND `+teamsInScope+`
		    GROUP BY t.id, gm.user_id
		 ), added AS (
		   INSERT INTO team_members (team_id, user_id, synced) SELECT team_id, user_id, TRUE FROM given
		   ON CONFLICT DO NOTHING RETURNING team_id, user_id
		 )
		 SELECT u.id, u.username, o.name, t.name, given.groups
		   FROM added a JOIN given USING (team_id, user_id) JOIN users u ON u.id = a.user_id
		   JOIN teams t ON t.id = a.team_id JOIN organizations o ON o.id = t.org_id ORDER BY u.id, t.id`,
		source, scope.orgs, scope.everyTeam, scope.teams, scope.people); err != nil {
		return nil, err
	}
	left, err := run(false,
		`WITH gone AS (
		   DELETE FROM team_members tm USING teams t
		    WHERE t.id = tm.team_id AND tm.synced AND t.org_id = ANY($2::bigint[]) AND ($3 OR t.id = ANY($4::bigint[]))
		      AND ($5::bigint[] IS NULL OR tm.user_id = ANY($5)) AND NOT `+givenTeam+`
		   RETURNING tm.team_id, tm.user_id
		 )
		 SELECT u.id, u.username, o.name, t.name, ''
		   FROM gone JOIN users u ON u.id = gone.user_id JOIN teams t ON t.id = gone.team_id JOIN organizations o ON o.id = t.org_id ORDER BY u.id, t.id`,
		source, scope.orgs, scope.everyTeam, scope.teams, scope.people)
	if err != nil {
		return nil, err
	}
	if _, err := run(false, dropSyncedOrgMembers+`
		   AND (om.user_id = ANY($3::bigint[]) OR om.org_id = ANY($4::bigint[]) AND ($5::bigint[] IS NULL OR om.user_id = ANY($5)))`+dropSyncedOrgMembersEnd,
		source, scope.orgs, slices.Concat(left, scope.people), scope.whole, scope.people); err != nil {
		return nil, err
	}
	return changes, nil
}

// A synced membership of the organization outlives the group while one of its teams still holds the person.
const (
	dropSyncedOrgMembers = `WITH gone AS (
		   DELETE FROM org_members om
		    WHERE om.synced AND om.role <> 'owner' AND om.org_id = ANY($2::bigint[]) AND NOT ` + givenOrg + ` AND NOT ` + inAnyTeam
	dropSyncedOrgMembersEnd = `
		   RETURNING om.org_id, om.user_id
		 )
		 SELECT u.id, u.username, o.name, '', ''
		   FROM gone JOIN users u ON u.id = gone.user_id JOIN organizations o ON o.id = gone.org_id ORDER BY u.id, o.id`
)

// lockOrgs takes the lock of OrgStore.changeMember, in ID order so two syncs can't deadlock.
func lockOrgs(ctx context.Context, tx *sql.Tx, orgs []int64) error {
	if _, err := tx.ExecContext(ctx,
		`SELECT 1 FROM organizations WHERE id = ANY($1::bigint[]) ORDER BY id FOR NO KEY UPDATE`, orgs); err != nil {
		return fmt.Errorf("group sync lock: %w", err)
	}
	return nil
}

// lockMappedGroups locks the SAML groups mapped to orgID, or to its team when that isn't 0. It comes before the lock of
// the organization, as in AddMapping, and until tx ends no mapping to them can be added.
func lockMappedGroups(ctx context.Context, tx *sql.Tx, orgID, teamID int64) ([]int64, error) {
	return queryIDs(ctx, tx,
		`SELECT id FROM idp_groups g WHERE source = 'saml'
		    AND EXISTS (SELECT 1 FROM group_mappings m WHERE m.group_id = g.id AND m.org_id = $1 AND ($2 = 0 OR m.team_id = $2))
		  ORDER BY id FOR UPDATE`, orgID, teamID)
}

// dropUnmappedGroups takes groups that are locked. A SCIM group stays: the identity provider owns it.
func dropUnmappedGroups(ctx context.Context, tx *sql.Tx, ids []int64) error {
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM idp_groups g WHERE id = ANY($1::bigint[]) AND source = 'saml'
		    AND NOT EXISTS (SELECT 1 FROM group_mappings m WHERE m.group_id = g.id)`, ids); err != nil {
		return fmt.Errorf("group sync drop groups: %w", err)
	}
	return nil
}

// leftTeam ends the synced membership of an organization for people who were in a team that is gone, or who left it.
func leftTeam(ctx context.Context, tx *sql.Tx, source string, orgID int64, people []int64) ([]model.MembershipChange, error) {
	return reconcile(ctx, tx, source, syncScope{orgs: []int64{orgID}, people: people})
}

// releaseSynced takes a person out of every group. Their synced memberships end when drop is set, and are returned;
// otherwise they become ones added by hand.
func releaseSynced(ctx context.Context, tx *sql.Tx, userID int64, drop bool) ([]model.MembershipChange, error) {
	orgs, err := queryIDs(ctx, tx,
		`SELECT org_id FROM org_members WHERE user_id = $1 AND synced
		 UNION SELECT t.org_id FROM team_members tm JOIN teams t ON t.id = tm.team_id WHERE tm.user_id = $1 AND tm.synced`, userID)
	if err != nil {
		return nil, err
	}
	if err := lockOrgs(ctx, tx, orgs); err != nil {
		return nil, err
	}
	exec := func(query string) error {
		if _, err := tx.ExecContext(ctx, query, userID); err != nil {
			return fmt.Errorf("group sync release: %w", err)
		}
		return nil
	}
	if err := exec(`DELETE FROM idp_group_members WHERE user_id = $1`); err != nil {
		return nil, err
	}
	var left []model.MembershipChange
	if drop {
		for _, q := range []string{
			`WITH gone AS (DELETE FROM team_members WHERE user_id = $1 AND synced RETURNING team_id, user_id)
			 SELECT u.id, u.username, o.name, t.name, ''
			   FROM gone JOIN users u ON u.id = gone.user_id JOIN teams t ON t.id = gone.team_id JOIN organizations o ON o.id = t.org_id ORDER BY t.id`,
			`WITH gone AS (DELETE FROM org_members om WHERE user_id = $1 AND synced AND role <> 'owner' AND NOT ` + inAnyTeam + `
			   RETURNING om.org_id, om.user_id)
			 SELECT u.id, u.username, o.name, '', ''
			   FROM gone JOIN users u ON u.id = gone.user_id JOIN organizations o ON o.id = gone.org_id ORDER BY o.id`,
		} {
			changes, _, err := queryChanges(ctx, tx, model.MembershipChange{Source: model.GroupSourceSCIM}, q, userID)
			if err != nil {
				return nil, err
			}
			left = append(left, changes...)
		}
	}
	for _, table := range []string{"team_members", "org_members"} {
		if err := exec(`UPDATE ` + table + ` SET synced = FALSE WHERE user_id = $1 AND synced`); err != nil {
			return nil, err
		}
	}
	return left, nil
}

// queryChanges also returns the people it found, never as nil.
func queryChanges(ctx context.Context, tx *sql.Tx, as model.MembershipChange, query string, args ...any) ([]model.MembershipChange, []int64, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("group sync: %w", err)
	}
	defer rows.Close()
	var changes []model.MembershipChange
	people := []int64{}
	for rows.Next() {
		c := as
		if err := rows.Scan(&c.UserID, &c.Username, &c.OrgName, &c.TeamName, &c.Groups); err != nil {
			return nil, nil, fmt.Errorf("group sync: %w", err)
		}
		changes = append(changes, c)
		people = append(people, c.UserID)
	}
	return changes, people, rows.Err()
}

// ListTargets is what a mapping can be typed as: "org" and "org/team".
func (s *GroupSyncStore) ListTargets(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT name FROM organizations UNION ALL SELECT o.name || '/' || t.slug FROM teams t JOIN organizations o ON o.id = t.org_id ORDER BY 1`)
	if err != nil {
		return nil, fmt.Errorf("group mapping targets: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, fmt.Errorf("group mapping targets: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
