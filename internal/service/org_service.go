package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/mkappworks-dev/cloudzilla-app/internal/adminmode"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var ErrInvalidOrgName = errors.New("invalid organization name")

// OrgService manages organization creation, membership, and ownership transfers.
type OrgService struct {
	orgs         *store.OrgStore
	repos        *store.RepoStore
	users        *store.UserStore
	stars        *store.StarStore
	repo         *RepoService
	cfg          config.GitConfig
	avatars      *AvatarService
	workflowLogs *WorkflowLogService
	packages     *PackageService
	quota        *QuotaService
	commits      serverCommitter
}

// WithServerCommits sets how an organization repository's initial commit is committed and signed.
func (s *OrgService) WithServerCommits(c serverCommitter) *OrgService {
	s.commits = c
	return s
}

func (s *OrgService) WithQuota(q *QuotaService) *OrgService {
	s.quota = q
	return s
}

// WithWorkflowLogs removes the CI logs and artifacts of a deleted org's repos.
func (s *OrgService) WithWorkflowLogs(l *WorkflowLogService) *OrgService {
	s.workflowLogs = l
	return s
}

// WithPackages removes the generic package objects under a deleted org's path.
func (s *OrgService) WithPackages(p *PackageService) *OrgService {
	s.packages = p
	return s
}

// WithAvatars removes a deleted org's avatar object.
func (s *OrgService) WithAvatars(a *AvatarService) *OrgService {
	s.avatars = a
	return s
}

func (s *OrgService) WithRepoService(repo *RepoService) *OrgService {
	s.repo = repo
	return s
}

// NewOrgService creates an OrgService backed by the given stores and git config.
func NewOrgService(orgs *store.OrgStore, repos *store.RepoStore, users *store.UserStore, cfg config.GitConfig) *OrgService {
	return &OrgService{orgs: orgs, repos: repos, users: users, cfg: cfg}
}

func (s *OrgService) WithStarStore(stars *store.StarStore) *OrgService {
	s.stars = stars
	return s
}

func (s *OrgService) Create(ctx context.Context, creatorUserID int64, name, displayName, description string) (*model.Organization, error) {
	if err := ValidateOwnerName(name); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidOrgName, err)
	}

	org := &model.Organization{
		Name:        name,
		DisplayName: displayName,
		Description: description,
	}
	if err := s.orgs.Create(ctx, org); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrOrgNameTaken
		}
		return nil, fmt.Errorf("create org: %w", err)
	}

	if err := s.orgs.AddMember(ctx, org.ID, creatorUserID, model.OrgRoleOwner); err != nil {
		return nil, fmt.Errorf("add org owner: %w", err)
	}

	return org, nil
}

func (s *OrgService) Get(ctx context.Context, name string) (*model.Organization, error) {
	return s.orgs.GetByName(ctx, name)
}

var ErrOrgHasRepos = store.ErrOrgHasRepos

func (s *OrgService) UpdateRepoDefaults(ctx context.Context, orgID, requestingUserID int64, visibility, branchName string) error {
	if !s.IsOwner(ctx, orgID, requestingUserID) {
		return fmt.Errorf("only org owners can edit repository defaults")
	}
	switch visibility {
	case "public", "private":
	default:
		return fmt.Errorf("default visibility must be public or private")
	}
	if branchName == "" || strings.ContainsAny(branchName, " \t\n") {
		return fmt.Errorf("default branch name cannot be empty or contain whitespace")
	}
	return s.orgs.UpdateRepoDefaults(ctx, orgID, visibility, branchName)
}

func (s *OrgService) Delete(ctx context.Context, orgID, requestingUserID int64) error {
	if !s.IsOwner(ctx, orgID, requestingUserID) {
		return fmt.Errorf("only org owners can delete an organization")
	}
	// The org_id cascade drops the file rows, so their keys are read first.
	var packageKeys []string
	if s.packages != nil {
		var err error
		if packageKeys, err = s.packages.GenericKeysOfOwner(ctx, QuotaOwner{OrgID: orgID}); err != nil {
			slog.Warn("org delete: list generic package files failed; their objects stay as orphans", "org_id", orgID, "error", err)
		}
	}
	deleted, avatarKey, err := s.orgs.Delete(ctx, orgID)
	if err != nil {
		return err
	}
	if s.packages != nil {
		s.packages.DeleteObjects(ctx, packageKeys)
	}
	s.avatars.DeleteObject(ctx, avatarKey)
	if s.workflowLogs != nil {
		s.workflowLogs.SweepOrphans(ctx)
	}
	// The org_id cascade drops these rows, so nothing could restore or purge
	// their copies later.
	if s.repo != nil {
		s.repo.RemoveDeletedCopies(ctx, deleted)
	}
	return nil
}

func (s *OrgService) UpdateProfile(ctx context.Context, orgID, requestingUserID int64, displayName, description, website, location, contactEmail string) error {
	if !s.IsOwner(ctx, orgID, requestingUserID) {
		return fmt.Errorf("only org owners can edit organization settings")
	}
	website, err := normalizeWebsite(website)
	if err != nil {
		return err
	}
	return s.orgs.UpdateProfile(ctx, orgID, displayName, description, website, location, contactEmail)
}

// normalizeWebsite prefixes a bare host with https:// and rejects every other
// scheme: the value renders as a link on the public org page.
func normalizeWebsite(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("website must be an http or https URL")
	}
	return u.String(), nil
}

func (s *OrgService) ListMembers(ctx context.Context, orgID int64) ([]model.OrgMember, error) {
	return s.orgs.ListMembers(ctx, orgID)
}

// SearchMembers lists the members whose username or display name contains q; an unknown role filters nothing, so a
// mistyped ?role= shows everyone rather than no one.
func (s *OrgService) SearchMembers(ctx context.Context, orgID int64, q string, role model.OrgRole) ([]model.OrgMember, error) {
	if !role.Valid() {
		role = ""
	}
	return s.orgs.SearchMembers(ctx, orgID, q, role)
}

// ListNames returns every organization's name, for a superadmin's pickers.
func (s *OrgService) ListNames(ctx context.Context) ([]string, error) {
	return s.orgs.ListNames(ctx)
}

// ListOwnedByUser returns the organizations in which the given user has the owner role.
// Used by the "new repository" form to populate the owner-selector with eligible orgs.
func (s *OrgService) ListOwnedByUser(ctx context.Context, userID int64) ([]model.Organization, error) {
	orgs, err := s.orgs.ListByMember(ctx, userID)
	if err != nil {
		return nil, err
	}
	owned := make([]model.Organization, 0, len(orgs))
	for _, o := range orgs {
		if s.isOwnerOrdinarily(ctx, o.ID, userID) {
			owned = append(owned, o)
		}
	}
	return owned, nil
}

// OrgMembership is an org paired with the role the given user holds inside it.
type OrgMembership struct {
	Org  model.Organization
	Role model.OrgRole
}

// ListMembershipsForUser returns every org the user belongs to, each tagged with
// the user's role. Drives the workspace switcher in the top nav.
func (s *OrgService) ListMembershipsForUser(ctx context.Context, userID int64) ([]OrgMembership, error) {
	orgs, err := s.orgs.ListByMember(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]OrgMembership, 0, len(orgs))
	for _, o := range orgs {
		role := model.OrgRoleMember
		if s.isOwnerOrdinarily(ctx, o.ID, userID) {
			role = model.OrgRoleOwner
		}
		out = append(out, OrgMembership{Org: o, Role: role})
	}
	return out, nil
}

func (s *OrgService) CountMembers(ctx context.Context, orgID int64) (int, error) {
	return s.orgs.CountMembers(ctx, orgID)
}

// IsOwner is true for an org's owners, and for a superadmin in admin mode, for themselves only.
func (s *OrgService) IsOwner(ctx context.Context, orgID, userID int64) bool {
	return s.isOwnerOrdinarily(ctx, orgID, userID) || adminmode.Override(ctx, userID)
}

// isOwnerOrdinarily is for lists of the user's own memberships, where admin
// mode would show every org as theirs and log an override nobody asked for.
func (s *OrgService) isOwnerOrdinarily(ctx context.Context, orgID, userID int64) bool {
	m, err := s.orgs.GetMember(ctx, orgID, userID)
	return err == nil && m.Role == model.OrgRoleOwner
}

func (s *OrgService) IsMember(ctx context.Context, orgID, userID int64) bool {
	if _, err := s.orgs.GetMember(ctx, orgID, userID); err == nil {
		return true
	}
	return adminmode.Override(ctx, userID)
}

func (s *OrgService) AddMember(ctx context.Context, orgID, requestingUserID, targetUserID int64, role model.OrgRole) error {
	if !s.IsOwner(ctx, orgID, requestingUserID) {
		return fmt.Errorf("only org owners can add members")
	}
	return s.orgs.AddMember(ctx, orgID, targetUserID, role)
}

// AdminAddOwner makes a user an owner of any org, for a superadmin the caller
// has already checked and confirmed. A suspended owner couldn't manage the
// org, so ErrUserSuspended; unknown names return sql.ErrNoRows.
func (s *OrgService) AdminAddOwner(ctx context.Context, orgName, username string) (*model.Organization, *model.User, error) {
	org, err := s.orgs.GetByName(ctx, orgName)
	if err != nil {
		return nil, nil, err
	}
	u, err := s.users.GetByUsername(ctx, username)
	if err != nil {
		return nil, nil, err
	}
	if u.Suspended() {
		return nil, nil, ErrUserSuspended
	}
	if err := s.orgs.SetOwner(ctx, org.ID, u.ID); err != nil {
		return nil, nil, err
	}
	return org, u, nil
}

// Refuses to demote the last owner: an org with no owner cannot be managed or deleted.
func (s *OrgService) UpdateMemberRole(ctx context.Context, orgID, requestingUserID, targetUserID int64, role model.OrgRole) error {
	if !s.IsOwner(ctx, orgID, requestingUserID) {
		return fmt.Errorf("only org owners can change member roles")
	}
	switch role {
	case model.OrgRoleOwner, model.OrgRoleMember:
	default:
		return fmt.Errorf("role must be owner or member")
	}

	target, err := s.orgs.GetMember(ctx, orgID, targetUserID)
	if err != nil {
		return fmt.Errorf("member not found")
	}
	if target.Role == role {
		return nil
	}

	err = s.orgs.UpdateMemberRole(ctx, orgID, targetUserID, role)
	if errors.Is(err, store.ErrLastOrgOwner) {
		return fmt.Errorf("cannot demote the last owner")
	}
	return err
}

func (s *OrgService) RemoveMember(ctx context.Context, orgID, requestingUserID, targetUserID int64) error {
	// A member may always remove themselves ("leave"); otherwise only owners may remove members.
	if requestingUserID != targetUserID && !s.IsOwner(ctx, orgID, requestingUserID) {
		return fmt.Errorf("only org owners can remove members")
	}

	if _, err := s.orgs.GetMember(ctx, orgID, targetUserID); err != nil {
		return fmt.Errorf("member not found")
	}

	err := s.orgs.RemoveMember(ctx, orgID, targetUserID)
	if errors.Is(err, store.ErrLastOrgOwner) {
		return fmt.Errorf("cannot remove the last owner")
	}
	return err
}

func (s *OrgService) CreateRepo(ctx context.Context, orgID, requestingUserID int64, name, description string, private bool, init RepoInitOptions) (*model.Repository, error) {
	if err := ValidateRepoName(name); err != nil {
		return nil, fmt.Errorf("invalid repository name: %w", err)
	}
	if !s.IsOwner(ctx, orgID, requestingUserID) {
		return nil, fmt.Errorf("only org owners can create repos")
	}

	org, err := s.orgs.GetByID(ctx, orgID)
	if err != nil {
		return nil, fmt.Errorf("org not found: %w", err)
	}

	defaultBranch := org.DefaultBranchName
	if defaultBranch == "" {
		defaultBranch = "main"
	}
	if err := s.quota.CheckNewRepo(ctx, QuotaOwner{OrgID: orgID}); err != nil {
		return nil, err
	}
	repoPath, err := claimRepo(ctx, s.repos, s.cfg.ReposRoot, org.Name, name)
	if err != nil {
		return nil, err
	}
	r := &model.Repository{
		CreatedBy:     requestingUserID,
		OwnerName:     org.Name,
		OrgID:         orgID,
		Name:          name,
		Description:   description,
		Private:       private,
		DefaultBranch: defaultBranch,
	}
	if err := s.repos.CreateWithOwnerName(ctx, r); err != nil {
		abandonNewRepo(ctx, s.repos, 0, repoPath)
		return nil, repoNameErr("create org repo", err)
	}
	if err := initBareRepo(repoPath, r.DefaultBranch); err != nil {
		abandonNewRepo(ctx, s.repos, r.ID, repoPath)
		return nil, fmt.Errorf("git init bare: %w", err)
	}

	if init.any() {
		// The DB row and bare repo already exist. A failure here leaves a valid
		// empty repo the user can still push to, so we log and return success
		// rather than 500-ing on already-created state.
		sig := object.Signature{
			Name:  org.Name,
			Email: org.Name + "@users.noreply.localhost",
			When:  time.Now().UTC(),
		}
		if err := seedInitialCommit(ctx, repoPath, r.DefaultBranch, sig, s.commits, init, org.Name, name, description); err != nil {
			slog.Error("seed initial commit for new org repo failed; repo created empty",
				"repo_id", r.ID, "org", org.Name, "name", name, "error", err)
		}
	}

	s.quota.Recompute(r)
	return r, nil
}

func (s *OrgService) ListRepos(ctx context.Context, orgID int64) ([]model.Repository, error) {
	return s.repos.GetByOrgID(ctx, orgID)
}

// ListReposVisibleTo returns the org's repositories filtered to those the
// viewer is allowed to see. Org owners see all repos; everyone else sees
// public repos plus private repos where they have a collaborator role or a team grant.
// Pass nil for viewerID for anonymous viewers.
func (s *OrgService) ListReposVisibleTo(ctx context.Context, orgID int64, viewerID *int64) ([]model.Repository, error) {
	repos, err := s.repos.GetByOrgID(ctx, orgID)
	if err != nil {
		return nil, err
	}
	isOrgOwner := false
	if viewerID != nil {
		isOrgOwner = s.IsOwner(ctx, orgID, *viewerID)
	}
	visible := make([]model.Repository, 0, len(repos))
	for _, repo := range repos {
		switch {
		case !repo.Private, isOrgOwner:
			visible = append(visible, repo)
		case viewerID == nil:
			// anonymous viewer; private repo hidden
		default:
			if role, err := s.repos.EffectiveRole(ctx, repo.ID, *viewerID); err == nil && role != "" {
				visible = append(visible, repo)
			}
		}
	}
	return visible, nil
}

type OrgRepoHighlights struct {
	Featured []model.RepositoryWithStats
	Recent   []model.RepositoryWithStats
}

// RepoHighlights ranks the repos the caller already filtered for the viewer.
// Orgs have no pin storage, so Featured stands in with the most-starred public
// repos until an org equivalent of users.pinned_repo_ids exists. Recent is
// newest-updated first and skips anything already featured.
func (s *OrgService) RepoHighlights(ctx context.Context, repos []model.Repository, featuredLimit, recentLimit int) (*OrgRepoHighlights, error) {
	ids := make([]int64, len(repos))
	for i, r := range repos {
		ids[i] = r.ID
	}
	stars, err := s.stars.CountByRepoIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	withStars := make([]model.RepositoryWithStats, len(repos))
	for i, r := range repos {
		withStars[i] = model.RepositoryWithStats{Repository: r, StarCount: stars[r.ID]}
	}

	byStars := make([]model.RepositoryWithStats, 0, len(withStars))
	for _, r := range withStars {
		if !r.Private {
			byStars = append(byStars, r)
		}
	}
	sort.SliceStable(byStars, func(i, j int) bool {
		if byStars[i].StarCount != byStars[j].StarCount {
			return byStars[i].StarCount > byStars[j].StarCount
		}
		return byStars[i].UpdatedAt.After(byStars[j].UpdatedAt)
	})
	featured := byStars[:min(featuredLimit, len(byStars))]

	featuredIDs := make(map[int64]bool, len(featured))
	for _, r := range featured {
		featuredIDs[r.ID] = true
	}
	sort.SliceStable(withStars, func(i, j int) bool {
		return withStars[i].UpdatedAt.After(withStars[j].UpdatedAt)
	})
	recent := make([]model.RepositoryWithStats, 0, min(recentLimit, len(withStars)))
	for _, r := range withStars {
		if len(recent) >= recentLimit {
			break
		}
		if !featuredIDs[r.ID] {
			recent = append(recent, r)
		}
	}
	return &OrgRepoHighlights{Featured: featured, Recent: recent}, nil
}

// TransferOrg transfers ownership of an org from the requesting user to another user.
// The requesting user must be an owner. They are demoted to member; the new user becomes owner.
func (s *OrgService) TransferOrg(ctx context.Context, orgID, requestingUserID int64, newOwnerUsername string) error {
	if !s.IsOwner(ctx, orgID, requestingUserID) {
		return fmt.Errorf("only org owners can transfer ownership")
	}

	newOwner, err := s.users.GetByUsername(ctx, newOwnerUsername)
	if err != nil {
		return fmt.Errorf("user not found: %w", err)
	}
	if newOwner.ID == requestingUserID {
		return fmt.Errorf("new owner must be a different user")
	}

	// Promote new owner (add or update role)
	if _, err := s.orgs.GetMember(ctx, orgID, newOwner.ID); err == nil {
		if err := s.orgs.UpdateMemberRole(ctx, orgID, newOwner.ID, model.OrgRoleOwner); err != nil {
			return fmt.Errorf("promote new owner: %w", err)
		}
	} else {
		if err := s.orgs.AddMember(ctx, orgID, newOwner.ID, model.OrgRoleOwner); err != nil {
			return fmt.Errorf("add new owner: %w", err)
		}
	}

	// The store refuses this if it leaves no owner, as when the new owner's
	// account was deleted in the meantime.
	if err := s.orgs.UpdateMemberRole(ctx, orgID, requestingUserID, model.OrgRoleMember); err != nil {
		return fmt.Errorf("demote old owner: %w", err)
	}
	return nil
}
