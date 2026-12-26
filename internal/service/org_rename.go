package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var (
	ErrOrgNameUnchanged = errors.New("the organization already has that name")
	ErrOrgChanged       = store.ErrOrgChanged

	ErrOwnerMoveInterrupted = store.ErrOwnerMoveInterrupted
)

func (s *OrgService) RenameOrg(ctx context.Context, org *model.Organization, requesterID int64, newName string) error {
	if !s.IsOwner(ctx, org.ID, requesterID) {
		return fmt.Errorf("only org owners can rename an organization: %w", ErrForbidden)
	}
	if err := ValidateOwnerName(newName); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidOrgName, err)
	}
	if newName == org.Name {
		return ErrOrgNameUnchanged
	}
	if !strings.EqualFold(newName, org.Name) {
		if taken, err := s.users.OwnerNameTaken(ctx, newName); err != nil {
			return err
		} else if taken {
			return ErrOrgNameTaken
		}
	}
	repos, err := s.repos.GetByOrgID(ctx, org.ID)
	if err != nil {
		return err
	}
	for _, r := range repos {
		if s.repo == nil {
			break
		}
		if err := s.repo.checkNotSyncing(ctx, r.ID); err != nil {
			return err
		}
	}

	dirs, err := ownerDirs(s.cfg.ReposRoot, org.Name, newName)
	if err != nil {
		return ErrOrgNameTaken
	}
	return s.orgs.Rename(ctx, org.ID, org.Name, newName, dirs)
}

// An org profile is public, so there is no visibility to check.
func (s *OrgService) ResolveAlias(ctx context.Context, name string) (*model.Organization, error) {
	return s.orgs.ResolveAlias(ctx, name)
}
