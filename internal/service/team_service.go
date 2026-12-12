package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var (
	ErrTeamNotFound    = errors.New("team not found")
	ErrTeamOwnerOnly   = errors.New("only org owners can manage teams")
	ErrNotOrgMember    = store.ErrNotOrgMember
	ErrTeamSlugTaken   = store.ErrTeamSlugTaken
	ErrInvalidTeamName = errors.New("invalid team name")
)

const (
	maxTeamNameLen        = 64
	maxTeamDescriptionLen = 500
)

// TeamService manages the teams of an organization and the repository roles they hold.
type TeamService struct {
	teams *store.TeamStore
	orgs  *OrgService
}

func NewTeamService(teams *store.TeamStore, orgs *OrgService) *TeamService {
	return &TeamService{teams: teams, orgs: orgs}
}

// TeamSlug lowercases name and collapses every run of other characters to one hyphen.
func TeamSlug(name string) string {
	var b strings.Builder
	hyphen := false
	for _, r := range strings.ToLower(name) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			if hyphen && b.Len() > 0 {
				b.WriteByte('-')
			}
			hyphen = false
			b.WriteRune(r)
		} else {
			hyphen = true
		}
	}
	return b.String()
}

func normalizeTeam(name, description string) (cleanName, slug, cleanDesc string, err error) {
	cleanName = strings.TrimSpace(name)
	cleanDesc = strings.TrimSpace(description)
	slug = TeamSlug(cleanName)
	if slug == "" {
		return "", "", "", fmt.Errorf("%w: use letters or digits", ErrInvalidTeamName)
	}
	if utf8.RuneCountInString(cleanName) > maxTeamNameLen {
		return "", "", "", fmt.Errorf("%w: at most %d characters", ErrInvalidTeamName, maxTeamNameLen)
	}
	if utf8.RuneCountInString(cleanDesc) > maxTeamDescriptionLen {
		return "", "", "", fmt.Errorf("%w: description is at most %d characters", ErrInvalidTeamName, maxTeamDescriptionLen)
	}
	return cleanName, slug, cleanDesc, nil
}

func (s *TeamService) requireOwner(ctx context.Context, orgID, userID int64) error {
	if !s.orgs.IsOwner(ctx, orgID, userID) {
		return ErrTeamOwnerOnly
	}
	return nil
}

// requireMember hides teams from outsiders as ErrTeamNotFound.
func (s *TeamService) requireMember(ctx context.Context, orgID, userID int64) error {
	if !s.orgs.IsMember(ctx, orgID, userID) {
		return ErrTeamNotFound
	}
	return nil
}

func (s *TeamService) Create(ctx context.Context, orgID, requestingUserID int64, name, description string) (*model.Team, error) {
	if err := s.requireOwner(ctx, orgID, requestingUserID); err != nil {
		return nil, err
	}
	name, slug, description, err := normalizeTeam(name, description)
	if err != nil {
		return nil, err
	}
	t := &model.Team{OrgID: orgID, Name: name, Slug: slug, Description: description}
	if err := s.teams.Create(ctx, t); err != nil {
		return nil, err
	}
	return t, nil
}

func (s *TeamService) List(ctx context.Context, orgID, viewerID int64) ([]model.Team, error) {
	if err := s.requireMember(ctx, orgID, viewerID); err != nil {
		return nil, err
	}
	return s.teams.ListByOrg(ctx, orgID)
}

func (s *TeamService) Get(ctx context.Context, orgID, viewerID int64, slug string) (*model.Team, error) {
	if err := s.requireMember(ctx, orgID, viewerID); err != nil {
		return nil, err
	}
	t, err := s.teams.GetBySlug(ctx, orgID, slug)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTeamNotFound
	}
	return t, err
}

// Update renames the team, and its slug with it: the page URL changes.
func (s *TeamService) Update(ctx context.Context, orgID, requestingUserID int64, slug, name, description string) (*model.Team, error) {
	if err := s.requireOwner(ctx, orgID, requestingUserID); err != nil {
		return nil, err
	}
	t, err := s.Get(ctx, orgID, requestingUserID, slug)
	if err != nil {
		return nil, err
	}
	name, newSlug, description, err := normalizeTeam(name, description)
	if err != nil {
		return nil, err
	}
	if err := s.teams.Update(ctx, orgID, t.ID, name, newSlug, description); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrTeamNotFound
		}
		return nil, err
	}
	t.Name, t.Slug, t.Description = name, newSlug, description
	return t, nil
}

func (s *TeamService) Delete(ctx context.Context, orgID, requestingUserID int64, slug string) (*model.Team, error) {
	if err := s.requireOwner(ctx, orgID, requestingUserID); err != nil {
		return nil, err
	}
	t, err := s.Get(ctx, orgID, requestingUserID, slug)
	if err != nil {
		return nil, err
	}
	if err := s.teams.Delete(ctx, orgID, t.ID); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	return t, nil
}

func (s *TeamService) ListMembers(ctx context.Context, orgID, viewerID int64, slug string) ([]model.TeamMember, error) {
	t, err := s.Get(ctx, orgID, viewerID, slug)
	if err != nil {
		return nil, err
	}
	return s.teams.ListMembers(ctx, t.ID)
}

func (s *TeamService) AddMember(ctx context.Context, orgID, requestingUserID int64, slug string, targetUserID int64) (*model.Team, error) {
	if err := s.requireOwner(ctx, orgID, requestingUserID); err != nil {
		return nil, err
	}
	t, err := s.Get(ctx, orgID, requestingUserID, slug)
	if err != nil {
		return nil, err
	}
	if err := s.teams.AddMember(ctx, orgID, t.ID, targetUserID); err != nil {
		return nil, err
	}
	return t, nil
}

func (s *TeamService) RemoveMember(ctx context.Context, orgID, requestingUserID int64, slug string, targetUserID int64) (*model.Team, error) {
	if err := s.requireOwner(ctx, orgID, requestingUserID); err != nil {
		return nil, err
	}
	t, err := s.Get(ctx, orgID, requestingUserID, slug)
	if err != nil {
		return nil, err
	}
	if err := s.teams.RemoveMember(ctx, orgID, t.ID, targetUserID); err != nil {
		return nil, err
	}
	return t, nil
}

var (
	ErrInvalidGrantRole = errors.New("role must be reader, writer or admin")
	ErrRepoNotInOrg     = store.ErrRepoNotInOrg
)

// SetRepoGrant gives the team role on a repository of the org, or changes the role it holds. Only an org owner may,
// which also keeps the admin role owner-only.
func (s *TeamService) SetRepoGrant(ctx context.Context, orgID, requestingUserID int64, slug string, repoID int64, role string) (*model.Team, error) {
	switch model.Role(role) {
	case model.RoleReader, model.RoleWriter, model.RoleAdmin:
	default:
		return nil, ErrInvalidGrantRole
	}
	if err := s.requireOwner(ctx, orgID, requestingUserID); err != nil {
		return nil, err
	}
	t, err := s.Get(ctx, orgID, requestingUserID, slug)
	if err != nil {
		return nil, err
	}
	if err := s.teams.SetRepoGrant(ctx, orgID, t.ID, repoID, role); err != nil {
		return nil, err
	}
	return t, nil
}

func (s *TeamService) RemoveRepoGrant(ctx context.Context, orgID, requestingUserID int64, slug string, repoID int64) (*model.Team, error) {
	if err := s.requireOwner(ctx, orgID, requestingUserID); err != nil {
		return nil, err
	}
	t, err := s.Get(ctx, orgID, requestingUserID, slug)
	if err != nil {
		return nil, err
	}
	if err := s.teams.RemoveRepoGrant(ctx, orgID, t.ID, repoID); err != nil {
		return nil, err
	}
	return t, nil
}

// ListRepoGrants hides grants from everyone but an org owner: they name private repositories.
func (s *TeamService) ListRepoGrants(ctx context.Context, orgID, viewerID int64, slug string) ([]model.TeamRepoGrant, error) {
	t, err := s.Get(ctx, orgID, viewerID, slug)
	if err != nil {
		return nil, err
	}
	if !s.orgs.IsOwner(ctx, orgID, viewerID) {
		return nil, nil
	}
	return s.teams.ListRepoGrants(ctx, t.ID)
}

// ListGrantsByRepo is for the repository's collaborator section; the caller has already checked CanManage.
func (s *TeamService) ListGrantsByRepo(ctx context.Context, repoID int64) ([]model.TeamRepoGrant, error) {
	return s.teams.ListGrantsByRepo(ctx, repoID)
}

// ResolveMention returns the org and team an @org/slug mention names. A missing org or team, and a viewer outside the
// org, are all ErrTeamNotFound, so a mention never reveals whether a team exists.
func (s *TeamService) ResolveMention(ctx context.Context, m TeamMention, viewerID int64) (*model.Organization, *model.Team, error) {
	org, err := s.orgs.Get(ctx, m.Org)
	if err != nil {
		return nil, nil, ErrTeamNotFound
	}
	t, err := s.Get(ctx, org.ID, viewerID, m.Slug)
	if err != nil {
		return nil, nil, err
	}
	return org, t, nil
}

// MentionedMembers lists the members of the team an @org/slug mention names, as seen by the author.
func (s *TeamService) MentionedMembers(ctx context.Context, m TeamMention, authorID int64) ([]model.TeamMember, error) {
	_, t, err := s.ResolveMention(ctx, m, authorID)
	if err != nil {
		return nil, err
	}
	return s.teams.ListMembers(ctx, t.ID)
}

// Suggest lists the org's teams that match query, for the editor's @ autocomplete. "acme/co" matches the org name by
// prefix and the slug by substring; a query without a slash matches the slug, the name or the org name. Outsiders get
// none.
func (s *TeamService) Suggest(ctx context.Context, orgID int64, orgName string, viewerID int64, query string, limit int) ([]model.Team, error) {
	teams, err := s.List(ctx, orgID, viewerID)
	if errors.Is(err, ErrTeamNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(query)
	org := strings.ToLower(orgName)
	orgPart, teamPart, scoped := strings.Cut(q, "/")
	var out []model.Team
	for _, t := range teams {
		var ok bool
		if scoped {
			ok = strings.HasPrefix(org, orgPart) && strings.Contains(t.Slug, teamPart)
		} else {
			ok = strings.Contains(t.Slug, q) || strings.Contains(strings.ToLower(t.Name), q) || strings.HasPrefix(org, q)
		}
		if ok {
			out = append(out, t)
			if len(out) == limit {
				break
			}
		}
	}
	return out, nil
}
