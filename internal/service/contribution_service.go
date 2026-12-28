package service

import (
	"context"
	"errors"
	"log/slog"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var (
	ErrBanned                   = errors.New("banned from this repository")
	ErrContributionCheckFailed  = errors.New("internal error checking who can contribute")
	ErrInvalidContributionLevel = errors.New("invalid contribution level")
)

const bannedMessage = "You can't contribute to this repository."

// ContributionRefused's text is shown as it is, on pages and by cz.
type ContributionRefused struct {
	Action model.ContributionAction
	Level  model.ContributionLevel
}

func (e *ContributionRefused) Error() string {
	who := "Only people with write access can "
	if e.Level == model.ContributionApproved {
		who = "Only people with write access and approved contributors can "
	}
	switch e.Action {
	case model.ContributePulls:
		return who + "open pull requests here."
	case model.ContributeIssues:
		return who + "open issues here."
	case model.ContributeDiscussions:
		return who + "start discussions here."
	}
	return who + "comment here."
}

// ContributionRefusal is the sentence for a person refused by a level or a ban, and "" for any other error.
func ContributionRefusal(err error) string {
	var refused *ContributionRefused
	switch {
	case errors.Is(err, ErrBanned):
		return bannedMessage
	case errors.As(err, &refused):
		return refused.Error()
	}
	return ""
}

type ContributionService struct {
	store *store.ContributionStore
	repos *RepoService
}

func NewContributionService(st *store.ContributionStore, repos *RepoService) *ContributionService {
	return &ContributionService{store: st, repos: repos}
}

func (s *ContributionService) Levels(ctx context.Context, repoID int64) (model.ContributionLevels, error) {
	return s.store.Levels(ctx, repoID)
}

func (s *ContributionService) SetLevels(ctx context.Context, repoID int64, l model.ContributionLevels) error {
	if !l.Valid() {
		return ErrInvalidContributionLevel
	}
	return s.store.SaveLevels(ctx, repoID, l)
}

// Check assumes the caller has checked CanRead. own is for commenting on what the user opened, which no level stops.
func (s *ContributionService) Check(ctx context.Context, repo *model.Repository, userID int64, action model.ContributionAction, own bool) error {
	return s.check(ctx, repo, userID, action, own, s.canWrite)
}

// WouldRefuse is Check without recording an admin-mode use, for a page that only shows what the viewer could do.
func (s *ContributionService) WouldRefuse(ctx context.Context, repo *model.Repository, userID int64, action model.ContributionAction, own bool) error {
	return s.check(ctx, repo, userID, action, own, s.wouldWrite)
}

type writeCheck func(ctx context.Context, repo *model.Repository, userID int64) bool

func (s *ContributionService) canWrite(ctx context.Context, repo *model.Repository, userID int64) bool {
	return s.repos.CanWrite(ctx, repo, userID)
}

func (s *ContributionService) wouldWrite(ctx context.Context, repo *model.Repository, userID int64) bool {
	return s.repos.WouldWrite(ctx, repo, userID)
}

func (s *ContributionService) check(ctx context.Context, repo *model.Repository, userID int64, action model.ContributionAction, own bool, writes writeCheck) error {
	// Only a service built by hand in a test has none.
	if s == nil {
		return nil
	}
	st, err := s.store.Standing(ctx, repo.ID, userID)
	if err != nil {
		slog.Error("contribution check failed; refusing", "repo_id", repo.ID, "user_id", userID, "action", action, "error", err)
		return ErrContributionCheckFailed
	}
	if st.Banned {
		// A ban takes the write role away, so only admin mode or a Workflow token gets through here.
		if writes(ctx, repo, userID) {
			return nil
		}
		return ErrBanned
	}
	level := st.Levels.Of(action)
	switch {
	case level == model.ContributionEveryone,
		own && action == model.ContributeComments,
		level == model.ContributionApproved && st.Approved,
		writes(ctx, repo, userID):
		return nil
	}
	return &ContributionRefused{Action: action, Level: level}
}
