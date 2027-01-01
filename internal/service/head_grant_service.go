package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/adminmode"
	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var (
	ErrNoHeadGrant      = errors.New("you may push only to the branch of a pull request that allows edits by maintainers")
	ErrHeadGrantCIFiles = errors.New("edits by maintainers can't change the workflow or action files of a fork, unless they become the same as on the base branch")
	errHeadGrantCheck   = errors.New("could not check whether the pull request allows edits by maintainers; try again")

	ErrMaintainerEditsForbidden = errors.New("only somebody who can manage the fork can allow edits by maintainers, with a token that can write to the fork")
	ErrMaintainerEditsNotFork   = errors.New("only an open pull request from a fork can allow edits by maintainers")
	ErrMaintainerEditsDefault   = errors.New("a pull request from the fork's default branch can't allow edits by maintainers; open it from another branch")
)

func isHeadGrantRefusal(err error) bool {
	return errors.Is(err, ErrNoHeadGrant) || errors.Is(err, ErrHeadGrantCIFiles) || errors.Is(err, errHeadGrantCheck)
}

// HeadGrant is why somebody without a role on a fork may move one branch of it.
type HeadGrant struct {
	Pull *model.PullRequest
	Base *model.Repository
}

// HeadGrantService answers who may push to the head branch of a fork's pull request because it allows edits by
// maintainers.
//
// DECISION(head-grant): RepoService.CanWrite must not ask this service. CanWrite also guards the settings, secrets, tags,
// releases and every other branch of the fork. Remove only if the grant gives all of that.
type HeadGrantService struct {
	pulls  *store.PullStore
	repos  *RepoService
	access *RefAccessService
	code   *CodeService
	events *PullEventService
	audit  *AuditService
}

func NewHeadGrantService(pulls *store.PullStore, repos *RepoService, access *RefAccessService, code *CodeService, events *PullEventService, audit *AuditService) *HeadGrantService {
	return &HeadGrantService{pulls: pulls, repos: repos, access: access, code: code, events: events, audit: audit}
}

// find returns every pull request that lets userID push to branch of fork, or to any branch when it is empty.
func (s *HeadGrantService) find(ctx context.Context, fork *model.Repository, branch string, userID int64) ([]HeadGrant, error) {
	if s == nil || userID == 0 || jobgrant.Present(ctx) {
		return nil, nil
	}
	ctx = adminmode.Without(ctx)
	pulls, err := s.pulls.ListMaintainerEdits(ctx, fork.ID, branch, userID)
	if err != nil || len(pulls) == 0 {
		return nil, err
	}
	// The caller's copy may be from before a transfer.
	if fork, err = s.repos.GetByID(ctx, fork.ID); err != nil {
		return nil, err
	}
	var out []HeadGrant
	for i := range pulls {
		pr := &pulls[i]
		if !s.repos.managesOrdinarily(ctx, fork, *pr.MaintainerEditsBy) {
			continue
		}
		base, err := s.repos.GetByID(ctx, pr.RepoID)
		if err != nil {
			return nil, err
		}
		if !s.repos.writesOrdinarily(ctx, base, userID) {
			continue
		}
		if sees, err := s.access.SeesPull(ctx, pr, &userID); err != nil {
			return nil, err
		} else if !sees {
			continue
		}
		if s.code.RefHash(ctx, FullView(fork), plumbing.NewBranchReferenceName(pr.HeadBranch)) == "" {
			continue
		}
		out = append(out, HeadGrant{Pull: pr, Base: base})
	}
	return out, nil
}

// Holds answers whether userID may push to branch of fork by a grant.
func (s *HeadGrantService) Holds(ctx context.Context, fork *model.Repository, branch string, userID int64) (bool, error) {
	if branch == "" {
		return false, nil
	}
	grants, err := s.find(ctx, fork, branch, userID)
	return len(grants) > 0, err
}

// Any answers whether userID may push to some branch of fork by a grant. It logs a failure and answers no.
func (s *HeadGrantService) Any(ctx context.Context, fork *model.Repository, userID int64) bool {
	grants, err := s.find(ctx, fork, "", userID)
	if err != nil {
		slog.Error("maintainer edits: grants unavailable", "repo_id", fork.ID, "error", err)
	}
	return err == nil && len(grants) > 0
}

// TransportView is what git shows userID of fork: what RefAccessService.View does for a reader, and only the branches they
// may push to by a grant for anybody else.
func (s *HeadGrantService) TransportView(ctx context.Context, fork *model.Repository, userID int64) (RefView, error) {
	if s.repos.CanRead(ctx, fork, &userID) {
		return s.access.View(ctx, fork, &userID)
	}
	grants, err := s.find(ctx, fork, "", userID)
	if err != nil {
		return RefView{}, err
	}
	only := map[string]bool{}
	for _, g := range grants {
		only[g.Pull.HeadBranch] = true
	}
	return RefView{repo: fork, viewer: &userID, limits: &refLimits{svc: s.access, only: only}}, nil
}

// Check answers ErrNoHeadGrant unless the grant holds now for exactly this update. It wants the new commits in git.
func (s *HeadGrantService) Check(ctx context.Context, fork *model.Repository, git *gogit.Repository, userID int64, cmd *packp.Command) (*HeadGrant, error) {
	if !cmd.Name.IsBranch() || cmd.Action() != packp.Update {
		return nil, ErrNoHeadGrant
	}
	grants, err := s.find(ctx, fork, cmd.Name.Short(), userID)
	if err != nil {
		slog.Error("maintainer edits: grants unavailable", "repo_id", fork.ID, "error", err)
		return nil, errHeadGrantCheck
	}
	if len(grants) == 0 {
		return nil, ErrNoHeadGrant
	}
	if err := s.checkCIFiles(ctx, git, grants, cmd.Old, cmd.New); err != nil {
		if !errors.Is(err, ErrHeadGrantCIFiles) {
			slog.Error("maintainer edits: workflow files unavailable", "repo_id", fork.ID, "error", err)
			return nil, errHeadGrantCheck
		}
		return nil, err
	}
	// Before the branch moves, so that no pull request can be opened from the commit first.
	if err := s.pulls.RecordMaintainerCommit(ctx, fork.ID, cmd.New.String()); err != nil {
		slog.Error("maintainer edits: commit not recorded", "repo_id", fork.ID, "error", err)
		return nil, errHeadGrantCheck
	}
	return &grants[0], nil
}

// checkCIFiles keeps a maintainer's workflow out of the fork, where the author's next push would run it with the fork's
// secrets.
func (s *HeadGrantService) checkCIFiles(ctx context.Context, git *gogit.Repository, grants []HeadGrant, old, new plumbing.Hash) error {
	changed, err := workflowFilesDiffer(git, old, new)
	if err != nil || !changed {
		return err
	}
	for _, g := range grants {
		base, err := s.code.openRepo(ctx, g.Base.OwnerName, g.Base.Name)
		if err != nil {
			return err
		}
		tip, err := base.Reference(plumbing.NewBranchReferenceName(g.Pull.BaseBranch), true)
		if errors.Is(err, plumbing.ErrReferenceNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		both, err := withFallbackObjects(git, base)
		if err != nil {
			return err
		}
		if differ, err := workflowFilesDiffer(both, tip.Hash(), new); err != nil {
			return err
		} else if !differ {
			return nil
		}
	}
	return ErrHeadGrantCIFiles
}

// Pushed records in the fork's audit log what a maintainer's push replaced, so its owner can find a commit that a force
// push removed.
func (s *HeadGrantService) Pushed(ctx context.Context, fork *model.Repository, actor CloseActor, cmd *packp.Command) {
	g := actor.Grants[cmd.Name]
	if s == nil || g == nil {
		return
	}
	s.record(ctx, fork, g.Base, g.Pull, actor.UserID, actor.Username, model.AuditActionMaintainerPush, map[string]any{
		"branch": cmd.Name.Short(), "old": cmd.Old.String(), "new": cmd.New.String(),
	})
}

func (s *HeadGrantService) record(ctx context.Context, fork, base *model.Repository, pr *model.PullRequest, actorID int64, actorName, action string, meta map[string]any) {
	meta["pull"] = fmt.Sprintf("%s/%s#%d", base.OwnerName, base.Name, pr.Number)
	if err := s.audit.RecordAs(context.WithoutCancel(ctx), actorID, actorName, action, "repo", fork.ID, fork.OwnerName+"/"+fork.Name, meta); err != nil {
		slog.Error("audit log write failed", "action", action, "repo_id", fork.ID, "error", err)
	}
}

// On answers whether the switch of pr is on, which ends when the person who turned it on is suspended or can no longer manage
// the fork.
func (s *HeadGrantService) On(ctx context.Context, pr *model.PullRequest) bool {
	if s == nil || pr.MaintainerEditsBy == nil || pr.State != model.PRStateOpen {
		return false
	}
	granter, err := s.repos.users.GetByID(ctx, *pr.MaintainerEditsBy)
	if err != nil || granter.SuspendedAt != nil {
		return false
	}
	fork, err := s.fork(ctx, pr)
	return err == nil && s.repos.managesOrdinarily(ctx, fork, granter.ID)
}

func (s *HeadGrantService) fork(ctx context.Context, pr *model.PullRequest) (*model.Repository, error) {
	if !pr.CrossRepo || pr.HeadRepoID == nil {
		return nil, ErrMaintainerEditsNotFork
	}
	fork, err := s.repos.GetByID(ctx, *pr.HeadRepoID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrMaintainerEditsNotFork
	}
	return fork, err
}

// HeadGranter is who asks to turn the switch, and what their token may do.
type HeadGranter struct {
	UserID   int64
	Username string
	// Whether the token may write to repositories, and the ones it is limited to, if any.
	MayWrite bool
	Targets  []string
}

// MayAllow is asked before a pull request from branch of fork exists too. It doesn't look at admin mode: nobody else may
// open somebody's fork.
func (s *HeadGrantService) MayAllow(ctx context.Context, fork *model.Repository, branch string, by HeadGranter) error {
	switch {
	case jobgrant.Present(ctx) || !by.MayWrite || !s.repos.managesOrdinarily(ctx, fork, by.UserID),
		len(by.Targets) > 0 && !model.TargetsCover(by.Targets, fork.OwnerName, fork.Name):
		return ErrMaintainerEditsForbidden
	case branch == fork.DefaultBranch:
		return ErrMaintainerEditsDefault
	}
	return nil
}

func (s *HeadGrantService) Allow(ctx context.Context, base *model.Repository, pr *model.PullRequest, by HeadGranter) error {
	fork, err := s.fork(ctx, pr)
	if err != nil {
		return err
	}
	if err := s.MayAllow(ctx, fork, pr.HeadBranch, by); err != nil {
		return err
	}
	if s.On(ctx, pr) {
		return nil
	}
	if on, err := s.pulls.AllowMaintainerEdits(ctx, pr.ID, fork.ID, by.UserID); err != nil {
		return err
	} else if !on {
		return ErrMaintainerEditsNotFork
	}
	pr.MaintainerEditsBy = &by.UserID
	s.events.RecordBestEffort(ctx, pr, by.UserID, by.Username, model.PullEventMaintainerEditsOn, "")
	s.record(ctx, fork, base, pr, by.UserID, by.Username, model.AuditActionMaintainerEditsEnable, map[string]any{"branch": pr.HeadBranch})
	return nil
}

func (s *HeadGrantService) Stop(ctx context.Context, base *model.Repository, pr *model.PullRequest, by HeadGranter) error {
	fork, err := s.fork(ctx, pr)
	if err != nil {
		return err
	}
	if !s.mayStop(ctx, fork, pr, by.UserID) {
		return ErrMaintainerEditsForbidden
	}
	stopped, err := s.pulls.StopMaintainerEdits(ctx, pr.ID)
	if err != nil || !stopped {
		return err
	}
	pr.MaintainerEditsBy = nil
	s.events.RecordBestEffort(ctx, pr, by.UserID, by.Username, model.PullEventMaintainerEditsOff, "")
	s.record(ctx, fork, base, pr, by.UserID, by.Username, model.AuditActionMaintainerEditsDisable, map[string]any{"branch": pr.HeadBranch})
	return nil
}

func (s *HeadGrantService) mayStop(ctx context.Context, fork *model.Repository, pr *model.PullRequest, userID int64) bool {
	return !jobgrant.Present(ctx) && (slices.Contains(pr.Authors(), userID) || s.repos.CanManage(ctx, fork, userID))
}

type MaintainerEdits struct {
	On bool
	// Whether the viewer may turn it the other way.
	MayChange bool
	// Whether the viewer writes the base, and whether they may push to the head branch now.
	Maintainer, MayPush bool
	Fork                *model.Repository
	ForkReadable        bool
	// Whether the switch lets the viewer know a private fork's name.
	named bool
}

// State returns nil for a viewer who may not know whether edits are allowed.
func (s *HeadGrantService) State(ctx context.Context, pr *model.PullRequest, viewerID *int64) *MaintainerEdits {
	if s == nil || viewerID == nil || jobgrant.Present(ctx) || !pr.CrossRepo {
		return nil
	}
	ctx = adminmode.Without(ctx)
	fork, err := s.fork(ctx, pr)
	if err != nil {
		return nil
	}
	base, err := s.repos.GetByID(ctx, pr.RepoID)
	if err != nil {
		return nil
	}
	mayStop, maintainer := s.mayStop(ctx, fork, pr, *viewerID), s.repos.writesOrdinarily(ctx, base, *viewerID)
	if !mayStop && !maintainer {
		return nil
	}
	on := s.On(ctx, pr)
	// It comes back when the person who turned it on manages the fork again, so the others can still turn it off.
	dormant := !on && mayStop && pr.MaintainerEditsBy != nil
	e := &MaintainerEdits{On: on || dormant, named: on && maintainer, Maintainer: maintainer, Fork: fork, ForkReadable: s.repos.CanRead(ctx, fork, viewerID)}
	switch {
	case pr.State != model.PRStateOpen:
	case e.On:
		e.MayChange = mayStop
		if maintainer {
			e.MayPush, err = s.Holds(ctx, fork, pr.HeadBranch, *viewerID)
			if err != nil {
				slog.Error("maintainer edits: grants unavailable", "repo_id", fork.ID, "error", err)
			}
		}
	default:
		e.MayChange = s.MayAllow(ctx, fork, pr.HeadBranch, HeadGranter{UserID: *viewerID, MayWrite: true}) == nil
	}
	return e
}

// Show puts on pr what its viewer may know of the switch. It names a private fork to the base's writers only while it is on,
// so it runs after PullService.HideUnreadableHead.
func (s *HeadGrantService) Show(ctx context.Context, pr *model.PullRequest, viewerID *int64) *MaintainerEdits {
	e := s.State(ctx, pr, viewerID)
	if e == nil {
		return nil
	}
	pr.AllowMaintainerEdits = &e.On
	if e.named {
		pr.HeadRepo, pr.HeadRepoHidden = e.Fork.OwnerName+"/"+e.Fork.Name, false
	}
	return e
}
