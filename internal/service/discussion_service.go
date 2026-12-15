package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// MaxTitleLen caps the size of any user-supplied issue/PR/discussion title.
// Enforced at the service layer so all callers (forms, JSON API, inline edit)
// get the same bound regardless of which handler fronts the call.
const MaxTitleLen = 256

// ErrTitleTooLong is returned when a title exceeds MaxTitleLen.
var ErrTitleTooLong = errors.New("title is too long")

// ErrTitleRequired is returned when an issue title is empty after trimming.
var ErrTitleRequired = errors.New("title is required")

// ErrUnknownDiscussionCategory is returned when a discussion names a category
// that doesn't exist.
var ErrUnknownDiscussionCategory = store.ErrUnknownDiscussionCategory

// DiscussionService manages repository discussions, replies, and categories.
type DiscussionService struct {
	discussions *store.DiscussionStore
	repos       *store.RepoStore
	threads     threadAutoSubscriber
}

// NewDiscussionService creates a DiscussionService backed by the given stores.
func NewDiscussionService(discussions *store.DiscussionStore, repos *store.RepoStore) *DiscussionService {
	return &DiscussionService{discussions: discussions, repos: repos}
}

// WithThreadSubscriptions makes participation subscribe the user to the thread.
func (s *DiscussionService) WithThreadSubscriptions(t threadAutoSubscriber) *DiscussionService {
	s.threads = t
	return s
}

func (s *DiscussionService) ListCategories(ctx context.Context) ([]model.DiscussionCategory, error) {
	return s.discussions.ListCategories(ctx)
}

func (s *DiscussionService) GetCategory(ctx context.Context, id int64) (*model.DiscussionCategory, error) {
	return s.discussions.GetCategory(ctx, id)
}

func (s *DiscussionService) CountByRepo(ctx context.Context, repoID int64) (int, error) {
	return s.discussions.CountByRepo(ctx, repoID)
}

func (s *DiscussionService) ListPage(ctx context.Context, repoID int64, f store.DiscussionListFilter) ([]model.Discussion, int, error) {
	return s.discussions.ListPage(ctx, repoID, f)
}

func (s *DiscussionService) Authors(ctx context.Context, repoID int64) ([]string, error) {
	return s.discussions.Authors(ctx, repoID)
}

func (s *DiscussionService) Counts(ctx context.Context, repoID int64) (store.DiscussionCounts, error) {
	return s.discussions.Counts(ctx, repoID)
}

func (s *DiscussionService) ReplyStats(ctx context.Context, discussionIDs []int64) (map[int64]int, map[int64][]string, error) {
	return s.discussions.ReplyStats(ctx, discussionIDs)
}

func (s *DiscussionService) Get(ctx context.Context, owner, repoName string, number int) (*model.Discussion, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return nil, fmt.Errorf("repo not found: %w", err)
	}
	d, err := s.discussions.GetByNumber(ctx, repo.ID, number)
	if err != nil {
		return nil, err
	}
	if d == nil {
		return nil, fmt.Errorf("discussion not found")
	}
	return d, nil
}

func (s *DiscussionService) Create(ctx context.Context, owner, repoName string, authorID int64, authorName string, categoryID int64, title, body string) (*model.Discussion, error) {
	if title == "" {
		return nil, fmt.Errorf("title is required")
	}
	if len(title) > MaxTitleLen {
		return nil, ErrTitleTooLong
	}
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return nil, fmt.Errorf("repo not found: %w", err)
	}
	d := &model.Discussion{
		RepoID:     repo.ID,
		CategoryID: categoryID,
		Title:      title,
		Body:       body,
		AuthorID:   authorID,
		AuthorName: authorName,
	}
	if err := s.discussions.Create(ctx, d); err != nil {
		return nil, fmt.Errorf("create discussion: %w", err)
	}
	autoSubscribe(ctx, s.threads, authorID, repo.ID, model.ThreadKindDiscussion, d.Number, model.ThreadReasonAuthor)
	return d, nil
}

// ErrInvalidReplyParent is returned for a parent_id that names no reply of the discussion.
var ErrInvalidReplyParent = errors.New("parent_id must name a reply in this discussion")

// ErrReplyBodyRequired is returned for a reply with an empty body.
var ErrReplyBodyRequired = errors.New("body is required")

// ErrAnswerNotInDiscussion is returned when the answer names no reply of the discussion.
var ErrAnswerNotInDiscussion = errors.New("reply does not belong to this discussion")

// ErrNestedAnswer is returned when a reply to a reply is marked as the answer: a thread is read from its root.
var ErrNestedAnswer = errors.New("only a top-level reply can be the answer")

// CreateReply posts a reply to parentID when set. It is stored under parentID's thread root, so threads are one level
// deep, with parentID kept as its reply_to_id.
func (s *DiscussionService) CreateReply(ctx context.Context, d model.Discussion, authorID int64, authorName, body string, parentID *int64) (*model.DiscussionReply, error) {
	if body == "" {
		return nil, ErrReplyBodyRequired
	}
	r := &model.DiscussionReply{
		DiscussionID: d.ID,
		AuthorID:     authorID,
		AuthorName:   authorName,
		Body:         body,
	}
	if parentID != nil {
		parent, err := s.discussions.GetReply(ctx, *parentID)
		if err != nil {
			return nil, err
		}
		if parent == nil || parent.DiscussionID != d.ID {
			return nil, ErrInvalidReplyParent
		}
		root := parent.ID
		if parent.ParentID.Valid {
			root = parent.ParentID.Int64
		}
		r.ParentID = sql.NullInt64{Int64: root, Valid: true}
		r.ReplyToID = sql.NullInt64{Int64: parent.ID, Valid: true}
	}
	if err := s.discussions.CreateReply(ctx, r); err != nil {
		return nil, fmt.Errorf("create reply: %w", err)
	}
	autoSubscribe(ctx, s.threads, authorID, d.RepoID, model.ThreadKindDiscussion, d.Number, model.ThreadReasonComment)
	return r, nil
}

func (s *DiscussionService) ListReplies(ctx context.Context, discussionID int64) ([]model.DiscussionReply, error) {
	return s.discussions.ListReplies(ctx, discussionID)
}

// SetAnswer marks replyID as the answer, or clears it when nil. Only a top-level reply can be the answer.
func (s *DiscussionService) SetAnswer(ctx context.Context, discussionID int64, replyID *int64) error {
	if replyID != nil {
		reply, err := s.discussions.GetReply(ctx, *replyID)
		if err != nil {
			return err
		}
		if reply == nil || reply.DiscussionID != discussionID {
			return ErrAnswerNotInDiscussion
		}
		if reply.ParentID.Valid {
			return ErrNestedAnswer
		}
	}
	return s.discussions.SetAnswer(ctx, discussionID, replyID)
}

func (s *DiscussionService) Lock(ctx context.Context, discussionID int64, locked bool) error {
	return s.discussions.LockDiscussion(ctx, discussionID, locked)
}

func (s *DiscussionService) UpdateContent(ctx context.Context, discussionID int64, title, body string) error {
	if title == "" {
		return fmt.Errorf("title is required")
	}
	if len(title) > MaxTitleLen {
		return ErrTitleTooLong
	}
	return s.discussions.UpdateContent(ctx, discussionID, title, body)
}

func (s *DiscussionService) SetCategory(ctx context.Context, discussionID, categoryID int64) error {
	return s.discussions.SetCategory(ctx, discussionID, categoryID)
}

func (s *DiscussionService) DeleteReply(ctx context.Context, id, discussionID int64) error {
	return s.discussions.DeleteReply(ctx, id, discussionID)
}
