package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var ErrItemNotFound = errors.New("there is no such item")

type DeletionService struct {
	deletions *store.DeletionStore
	repos     *RepoService
	backend   storage.Backend
	code      *CodeService
	pulls     *store.PullStore
	stacks    *StackService
	refs      *RefAccessService
	symbols   *SymbolService

	webhooks      *WebhookService
	contributions *ContributionService
	notif         *NotificationService
	queue         *MergeQueueService
}

func NewDeletionService(deletions *store.DeletionStore, repos *RepoService) *DeletionService {
	return &DeletionService{deletions: deletions, repos: repos}
}

// WithBackend must be called before the service handles a request.
func (s *DeletionService) WithBackend(b storage.Backend) *DeletionService {
	s.backend = b
	return s
}

func (s *DeletionService) WithPulls(code *CodeService, pulls *store.PullStore, stacks *StackService, refs *RefAccessService, symbols *SymbolService) *DeletionService {
	s.code, s.pulls, s.stacks, s.refs, s.symbols = code, pulls, stacks, refs, symbols
	return s
}

func (s *DeletionService) WithWebhooks(webhooks *WebhookService) *DeletionService {
	s.webhooks = webhooks
	return s
}

func (s *DeletionService) WithMergeQueue(q *MergeQueueService) *DeletionService {
	s.queue = q
	return s
}

// HasRecord asks without looking at who may know: only Deleted decides what a viewer is told.
func (s *DeletionService) HasRecord(ctx context.Context, owner, repo, kind string, number int) (bool, error) {
	return s.deletions.Has(ctx, owner, repo, kind, number)
}

// Deleted returns what viewer may know of a deleted item, or nil: an item that was hidden is told of to administrators
// alone, and to everyone else it must stay like a number that was never used.
func (s *DeletionService) Deleted(ctx context.Context, repo *model.Repository, viewer *int64, kind string, number int) (*model.DeletedConversation, error) {
	d, err := s.deletions.Get(ctx, repo.ID, kind, number)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	switch {
	case !s.repos.CanRead(ctx, repo, viewer):
		return nil, nil
	case viewer != nil && s.repos.WouldManage(ctx, repo, *viewer):
		return d, nil
	case d.WasHidden:
		return nil, nil
	}
	d.DeletedBy = ""
	return d, nil
}

// Item is an item as its deletion shows it. The caller checks first that the viewer manages the repository, which lets
// them see every item in it.
func (s *DeletionService) Item(ctx context.Context, repo *model.Repository, kind string, number int) (*model.DeletableConversation, error) {
	item, err := s.deletions.Item(ctx, repo.ID, kind, number)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrItemNotFound
	}
	return item, err
}

// Selection returns the items to delete, in the order to delete them in: from the top of a Stack down, so that a whole
// one goes without a branch being rewritten. Items that are gone or in another repository are left out. The
// caller checks first that the viewer manages the repository.
func (s *DeletionService) Selection(ctx context.Context, repo *model.Repository, kind string, ids []int64) ([]model.DeletableConversation, error) {
	switch ids = dedupeIDs(ids); {
	case len(ids) == 0:
		return nil, ErrBulkNoItems
	case len(ids) > MaxBulkItems:
		return nil, ErrBulkTooMany
	}
	return s.deletions.Items(ctx, repo.ID, kind, ids)
}

// Delete removes an item for good. The typed number and the confirmation of identity are the caller's.
func (s *DeletionService) Delete(ctx context.Context, repo *model.Repository, actor CloseActor, kind string, number int) (*model.DeletableConversation, error) {
	if !s.repos.CanManage(ctx, repo, actor.UserID) {
		return nil, ErrForbidden
	}
	// A browser that gives up half-way must not leave the work outside the database to the sweep.
	ctx = context.WithoutCancel(ctx)
	var item *model.DeletableConversation
	var left model.DeletionCleanup
	var err error
	if kind == model.ThreadKindPull {
		item, left, err = s.purgePull(ctx, repo, actor, number)
	} else {
		item, left, err = s.deletions.Purge(ctx, repo.ID, kind, number, actor.UserID)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrItemNotFound
	}
	if err != nil {
		return nil, err
	}
	inRepo, deleted := *repo, *item
	concurrency.Go("webhook.dispatch.deleted", func() { s.webhooks.DispatchDeleted(inRepo, deleted) })
	if item.AskedBy != 0 {
		s.notif.NotifyDeletionDecided(ctx, *repo, model.NotifDeletionApproved, kind, number, item.Hidden, item.AskedBy, actor.UserID)
	}
	if !left.Empty() {
		if err := s.cleanUp(ctx, left); err != nil {
			slog.Warn("deletion: cleanup failed; the sweep will retry", "repo_id", repo.ID, "kind", kind, "number", number, "error", err)
		}
	}
	return item, nil
}

func (s *DeletionService) cleanUp(ctx context.Context, left model.DeletionCleanup) error {
	if len(left.Objects) > 0 && s.backend == nil {
		return ErrStorageUnconfigured
	}
	var failed []error
	for _, key := range left.Objects {
		if err := s.backend.Delete(ctx, key); err != nil {
			failed = append(failed, fmt.Errorf("delete object: %w", err))
		}
	}
	if err := errors.Join(failed...); err != nil {
		return err
	}
	if left.Kind == model.ThreadKindPull {
		if err := s.cleanUpPull(ctx, left); err != nil {
			return err
		}
	}
	return s.deletions.CleanedUp(ctx, left)
}

func (s *DeletionService) Run(ctx context.Context) {
	concurrency.Every(ctx, 10*time.Minute, time.Hour, func(ctx context.Context) {
		if err := s.Sweep(ctx); err != nil {
			slog.Error("deletion sweep failed", "error", err)
		}
	})
}

func (s *DeletionService) Sweep(ctx context.Context) error {
	pending, err := s.deletions.PendingCleanups(ctx)
	if err != nil {
		return err
	}
	var failed []error
	for _, left := range pending {
		if err := s.cleanUp(ctx, left); err != nil {
			failed = append(failed, fmt.Errorf("repository %d, %s %d: %w", left.RepoID, left.Kind, left.Number, err))
		}
	}
	return errors.Join(failed...)
}
