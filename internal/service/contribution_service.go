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

// Check assumes the caller has checked CanRead.
func (s *ContributionService) Check(ctx context.Context, repo *model.Repository, userID int64, action model.ContributionAction) error {
	return s.check(ctx, repo, userID, action, nil, true)
}

// CheckComment assumes the caller has looked up the subject as this user. No level stops people commenting on what they
// opened.
func (s *ContributionService) CheckComment(ctx context.Context, repo *model.Repository, userID int64, on model.CommentSubject) error {
	return s.check(ctx, repo, userID, model.ContributeComments, &on, true)
}

// WouldRefuse is Check without recording an admin-mode use, for a page that only shows what the viewer could do.
func (s *ContributionService) WouldRefuse(ctx context.Context, repo *model.Repository, userID int64, action model.ContributionAction) error {
	return s.check(ctx, repo, userID, action, nil, false)
}

func (s *ContributionService) WouldRefuseComment(ctx context.Context, repo *model.Repository, userID int64, on model.CommentSubject) error {
	return s.check(ctx, repo, userID, model.ContributeComments, &on, false)
}

func (s *ContributionService) check(ctx context.Context, repo *model.Repository, userID int64, action model.ContributionAction, on *model.CommentSubject, record bool) error {
	// Only a service built by hand in a test has none.
	if s == nil {
		return nil
	}
	writes := func() bool {
		if record {
			return s.repos.CanWrite(ctx, repo, userID)
		}
		return s.repos.WouldWrite(ctx, repo, userID)
	}
	failed := func(err error) error {
		slog.Error("contribution check failed; refusing", "repo_id", repo.ID, "user_id", userID, "action", action, "error", err)
		return ErrContributionCheckFailed
	}
	st, err := s.store.Standing(ctx, repo.ID, userID)
	if err != nil {
		return failed(err)
	}
	if st.Banned {
		// A ban takes the write role away, so only admin mode or a Workflow token gets through here.
		if writes() {
			return nil
		}
		return ErrBanned
	}
	level := st.Levels.Of(action)
	if level == model.ContributionEveryone || level == model.ContributionApproved && st.Approved {
		return nil
	}
	if on != nil {
		if opened, err := s.store.Opened(ctx, *on, userID); err != nil {
			return failed(err)
		} else if opened {
			return nil
		}
	}
	if writes() {
		return nil
	}
	return &ContributionRefused{Action: action, Level: level}
}
