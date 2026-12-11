package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// PullLineCommentService manages line comments and the review threads they belong to.
type PullLineCommentService struct {
	comments *store.PullLineCommentStore
	threads  *store.PullReviewThreadStore
	pulls    *store.PullStore
	repos    *store.RepoStore
	code     *CodeService
}

// NewPullLineCommentService creates a PullLineCommentService backed by the given stores.
func NewPullLineCommentService(comments *store.PullLineCommentStore, threads *store.PullReviewThreadStore, pulls *store.PullStore, repos *store.RepoStore, code *CodeService) *PullLineCommentService {
	return &PullLineCommentService{comments: comments, threads: threads, pulls: pulls, repos: repos, code: code}
}

// ErrPullNotOpen is returned for a comment on a pull request that is closed or merged.
var ErrPullNotOpen = errors.New("pull request is not open")

// Create adds a comment to the open pull request. A non-zero threadID replies to that thread and path, diffSide and
// line are ignored; otherwise it starts a new thread at path, diffSide and line.
func (s *PullLineCommentService) Create(ctx context.Context, owner, repoName string, pullNumber int, authorID int64, authorName string, threadID int64, path, diffSide string, line int, body string) (*model.PullLineComment, error) {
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
	isSuggestion, suggestionBody := parseSuggestion(body)
	c := &model.PullLineComment{
		PullID:         pr.ID,
		RepoID:         repo.ID,
		AuthorID:       authorID,
		AuthorName:     authorName,
		Body:           body,
		IsSuggestion:   isSuggestion,
		SuggestionBody: suggestionBody,
	}
	if threadID != 0 {
		thread, err := s.threads.GetByID(ctx, threadID)
		if err != nil || thread.PullID != pr.ID {
			return nil, fmt.Errorf("thread not found")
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
		if blob, err := s.code.PullAnchorBlob(owner, repoName, pr, path, diffSide); err == nil {
			c.AnchorBlob = blob
		}
	}
	if err := s.comments.Create(ctx, c); err != nil {
		return nil, fmt.Errorf("create line comment: %w", err)
	}
	return c, nil
}

// parseSuggestion detects a ```suggestion fenced block in the body and extracts its content.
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

// WithoutSuggestion returns body with its ```suggestion block removed, for rendering the block separately.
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

// MarkApplied records the commit that applied a suggestion; false means it was already applied.
func (s *PullLineCommentService) MarkApplied(ctx context.Context, id int64, sha string, byID int64, by string) (bool, error) {
	return s.comments.MarkApplied(ctx, id, sha, byID, by)
}

func (s *PullLineCommentService) ListByPull(ctx context.Context, owner, repoName string, pullNumber int) ([]model.PullLineComment, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return nil, fmt.Errorf("repo not found: %w", err)
	}
	pr, err := s.pulls.GetByNumber(ctx, repo.ID, pullNumber)
	if err != nil {
		return nil, fmt.Errorf("pull request not found: %w", err)
	}
	return s.comments.ListByPull(ctx, pr.ID)
}

// Delete removes a line comment and leaves its replies; the thread goes with its last comment, which threadDeleted
// reports. The caller is responsible for verifying the user is either the comment author or has write access to the repo.
func (s *PullLineCommentService) Delete(ctx context.Context, owner, repoName string, id int64) (threadDeleted bool, err error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return false, fmt.Errorf("repo not found: %w", err)
	}
	return s.comments.Delete(ctx, id, repo.ID)
}

// GetThread returns the thread by ID.
func (s *PullLineCommentService) GetThread(ctx context.Context, id int64) (*model.PullReviewThread, error) {
	return s.threads.GetByID(ctx, id)
}

// ListThreads returns the pull request's threads in creation order.
func (s *PullLineCommentService) ListThreads(ctx context.Context, pullID int64) ([]model.PullReviewThread, error) {
	return s.threads.ListByPull(ctx, pullID)
}

// Resolve marks the thread resolved by the user. The caller verifies the user may resolve it.
func (s *PullLineCommentService) Resolve(ctx context.Context, threadID, byID int64, byName string) error {
	return s.threads.Resolve(ctx, threadID, byID, byName)
}

// Unresolve reopens a resolved thread. The caller verifies the user may.
func (s *PullLineCommentService) Unresolve(ctx context.Context, threadID int64) error {
	return s.threads.Unresolve(ctx, threadID)
}

// GetComment returns the raw line comment by ID (for permission checks in handlers).
func (s *PullLineCommentService) GetComment(ctx context.Context, id int64) (*model.PullLineComment, error) {
	return s.comments.GetByID(ctx, id)
}

// Update edits a line comment body. Only the author may edit.
func (s *PullLineCommentService) Update(ctx context.Context, id, callerID int64, body string) (*model.PullLineComment, error) {
	c, err := s.comments.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("line comment not found: %w", err)
	}
	if c.AuthorID != callerID {
		return nil, fmt.Errorf("forbidden")
	}
	isSuggestion, suggestionBody := parseSuggestion(body)
	return s.comments.Update(ctx, id, body, isSuggestion, suggestionBody)
}
