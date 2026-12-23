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

var ErrLineCommentBodyRequired = errors.New("body is required")

var ErrLineCommentPosition = errors.New("path and a line of 1 or more are required, and a start line must come before it by fewer than 500 lines")

// Every page view renders a suggestion's original lines, so an unbounded range would make one comment slow the page.
const maxCommentLines = 500

func ValidCommentRange(startLine, line int) bool {
	return line >= 1 && startLine >= 0 && startLine <= line && (startLine == 0 || line-startLine < maxCommentLines)
}

const maxLineCommentPath = 4096

var ErrThreadNotFound = errors.New("thread not found")

var ErrThreadPending = errors.New("a thread of pending comments cannot be resolved")

var ErrPendingSuggestion = errors.New("a pending suggestion cannot be applied")

// A non-zero threadID replies to that thread, and the position is ignored. A zero startLine means a
// comment on line alone.
func (s *PullLineCommentService) Create(ctx context.Context, owner, repoName string, pullNumber int, authorID int64, authorName string, threadID int64, path, diffSide string, startLine, line int, body string) (*model.PullLineComment, error) {
	return s.create(ctx, owner, repoName, pullNumber, authorID, authorName, threadID, path, diffSide, startLine, line, body, false, false)
}

func (s *PullLineCommentService) CreatePending(ctx context.Context, owner, repoName string, pullNumber int, authorID int64, authorName string, threadID int64, path, diffSide string, startLine, line int, body string) (*model.PullLineComment, error) {
	return s.create(ctx, owner, repoName, pullNumber, authorID, authorName, threadID, path, diffSide, startLine, line, body, true, false)
}

// CreateResolving replies to a thread and resolves it. The caller verifies the user may.
func (s *PullLineCommentService) CreateResolving(ctx context.Context, owner, repoName string, pullNumber int, authorID int64, authorName string, threadID int64, body string) (*model.PullLineComment, error) {
	if threadID == 0 {
		return nil, ErrResolveNeedsConversation
	}
	return s.create(ctx, owner, repoName, pullNumber, authorID, authorName, threadID, "", "", 0, 0, body, false, true)
}

func (s *PullLineCommentService) create(ctx context.Context, owner, repoName string, pullNumber int, authorID int64, authorName string, threadID int64, path, diffSide string, startLine, line int, body string, pending, resolve bool) (*model.PullLineComment, error) {
	if strings.TrimSpace(body) == "" {
		return nil, ErrLineCommentBodyRequired
	}
	if threadID == 0 && (path == "" || len(path) > maxLineCommentPath) {
		return nil, ErrLineCommentPosition
	}
	if startLine == line {
		startLine = 0
	}
	if threadID == 0 && !ValidCommentRange(startLine, line) {
		return nil, ErrLineCommentPosition
	}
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
		ResolveThread:  resolve,
	}
	if threadID != 0 {
		thread, err := s.threads.GetByID(ctx, threadID, authorID)
		if err != nil || thread.PullID != pr.ID {
			return nil, ErrThreadNotFound
		}
		c.ThreadID, c.Path, c.DiffSide, c.StartLine, c.Line = thread.ID, thread.Path, thread.DiffSide, thread.StartLine, thread.Line
	} else {
		if diffSide == "" {
			diffSide = "right"
		}
		if diffSide != "left" && diffSide != "right" {
			return nil, fmt.Errorf("diff_side must be left or right")
		}
		c.Path, c.DiffSide, c.StartLine, c.Line = path, diffSide, startLine, line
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

// The caller must verify that the user is the comment's author or can write to the repo.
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

func (s *PullLineCommentService) CountUnresolved(ctx context.Context, pullID int64) (int, error) {
	return s.threads.CountUnresolved(ctx, pullID)
}

func (s *PullLineCommentService) FirstUnresolvedThread(ctx context.Context, pullID int64) (int64, error) {
	return s.threads.FirstUnresolved(ctx, pullID)
}

// The caller verifies the user may see and resolve it.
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
