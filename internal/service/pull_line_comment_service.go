package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

type PullLineCommentService struct {
	comments *store.PullLineCommentStore
	threads  *store.PullReviewThreadStore
	pulls    *store.PullStore
	repos    *store.RepoStore
	code     *CodeService
	access   repoWriteChecker
	subs     threadAutoSubscriber
	notifs   *NotificationService
}

type repoWriteChecker interface {
	CanWrite(ctx context.Context, repo *model.Repository, userID int64) bool
}

// Starting a pending review takes the write access the Review changes button asks.
func (s *PullLineCommentService) WithWriteAccess(a repoWriteChecker) *PullLineCommentService {
	s.access = a
	return s
}

func (s *PullLineCommentService) WithThreadSubscriptions(t threadAutoSubscriber) *PullLineCommentService {
	s.subs = t
	return s
}

func (s *PullLineCommentService) WithNotifications(n *NotificationService) *PullLineCommentService {
	s.notifs = n
	return s
}

func NewPullLineCommentService(comments *store.PullLineCommentStore, threads *store.PullReviewThreadStore, pulls *store.PullStore, repos *store.RepoStore, code *CodeService) *PullLineCommentService {
	return &PullLineCommentService{comments: comments, threads: threads, pulls: pulls, repos: repos, code: code}
}

var ErrPullNotOpen = errors.New("pull request is not open")

var ErrPendingNotAllowed = errors.New("you need write access to start a review")

var ErrPullIsDraft = errors.New("a draft pull request cannot be reviewed")

// Also returned for a thread on another pull request, or one that holds only another user's pending comments.
var ErrThreadNotFound = errors.New("thread not found")

var ErrThreadPending = errors.New("a thread of pending comments cannot be resolved")

var ErrPendingSuggestion = errors.New("a pending suggestion cannot be applied")

// A non-zero threadID replies to that thread, and path, diffSide and line are ignored.
func (s *PullLineCommentService) Create(ctx context.Context, owner, repoName string, pullNumber int, authorID int64, authorName string, threadID int64, path, diffSide string, line int, body string) (*model.PullLineComment, error) {
	return s.create(ctx, owner, repoName, pullNumber, authorID, authorName, threadID, path, diffSide, line, body, false)
}

// Only the author can see the comment until the review is submitted.
func (s *PullLineCommentService) CreatePending(ctx context.Context, owner, repoName string, pullNumber int, authorID int64, authorName string, threadID int64, path, diffSide string, line int, body string) (*model.PullLineComment, error) {
	return s.create(ctx, owner, repoName, pullNumber, authorID, authorName, threadID, path, diffSide, line, body, true)
}

func (s *PullLineCommentService) create(ctx context.Context, owner, repoName string, pullNumber int, authorID int64, authorName string, threadID int64, path, diffSide string, line int, body string, pending bool) (*model.PullLineComment, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return nil, fmt.Errorf("repo not found: %w", err)
	}
	pr, err := s.pulls.GetByNumber(ctx, repo.ID, pullNumber)
	if err != nil {
		return nil, fmt.Errorf("pull request not found: %w", err)
	}
	if pr.State != model.PRStateOpen {
		return nil, ErrPullNotOpen
	}
	if pending {
		if s.access == nil || !s.access.CanWrite(ctx, repo, authorID) {
			return nil, ErrPendingNotAllowed
		}
		if pr.IsDraft {
			return nil, ErrPullIsDraft
		}
	}
	isSuggestion, suggestionBody := parseSuggestion(body)
	c := &model.PullLineComment{
		PullID:         pr.ID,
		RepoID:         repo.ID,
		AuthorID:       authorID,
		AuthorName:     authorName,
		Body:           body,
		IsSuggestion:   isSuggestion,
		SuggestionBody: suggestionBody,
		StartPending:   pending,
	}
	if threadID != 0 {
		thread, err := s.threads.GetByID(ctx, threadID, authorID)
		if err != nil || thread.PullID != pr.ID {
			return nil, ErrThreadNotFound
		}
		c.ThreadID, c.Path, c.DiffSide, c.Line = thread.ID, thread.Path, thread.DiffSide, thread.Line
	} else {
		if diffSide == "" {
			diffSide = "right"
		}
		if diffSide != "left" && diffSide != "right" {
			return nil, fmt.Errorf("diff_side must be left or right")
		}
		c.Path, c.DiffSide, c.Line = path, diffSide, line
		// A missing anchor is filled in when the Files tab next loads, without moving the thread.
		if blob, err := s.code.PullAnchorBlob(ctx, owner, repoName, pr, path, diffSide); err == nil {
			c.AnchorBlob = blob
		}
	}
	if err := s.comments.Create(ctx, c); err != nil {
		return nil, fmt.Errorf("create line comment: %w", err)
	}
	if !pending {
		autoSubscribe(ctx, s.subs, authorID, repo.ID, model.ThreadKindPull, pr.Number, model.ThreadReasonComment)
		if s.notifs != nil {
			s.notifs.NotifyPRComment(context.WithoutCancel(ctx), *repo, *pr, authorID, authorName)
		}
	}
	return c, nil
}

func parseSuggestion(body string) (isSuggestion bool, suggestionBody string) {
	const open = "```suggestion\n"
	const close = "\n```"
	start := strings.Index(body, open)
	if start == -1 {
		return false, ""
	}
	content := body[start+len(open):]
	end := strings.Index(content, close)
	if end == -1 {
		return false, ""
	}
	return true, content[:end]
}

func WithoutSuggestion(body string) string {
	const open = "```suggestion\n"
	const close = "\n```"
	start := strings.Index(body, open)
	if start == -1 {
		return body
	}
	end := strings.Index(body[start+len(open):], close)
	if end == -1 {
		return body
	}
	return strings.TrimSpace(body[:start] + body[start+len(open)+end+len(close):])
}

// Returns false when the suggestion was already applied.
func (s *PullLineCommentService) MarkApplied(ctx context.Context, id int64, sha string, byID int64, by string) (bool, error) {
	return s.comments.MarkApplied(ctx, id, sha, byID, by)
}

// viewerID is zero for an anonymous viewer.
func (s *PullLineCommentService) ListByPull(ctx context.Context, owner, repoName string, pullNumber int, viewerID int64) ([]model.PullLineComment, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return nil, fmt.Errorf("repo not found: %w", err)
	}
	pr, err := s.pulls.GetByNumber(ctx, repo.ID, pullNumber)
	if err != nil {
		return nil, fmt.Errorf("pull request not found: %w", err)
	}
	return s.comments.ListByPull(ctx, pr.ID, viewerID)
}

// The replies stay; the thread goes with its last comment, which threadDeleted reports. The caller is responsible for
// verifying the user is either the comment author or has write access to the repo.
func (s *PullLineCommentService) Delete(ctx context.Context, owner, repoName string, id, viewerID int64) (threadDeleted bool, err error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return false, fmt.Errorf("repo not found: %w", err)
	}
	return s.comments.Delete(ctx, id, repo.ID, viewerID)
}

func (s *PullLineCommentService) GetThread(ctx context.Context, id, viewerID int64) (*model.PullReviewThread, error) {
	return s.threads.GetByID(ctx, id, viewerID)
}

func (s *PullLineCommentService) ListThreads(ctx context.Context, pullID, viewerID int64) ([]model.PullReviewThread, error) {
	return s.threads.ListByPull(ctx, pullID, viewerID)
}

// Counts only threads that hold a published comment.
func (s *PullLineCommentService) CountUnresolved(ctx context.Context, pullID int64) (int, error) {
	return s.threads.CountUnresolved(ctx, pullID)
}

// Returns the oldest thread CountUnresolved counts, or 0 when there is none.
func (s *PullLineCommentService) FirstUnresolvedThread(ctx context.Context, pullID int64) (int64, error) {
	return s.threads.FirstUnresolved(ctx, pullID)
}

// Refuses a thread that holds only pending comments. The caller verifies the user may see and resolve it.
func (s *PullLineCommentService) Resolve(ctx context.Context, threadID, byID int64, byName string) error {
	if ok, err := s.threads.HasPublishedComment(ctx, threadID); err != nil {
		return err
	} else if !ok {
		return ErrThreadPending
	}
	return s.threads.Resolve(ctx, threadID, byID, byName)
}

// The caller verifies the user may see and reopen it.
func (s *PullLineCommentService) Unresolve(ctx context.Context, threadID int64) error {
	return s.threads.Unresolve(ctx, threadID)
}

func (s *PullLineCommentService) GetComment(ctx context.Context, id, viewerID int64) (*model.PullLineComment, error) {
	return s.comments.GetByID(ctx, id, viewerID)
}

func (s *PullLineCommentService) Update(ctx context.Context, id, callerID int64, body string) (*model.PullLineComment, error) {
	c, err := s.comments.GetByID(ctx, id, callerID)
	if err != nil {
		return nil, fmt.Errorf("line comment not found: %w", err)
	}
	if c.AuthorID != callerID {
		return nil, fmt.Errorf("forbidden")
	}
	isSuggestion, suggestionBody := parseSuggestion(body)
	return s.comments.Update(ctx, id, callerID, body, isSuggestion, suggestionBody)
}
