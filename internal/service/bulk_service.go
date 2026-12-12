package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// MaxBulkItems bounds one bulk request; a list page holds 25 rows.
const MaxBulkItems = 100

type BulkKind string

const (
	BulkIssues BulkKind = "issues"
	BulkPulls  BulkKind = "pulls"
)

type BulkAction string

const (
	BulkClose       BulkAction = "close"
	BulkReopen      BulkAction = "reopen"
	BulkAddLabel    BulkAction = "add_label"
	BulkRemoveLabel BulkAction = "remove_label"
	BulkAssign      BulkAction = "assign"
	BulkUnassign    BulkAction = "unassign"
	BulkMilestone   BulkAction = "milestone"
)

var (
	ErrBulkForbidden = errors.New("not allowed to change this repository's issues and pull requests")
	ErrBulkNoItems   = errors.New("select at least one item")
	ErrBulkTooMany   = fmt.Errorf("select at most %d items at a time", MaxBulkItems)
	ErrBulkInvalid   = errors.New("invalid bulk action")

	errBulkNotInRepo = errors.New("not in this repository")
)

// BulkRequest names the items by database id; the action's own argument is the one field it needs.
type BulkRequest struct {
	Kind   BulkKind
	Action BulkAction
	IDs    []int64
	// LabelID is the label of add_label and remove_label.
	LabelID int64
	// Username is the user of assign and unassign.
	Username string
	// MilestoneID is the milestone of milestone; nil clears it.
	MilestoneID *int64
}

type BulkItemResult struct {
	ID     int64
	Number int
	// Err is nil when the item was updated; otherwise why it was skipped.
	Err error
}

type BulkResult struct {
	Updated int
	Skipped int
	Items   []BulkItemResult
}

type BulkActor struct {
	UserID   int64
	Username string
}

// BulkService applies one action to many issues or pull requests of a repository by calling the same service methods
// the single-item routes call, plus the webhook, notification, audit and timeline steps their handlers add.
type BulkService struct {
	repos       *RepoService
	issueStore  *store.IssueStore
	pullStore   *store.PullStore
	issues      *IssueService
	pulls       *PullService
	labels      *LabelService
	assignees   *AssigneeService
	milestones  *MilestoneService
	pullEvents  *PullEventService
	webhooks    *WebhookService
	notifs      *NotificationService
	activityLog *EventService
}

func NewBulkService(repos *RepoService, issueStore *store.IssueStore, pullStore *store.PullStore, issues *IssueService, pulls *PullService, labels *LabelService, assignees *AssigneeService, milestones *MilestoneService, pullEvents *PullEventService) *BulkService {
	return &BulkService{repos: repos, issueStore: issueStore, pullStore: pullStore, issues: issues, pulls: pulls, labels: labels, assignees: assignees, milestones: milestones, pullEvents: pullEvents}
}

// WithSideEffects sets the fan-out a state change triggers; any may be nil.
func (s *BulkService) WithSideEffects(webhooks *WebhookService, notifs *NotificationService, activityLog *EventService) *BulkService {
	s.webhooks, s.notifs, s.activityLog = webhooks, notifs, activityLog
	return s
}

// Apply runs req over the items of repo. The actor needs write access to the repository, which every item must belong
// to; an item outside it, or one the action can't change, is skipped and the rest still apply.
func (s *BulkService) Apply(ctx context.Context, repo *model.Repository, actor BulkActor, req BulkRequest) (BulkResult, error) {
	ids := dedupeIDs(req.IDs)
	switch {
	case len(ids) == 0:
		return BulkResult{}, ErrBulkNoItems
	case len(ids) > MaxBulkItems:
		return BulkResult{}, ErrBulkTooMany
	}
	if req.Kind != BulkIssues && req.Kind != BulkPulls {
		return BulkResult{}, ErrBulkInvalid
	}
	// Every item is in repo (checked per item below), so one repo-level check covers them all.
	if !s.repos.CanWrite(ctx, repo, actor.UserID) {
		return BulkResult{}, ErrBulkForbidden
	}
	req.Username = strings.TrimSpace(req.Username)
	var labelName string
	switch req.Action {
	case BulkClose, BulkReopen, BulkMilestone:
	case BulkAddLabel, BulkRemoveLabel:
		labels, err := s.labels.ListByRepo(ctx, repo.OwnerName, repo.Name)
		if err != nil {
			return BulkResult{}, err
		}
		for _, l := range labels {
			if l.ID == req.LabelID {
				labelName = l.Name
			}
		}
		if labelName == "" {
			return BulkResult{}, fmt.Errorf("%w: unknown label", ErrBulkInvalid)
		}
	case BulkAssign, BulkUnassign:
		if req.Username == "" {
			return BulkResult{}, fmt.Errorf("%w: username required", ErrBulkInvalid)
		}
	default:
		return BulkResult{}, ErrBulkInvalid
	}

	res := BulkResult{Items: make([]BulkItemResult, 0, len(ids))}
	for _, id := range ids {
		var item BulkItemResult
		if req.Kind == BulkIssues {
			item = s.applyIssue(ctx, repo, actor, req, id)
		} else {
			item = s.applyPull(ctx, repo, actor, req, id, labelName)
		}
		if item.Err != nil {
			res.Skipped++
		} else {
			res.Updated++
		}
		res.Items = append(res.Items, item)
	}
	return res, nil
}

func dedupeIDs(ids []int64) []int64 {
	seen := make(map[int64]bool, len(ids))
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func (s *BulkService) applyIssue(ctx context.Context, repo *model.Repository, actor BulkActor, req BulkRequest, id int64) BulkItemResult {
	issue, err := s.issueStore.GetByID(ctx, id)
	if err != nil || issue.RepoID != repo.ID {
		return BulkItemResult{ID: id, Err: errBulkNotInRepo}
	}
	out := BulkItemResult{ID: id, Number: issue.Number}
	owner, name, n := repo.OwnerName, repo.Name, issue.Number
	switch req.Action {
	case BulkClose, BulkReopen:
		want := model.IssueStateClosed
		if req.Action == BulkReopen {
			want = model.IssueStateOpen
		}
		if issue.State == want {
			out.Err = fmt.Errorf("already %s", want)
			return out
		}
		updated, err := s.issues.SetState(ctx, owner, name, n, want, actor.UserID, actor.Username)
		if err != nil {
			out.Err = err
			return out
		}
		s.issueStateChanged(ctx, repo, actor, updated)
	case BulkAddLabel:
		out.Err = s.labels.AddToIssue(ctx, owner, name, n, req.LabelID)
	case BulkRemoveLabel:
		out.Err = s.labels.RemoveFromIssue(ctx, owner, name, n, req.LabelID)
	case BulkAssign:
		out.Err = s.assignees.AddToIssue(ctx, owner, name, n, req.Username, actor.UserID, actor.Username)
	case BulkUnassign:
		out.Err = s.assignees.RemoveFromIssue(ctx, owner, name, n, req.Username)
	case BulkMilestone:
		out.Err = s.milestones.SetIssue(ctx, issue.ID, req.MilestoneID)
	}
	return out
}

func (s *BulkService) applyPull(ctx context.Context, repo *model.Repository, actor BulkActor, req BulkRequest, id int64, labelName string) BulkItemResult {
	pr, err := s.pullStore.GetByID(ctx, id)
	if err != nil || pr.RepoID != repo.ID {
		return BulkItemResult{ID: id, Err: errBulkNotInRepo}
	}
	out := BulkItemResult{ID: id, Number: pr.Number}
	owner, name, n := repo.OwnerName, repo.Name, pr.Number
	switch req.Action {
	case BulkClose, BulkReopen:
		want, event := model.PRStateClosed, model.PullEventClosed
		if req.Action == BulkReopen {
			want, event = model.PRStateOpen, model.PullEventReopened
		}
		if pr.State == want {
			out.Err = fmt.Errorf("already %s", want)
			return out
		}
		updated, err := s.pulls.SetState(ctx, owner, name, n, want)
		if err != nil {
			out.Err = err
			return out
		}
		s.recordPullEvent(ctx, updated, actor, event, "")
		s.pullStateChanged(ctx, repo, actor, updated, string(want))
	case BulkAddLabel:
		if out.Err = s.labels.AddToPull(ctx, owner, name, n, req.LabelID); out.Err == nil {
			s.recordPullEvent(ctx, pr, actor, model.PullEventLabeled, labelName)
		}
	case BulkRemoveLabel:
		if out.Err = s.labels.RemoveFromPull(ctx, owner, name, n, req.LabelID); out.Err == nil {
			s.recordPullEvent(ctx, pr, actor, model.PullEventUnlabeled, labelName)
		}
	case BulkAssign:
		if out.Err = s.assignees.AddToPull(ctx, owner, name, n, req.Username, actor.UserID, actor.Username); out.Err == nil {
			s.recordPullEvent(ctx, pr, actor, model.PullEventAssigned, req.Username)
		}
	case BulkUnassign:
		if out.Err = s.assignees.RemoveFromPull(ctx, owner, name, n, req.Username); out.Err == nil {
			s.recordPullEvent(ctx, pr, actor, model.PullEventUnassigned, req.Username)
		}
	case BulkMilestone:
		out.Err = s.milestones.SetPull(ctx, pr.ID, req.MilestoneID)
	}
	return out
}

func (s *BulkService) recordPullEvent(ctx context.Context, pr *model.PullRequest, actor BulkActor, eventType, detail string) {
	if err := s.pullEvents.Record(ctx, pr.ID, actor.UserID, actor.Username, eventType, detail); err != nil {
		slog.Warn("bulk: pull event not recorded; timeline will be incomplete", "pull_id", pr.ID, "type", eventType, "error", err)
	}
}

func (s *BulkService) issueStateChanged(ctx context.Context, repo *model.Repository, actor BulkActor, issue *model.Issue) {
	if s.webhooks != nil {
		go s.webhooks.Dispatch(repo.ID, "issues", s.webhooks.IssuePayload(string(issue.State), *repo, *issue))
	}
	if s.notifs != nil {
		go s.notifs.NotifyIssueStateChange(context.WithoutCancel(ctx), *repo, *issue, actor.UserID, actor.Username)
	}
	if s.activityLog != nil && issue.State == model.IssueStateClosed {
		repoID := repo.ID
		go s.activityLog.Record(context.Background(), actor.UserID, actor.Username, &repoID, repo.Name, repo.OwnerName, model.EventIssueClosed, map[string]any{"number": issue.Number})
	}
}

func (s *BulkService) pullStateChanged(ctx context.Context, repo *model.Repository, actor BulkActor, pr *model.PullRequest, action string) {
	if s.webhooks != nil {
		go s.webhooks.Dispatch(repo.ID, "pull_request", s.webhooks.PullPayload(action, *repo, *pr))
	}
	if s.notifs != nil {
		go s.notifs.NotifyPRStateChange(context.WithoutCancel(ctx), *repo, *pr, actor.UserID, actor.Username)
	}
	if s.activityLog != nil && pr.State == model.PRStateClosed {
		repoID := repo.ID
		go s.activityLog.Record(context.Background(), actor.UserID, actor.Username, &repoID, repo.Name, repo.OwnerName, model.EventPRClosed, map[string]any{"number": pr.Number})
	}
}
