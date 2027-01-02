package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

type EventService struct {
	events *store.EventStore
	users  *store.UserStore
	repos  *store.RepoStore
}

func NewEventService(events *store.EventStore, users *store.UserStore, repos *store.RepoStore) *EventService {
	return &EventService{events: events, users: users, repos: repos}
}

func (s *EventService) Record(ctx context.Context, actorID int64, actorName string, repoID *int64, repoName, ownerName, eventType string, payload map[string]any) {
	s.record(ctx, &model.Event{
		ActorID:   actorID,
		ActorName: actorName,
		RepoID:    repoID,
		RepoName:  repoName,
		OwnerName: ownerName,
		EventType: eventType,
	}, payload)
}

func (s *EventService) RecordAsync(ctx context.Context, actorID int64, actorName string, repoID *int64, repoName, ownerName, eventType string, payload map[string]any) {
	ctx = context.WithoutCancel(ctx)
	concurrency.Go("event.record."+eventType, func() {
		s.Record(ctx, actorID, actorName, repoID, repoName, ownerName, eventType, payload)
	})
}

func (s *EventService) RecordComment(ctx context.Context, repoName, ownerName string, number int, c *model.Comment) {
	kind := "issue"
	if c.PullID != nil {
		kind = "pull"
	}
	s.record(ctx, &model.Event{
		ActorID:   c.AuthorID,
		ActorName: c.AuthorName,
		RepoID:    &c.RepoID,
		RepoName:  repoName,
		OwnerName: ownerName,
		EventType: model.EventComment,
		CommentID: &c.ID,
	}, map[string]any{"number": number, "kind": kind})
}

func (s *EventService) record(ctx context.Context, e *model.Event, payload map[string]any) {
	var err error
	if e.Payload, err = json.Marshal(payload); err != nil {
		e.Payload = []byte("{}")
	}
	if err := s.events.Record(ctx, e); err != nil {
		slog.Warn("event record failed", "event_type", e.EventType, "actor_id", e.ActorID, "error", err)
	}
}

func (s *EventService) RecordPush(ctx context.Context, actorID int64, actorName string, repoID *int64, repoName, ownerName string, summary model.PushSummary) {
	s.record(ctx, &model.Event{
		ActorID:   actorID,
		ActorName: actorName,
		RepoID:    repoID,
		RepoName:  repoName,
		OwnerName: ownerName,
		EventType: model.EventPush,
		CreatedAt: summary.PushedAt,
	}, map[string]any{
		"branch":       summary.Branch,
		"commit_total": summary.CommitTotal,
		"commits":      summary.Commits,
	})
}

func (s *EventService) UnproposedPushes(ctx context.Context, userID int64, since time.Time, limit int) ([]store.PushedBranch, error) {
	return s.events.ListUnproposedPushes(ctx, userID, since, limit)
}

func (s *EventService) Feed(ctx context.Context, userID int, filter string, page, pageSize int) ([]model.Event, error) {
	events, _, err := s.FeedPage(ctx, userID, filter, page, pageSize)
	return events, err
}

func (s *EventService) FeedPage(ctx context.Context, userID int, filter string, page, pageSize int) (events []model.Event, hasMore bool, err error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 30
	}
	limit, offset := pageSize+1, (page-1)*pageSize
	switch filter {
	case "yours":
		events, err = s.events.ListOwnActivity(ctx, int64(userID), limit, offset)
	case "watching":
		events, err = s.events.ListWatching(ctx, int64(userID), limit, offset)
	default:
		events, err = s.events.ListForFeed(ctx, int64(userID), limit, offset)
	}
	if err != nil {
		return nil, false, err
	}
	if len(events) > pageSize {
		return events[:pageSize], true, nil
	}
	return events, false, nil
}

// Keyed "all", "yours", "watching".
func (s *EventService) FeedCounts(ctx context.Context, userID int) (map[string]int, error) {
	return s.events.FeedCounts(ctx, int64(userID))
}

func (s *EventService) RepoActivity(ctx context.Context, owner, repoName string, page, pageSize int) ([]model.Event, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 30
	}
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return nil, fmt.Errorf("repo not found: %w", err)
	}
	if repo.Private {
		return []model.Event{}, nil
	}
	return s.events.ListByRepo(ctx, repo.ID, page, pageSize)
}

func (s *EventService) UserActivity(ctx context.Context, username string, page, pageSize int) ([]model.Event, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 15
	}
	user, err := s.users.GetByUsername(ctx, username)
	if err != nil {
		return nil, fmt.Errorf("user not found: %w", err)
	}
	return s.events.ListByActor(ctx, user.ID, page, pageSize)
}
