package service

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/adminmode"
	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func (s *RepoService) isOrgOwner(ctx context.Context, orgID, userID int64) bool {
	owner, err := s.checkOrgOwner(ctx, orgID, userID)
	return err == nil && owner
}

func (s *RepoService) checkOrgOwner(ctx context.Context, orgID, userID int64) (bool, error) {
	if orgID == 0 {
		return false, nil
	}
	m, err := s.orgs.GetMember(ctx, orgID, userID)
	if isNoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return m.Role == model.OrgRoleOwner, nil
}

func (s *RepoService) CanRead(ctx context.Context, repo *model.Repository, userID *int64) bool {
	if !repo.Private {
		return true
	}

	if userID == nil {
		return false
	}

	if s.ownsOrdinarily(ctx, repo, *userID) {
		return true
	}

	if role, err := s.repos.EffectiveRole(ctx, repo.ID, *userID); err == nil && role != "" {
		return true
	}

	return jobgrant.CanRead(ctx, repo.ID, *userID) || adminmode.Override(ctx, *userID)
}

// ReadsOrdinarily leaves out admin mode and a Workflow token, for a check about a user who is not the one acting.
func (s *RepoService) ReadsOrdinarily(ctx context.Context, repo *model.Repository, userID int64) bool {
	reads, err := s.checkReadsOrdinarily(ctx, repo, userID)
	return err == nil && reads
}

// checkReadsOrdinarily is ReadsOrdinarily for a caller that must tell "no access" from "couldn't check".
func (s *RepoService) checkReadsOrdinarily(ctx context.Context, repo *model.Repository, userID int64) (bool, error) {
	if !repo.Private {
		return true, nil
	}
	owns, ownsErr := s.checkOwnsOrdinarily(ctx, repo, userID)
	if owns {
		return true, nil
	}
	role, err := s.repos.EffectiveRole(ctx, repo.ID, userID)
	if err == nil && role != "" {
		return true, nil
	}
	return false, cmp.Or(ownsErr, err)
}

func (s *RepoService) CanWrite(ctx context.Context, repo *model.Repository, userID int64) bool {
	return s.writesOrdinarily(ctx, repo, userID) || jobgrant.CanWrite(ctx, repo.ID, userID) || adminmode.Override(ctx, userID)
}

// Doesn't record an admin-mode use, for a page that only shows what the viewer could do.
func (s *RepoService) WouldWrite(ctx context.Context, repo *model.Repository, userID int64) bool {
	return s.writesOrdinarily(ctx, repo, userID) || adminmode.Active(ctx, userID)
}

func (s *RepoService) writesOrdinarily(ctx context.Context, repo *model.Repository, userID int64) bool {
	if s.ownsOrdinarily(ctx, repo, userID) {
		return true
	}
	role, err := s.repos.EffectiveRole(ctx, repo.ID, userID)
	return err == nil && (role == string(model.RoleWriter) || role == string(model.RoleAdmin))
}

// Does not grant transfer, delete or the admin role: use IsOwner for those. Neither asks jobgrant: a Workflow token never
// administers a repository.
func (s *RepoService) CanManage(ctx context.Context, repo *model.Repository, userID int64) bool {
	if s.ownsOrdinarily(ctx, repo, userID) {
		return true
	}
	if role, err := s.repos.EffectiveRole(ctx, repo.ID, userID); err == nil && role == string(model.RoleAdmin) {
		return true
	}
	return adminmode.Override(ctx, userID)
}

func (s *RepoService) managesOrdinarily(ctx context.Context, repo *model.Repository, userID int64) bool {
	return s.CanManage(adminmode.Without(ctx), repo, userID)
}

// Doesn't record an admin-mode use, for a page that only shows what the viewer could do.
func (s *RepoService) WouldManage(ctx context.Context, repo *model.Repository, userID int64) bool {
	if s.ownsOrdinarily(ctx, repo, userID) {
		return true
	}
	if role, err := s.repos.EffectiveRole(ctx, repo.ID, userID); err == nil && role == string(model.RoleAdmin) {
		return true
	}
	return adminmode.Active(ctx, userID)
}

// Leaves out a superadmin passing only through admin mode.
func (s *RepoService) ListManagers(ctx context.Context, repo *model.Repository) ([]int64, error) {
	return s.repos.ListManagerIDs(ctx, repo)
}

// Having created an org repo counts for nothing. Guards destructive operations and granting, changing or removing the
// admin role.
func (s *RepoService) IsOwner(ctx context.Context, repo *model.Repository, userID int64) bool {
	return s.ownsOrdinarily(ctx, repo, userID) || adminmode.Override(ctx, userID)
}

// ownsOrdinarily is IsOwner without admin mode, so the checks built on it ask
// for the override only after every ordinary grant has failed.
func (s *RepoService) ownsOrdinarily(ctx context.Context, repo *model.Repository, userID int64) bool {
	owns, err := s.checkOwnsOrdinarily(ctx, repo, userID)
	return err == nil && owns
}

func (s *RepoService) checkOwnsOrdinarily(ctx context.Context, repo *model.Repository, userID int64) (bool, error) {
	if repo.OrgID != 0 {
		return s.checkOrgOwner(ctx, repo.OrgID, userID)
	}
	return repo.OwnerID == userID, nil
}

func (s *RepoService) ListPermissionsByUser(ctx context.Context, userID int64) ([]model.Permission, error) {
	return s.repos.ListPermissionsByUser(ctx, userID)
}

func (s *RepoService) ListCollaborators(ctx context.Context, repoID int64) ([]model.Permission, error) {
	perms, err := s.repos.ListPermissionsWithUsername(ctx, repoID)
	if err != nil {
		return nil, err
	}
	if perms == nil {
		perms = []model.Permission{}
	}
	return perms, nil
}

func (s *RepoService) ListAssignable(ctx context.Context, repo *model.Repository) ([]model.Permission, error) {
	perms, err := s.repos.ListAssignable(ctx, repo.ID, repo.OrgID)
	if err != nil {
		return nil, err
	}
	if perms == nil {
		perms = []model.Permission{}
	}
	return perms, nil
}

var (
	ErrInvalidCollaboratorRole = errors.New("role must be reader, writer or admin")
	ErrAdminRoleOwnerOnly      = errors.New("only the repository owner can grant, change or remove the admin role")
)

func (s *RepoService) AddCollaborator(ctx context.Context, repo *model.Repository, requestingUserID int64, username string, role string) error {
	switch model.Role(role) {
	case model.RoleReader, model.RoleWriter, model.RoleAdmin:
	default:
		return ErrInvalidCollaboratorRole
	}
	user, err := s.users.GetByUsername(ctx, username)
	if err != nil {
		return fmt.Errorf("user not found: %w", err)
	}
	if err := s.checkAdminRoleChange(ctx, repo, requestingUserID, user.ID, model.Role(role)); err != nil {
		return err
	}
	return s.repos.AddPermission(ctx, repo.ID, user.ID, role)
}

func (s *RepoService) RemoveCollaborator(ctx context.Context, repo *model.Repository, requestingUserID, userID int64) error {
	if err := s.checkAdminRoleChange(ctx, repo, requestingUserID, userID, ""); err != nil {
		return err
	}
	return s.repos.RemovePermission(ctx, repo.ID, userID)
}

// An admin who could appoint admins could plant a second account that outlives their own removal. An empty newRole is a
// removal.
func (s *RepoService) checkAdminRoleChange(ctx context.Context, repo *model.Repository, requestingUserID, userID int64, newRole model.Role) error {
	if s.IsOwner(ctx, repo, requestingUserID) {
		return nil
	}
	if newRole == model.RoleAdmin {
		return ErrAdminRoleOwnerOnly
	}
	current, err := s.repos.GetPermission(ctx, repo.ID, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if model.Role(current) == model.RoleAdmin {
		return ErrAdminRoleOwnerOnly
	}
	return nil
}
