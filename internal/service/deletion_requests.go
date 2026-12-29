package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"unicode/utf8"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// DeletionProblem is a refusal that the person who asked can read.
type DeletionProblem string

func (p DeletionProblem) Error() string { return string(p) }

const (
	ErrDeletionAskedBefore = DeletionProblem("You asked to delete this before.")
	ErrDeletionAsksOff     = DeletionProblem("Only administrators can delete here.")
	ErrDeletionTextTooLong = DeletionProblem("Write 500 characters or fewer.")
	ErrNoDeletionRequest   = DeletionProblem("This request was decided or withdrawn already.")
	ErrDeletesDirectly     = DeletionProblem("You can delete this yourself.")
)

const maxListedRequests = 100

func (s *DeletionService) WithRequests(contributions *ContributionService, notif *NotificationService) *DeletionService {
	s.contributions, s.notif = contributions, notif
	return s
}

// DeletionStanding is what one viewer can do about deleting one item, and what they may know of a request.
type DeletionStanding struct {
	CanDelete bool
	CanAsk    bool
	Request   *model.DeletionRequest
}

func (s *DeletionService) Standing(ctx context.Context, repo *model.Repository, viewer *int64, canManage bool, kind string, number int, authorID int64) (DeletionStanding, error) {
	st := DeletionStanding{CanDelete: canManage}
	if viewer == nil || !canManage && *viewer != authorID {
		return st, nil
	}
	q, err := s.deletions.Request(ctx, repo.ID, kind, number)
	if err != nil {
		return st, err
	}
	if q != nil {
		if canManage && q.State == model.DeletionWaiting || !canManage && q.RequestedBy == *viewer {
			st.Request = q
		}
		return st, nil
	}
	if canManage {
		return st, nil
	}
	levels, err := s.contributions.Levels(ctx, repo.ID)
	if err != nil {
		return st, err
	}
	st.CanAsk = levels.DeletionRequests && s.contributions.WouldBan(ctx, repo, *viewer) == nil
	return st, nil
}

// Askable is the item, if userID opened it, still sees it and may ask. ErrItemNotFound is the answer for one they don't
// see, so that asking tells nobody that it exists.
func (s *DeletionService) Askable(ctx context.Context, repo *model.Repository, userID int64, kind string, number int) (*model.DeletableConversation, error) {
	item, err := s.ownItem(ctx, repo, userID, kind, number)
	if err != nil {
		return nil, err
	}
	if s.repos.CanManage(ctx, repo, userID) {
		return nil, ErrDeletesDirectly
	}
	if err := s.contributions.CheckBan(ctx, repo, userID); err != nil {
		return nil, err
	}
	levels, err := s.contributions.Levels(ctx, repo.ID)
	if err != nil {
		return nil, err
	}
	if !levels.DeletionRequests {
		return nil, ErrDeletionAsksOff
	}
	return item, nil
}

func (s *DeletionService) ownItem(ctx context.Context, repo *model.Repository, userID int64, kind string, number int) (*model.DeletableConversation, error) {
	item, err := s.Item(ctx, repo, kind, number)
	if err != nil {
		return nil, err
	}
	sees, err := s.notif.SeesItem(ctx, repo, userID, kind, number)
	if err != nil {
		return nil, err
	}
	if !sees {
		return nil, ErrItemNotFound
	}
	if item.AuthorID != userID {
		return nil, ErrForbidden
	}
	return item, nil
}

func deletionText(s string) (string, error) {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if utf8.RuneCountInString(s) > model.MaxDeletionTextLen {
		return "", ErrDeletionTextTooLong
	}
	return s, nil
}

func (s *DeletionService) Ask(ctx context.Context, repo *model.Repository, userID int64, username, kind string, number int, reason string) (*model.DeletableConversation, error) {
	item, err := s.Askable(ctx, repo, userID, kind, number)
	if err != nil {
		return nil, err
	}
	if reason, err = deletionText(reason); err != nil {
		return nil, err
	}
	added, err := s.deletions.AddRequest(ctx, &model.DeletionRequest{RepoID: repo.ID, Kind: kind, Number: number, RequestedBy: userID, Reason: reason})
	if err != nil {
		return nil, err
	}
	if !added {
		return nil, ErrDeletionAskedBefore
	}
	s.notif.NotifyDeletionRequested(ctx, *repo, kind, number, userID, username)
	return item, nil
}

// Withdraw asks neither about a ban nor about the setting: taking a request back is always possible.
func (s *DeletionService) Withdraw(ctx context.Context, repo *model.Repository, userID int64, kind string, number int) (*model.DeletableConversation, error) {
	item, err := s.ownItem(ctx, repo, userID, kind, number)
	if err != nil {
		return nil, err
	}
	gone, err := s.deletions.WithdrawRequest(ctx, repo.ID, kind, number, userID)
	if err == nil && !gone {
		err = ErrNoDeletionRequest
	}
	return item, err
}

func (s *DeletionService) Decline(ctx context.Context, repo *model.Repository, userID int64, kind string, number int, answer string) (*model.DeletableConversation, error) {
	if !s.repos.CanManage(ctx, repo, userID) {
		return nil, ErrForbidden
	}
	item, err := s.Item(ctx, repo, kind, number)
	if err != nil {
		return nil, err
	}
	if answer, err = deletionText(answer); err != nil {
		return nil, err
	}
	asked, err := s.deletions.DeclineRequest(ctx, repo.ID, kind, number, userID, answer)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoDeletionRequest
	}
	if err != nil {
		return nil, err
	}
	s.notif.NotifyDeletionDecided(ctx, *repo, model.NotifDeletionDeclined, kind, number, false, asked, userID)
	return item, nil
}

// WaitingRequest is for people who manage the repository: it holds the reason.
func (s *DeletionService) WaitingRequest(ctx context.Context, repo *model.Repository, kind string, number int) (*model.DeletionRequest, error) {
	q, err := s.deletions.Request(ctx, repo.ID, kind, number)
	if err == nil && (q == nil || q.State != model.DeletionWaiting) {
		return nil, ErrNoDeletionRequest
	}
	return q, err
}

func (s *DeletionService) WaitingRequests(ctx context.Context, repo *model.Repository) ([]model.DeletionRequest, int, error) {
	return s.deletions.WaitingRequests(ctx, repo.ID, maxListedRequests)
}

var itemLists = map[string]string{model.ThreadKindIssue: "issues", model.ThreadKindPull: "pulls", model.ThreadKindDiscussion: "discussions"}

func ItemURL(owner, repo, kind string, number int) string {
	return fmt.Sprintf("/%s/%s/%s/%d", owner, repo, itemLists[kind], number)
}

func ItemNoun(kind string) string { return mentionThreadKind(kind) }

func (s *NotificationService) SeesItem(ctx context.Context, repo *model.Repository, userID int64, kind string, number int) (bool, error) {
	if !s.repos.CanRead(ctx, repo, &userID) {
		return false, nil
	}
	return s.notifs.SubjectVisible(ctx, &model.Notification{UserID: userID, RepoID: repo.ID, SubjectKind: kind, SubjectID: int64(number)})
}

func (s *NotificationService) NotifyDeletionRequested(ctx context.Context, repo model.Repository, kind string, number int, actorID int64, actorName string) {
	managers, err := s.repos.ListManagers(ctx, &repo)
	if err != nil {
		slog.Error("NotifyDeletionRequested: failed to list repo admins", "repo_id", repo.ID, "error", err)
		return
	}
	n := deletionNotice(repo, model.NotifDeletionRequested, kind, number)
	n.ActorID, n.ActorName, n.SubjectKind = actorID, actorName, kind
	s.notifySystem(ctx, &repo, n, managers, actorID)
}

// NotifyDeletionDecided tells the author without saying who decided. It sets no SubjectKind: a notification that names
// the item goes with it.
func (s *NotificationService) NotifyDeletionDecided(ctx context.Context, repo model.Repository, typ model.NotificationType, kind string, number int, hidden bool, authorID, decidedBy int64) {
	n := deletionNotice(repo, typ, kind, number)
	if hidden {
		// The address of a hidden item answers the author like a number that was never used.
		n.SubjectURL = fmt.Sprintf("/%s/%s/%s", repo.OwnerName, repo.Name, itemLists[kind])
	}
	s.notifySystem(ctx, &repo, n, []int64{authorID}, decidedBy)
}

// deletionNotice takes no title: a message must not repeat what somebody wants deleted.
func deletionNotice(repo model.Repository, typ model.NotificationType, kind string, number int) model.Notification {
	return model.Notification{
		Type: typ, RepoID: repo.ID, RepoName: repo.Name, OwnerName: repo.OwnerName, SubjectID: int64(number),
		SubjectURL:   ItemURL(repo.OwnerName, repo.Name, kind, number),
		SubjectTitle: fmt.Sprintf("%s #%d", mentionThreadKind(kind), number),
	}
}
