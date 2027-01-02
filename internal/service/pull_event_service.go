package service

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

type PullEventService struct {
	events *store.PullEventStore
	queue  *MergeQueueService
}

func NewPullEventService(events *store.PullEventStore) *PullEventService {
	return &PullEventService{events: events}
}

// WithMergeQueue wakes the queue for the events that take a pull request out of it.
func (s *PullEventService) WithMergeQueue(q *MergeQueueService) *PullEventService {
	s.queue = q
	return s
}

// A failed write must not fail the action that triggered it: callers log the returned error and continue.
func (s *PullEventService) Record(ctx context.Context, pullID, actorID int64, actorName, eventType, detail string) error {
	e := &model.PullEvent{
		PullID:    pullID,
		ActorID:   actorID,
		ActorName: actorName,
		Type:      eventType,
		Detail:    detail,
	}
	if err := s.events.Create(ctx, e); err != nil {
		return fmt.Errorf("record pull event %q: %w", eventType, err)
	}
	return nil
}

func (s *PullEventService) RecordBestEffort(ctx context.Context, pr *model.PullRequest, actorID int64, actorName, eventType, detail string) {
	if s == nil {
		return
	}
	if err := s.Record(ctx, pr.ID, actorID, actorName, eventType, detail); err != nil {
		slog.Warn("pull event not recorded; timeline will be incomplete", "pull_id", pr.ID, "pull_number", pr.Number, "type", eventType, "error", err)
	}
	switch eventType {
	case model.PullEventClosed, model.PullEventDrafted, model.PullEventBaseChanged, model.PullEventRestacked, model.PullEventNeedsRestack, model.PullEventStacked:
		s.queue.Wake(pr.RepoID)
	}
}

func (s *PullEventService) ListByPull(ctx context.Context, pullID int64) ([]model.PullEvent, error) {
	return s.events.ListByPull(ctx, pullID)
}

// ListFor is ListByPull without the names of queue branches that the viewer of v can't see.
func (s *PullEventService) ListFor(ctx context.Context, v RefView, pullID int64) ([]model.PullEvent, error) {
	events, err := s.ListByPull(ctx, pullID)
	if err != nil {
		return nil, err
	}
	for i := range events {
		if events[i].Type != model.PullEventQueued {
			continue
		}
		if sees, err := v.SeesBranchName(ctx, events[i].Detail); err != nil {
			return nil, err
		} else if !sees {
			events[i].Detail = ""
		}
	}
	return events, nil
}
