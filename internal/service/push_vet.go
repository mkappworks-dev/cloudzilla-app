package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/transport"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/gittransport"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// The server writes these refs, and a client moving one would change what a fork pull request merges or a queue tests.
var (
	ErrPullRefPush  = errors.New("refs/pull/ is reserved for pull requests")
	ErrQueueRefPush = errors.New("refs/queue/ is reserved for merge queues")
)

// Both transports serve pushes from PushVet.Server, so HTTP and SSH cannot drift.
type PushVetService struct {
	protection *BranchProtectionService
	tags       *TagProtectionService
	pushRules  *PushRuleService
	scan       *PushScanService
	lfs        *store.LFSStore
	lfsCfg     config.LFSConfig
	refs       *RefAccessService
	limits     gittransport.PackLimits
	quota      *QuotaService
	repos      *RepoService
	grants     *HeadGrantService
}

// WithHeadGrants lets in a push of somebody without a role on the repository, to the branch a grant names. Without it a
// push is as allowed as its transport says.
func (s *PushVetService) WithHeadGrants(repos *RepoService, g *HeadGrantService) *PushVetService {
	s.repos, s.grants = repos, g
	return s
}

func (s *PushVetService) WithQuota(q *QuotaService) *PushVetService {
	s.quota = q
	return s
}

func (s *PushVetService) WithPackLimits(l gittransport.PackLimits) *PushVetService {
	s.limits = l
	return s
}

func (s *PushVetService) WithPrivateRefs(r *RefAccessService) *PushVetService {
	s.refs = r
	return s
}

func (s *PushVetService) WithLFS(links *store.LFSStore, cfg config.LFSConfig) *PushVetService {
	s.lfs, s.lfsCfg = links, cfg
	return s
}

func (s *PushVetService) WithTagRules(t *TagProtectionService) *PushVetService {
	s.tags = t
	return s
}

func (s *PushVetService) WithPushRules(r *PushRuleService) *PushVetService {
	s.pushRules = r
	return s
}

func NewPushVetService(protection *BranchProtectionService, scan *PushScanService) *PushVetService {
	return &PushVetService{protection: protection, scan: scan}
}

type PushVet struct {
	ctx      context.Context
	pusherID int64
	repo     *model.Repository
	gitRepo  *gogit.Repository
	svc      *PushVetService
	scan     *PushScan
	lfs      *lfsPushCheck
	tagRules tagRuleLookup
	rules    *PushRuleCheck
	view     RefView
	private  bool // git push -o private
	move     refMove
	hidden   map[plumbing.ReferenceName]bool
	messages []string
	grants   map[plumbing.ReferenceName]*HeadGrant
}

// pusherID is 0 for a deploy key. view is what the pusher sees.
func (s *PushVetService) Begin(ctx context.Context, repo *model.Repository, gitRepo *gogit.Repository, pusherID int64, view RefView) *PushVet {
	v := &PushVet{view: view, ctx: ctx, pusherID: pusherID, repo: repo, gitRepo: gitRepo, svc: s, scan: s.scan.Begin(repo, gitRepo, pusherID)}
	if s.lfs != nil && s.lfsCfg.Enabled && s.lfsCfg.VerifyPointersOnPush {
		v.lfs = newLFSPushCheck(s.lfs, repo, gitRepo.Storer, s.lfsCfg.PushCheckMaxBlobs)
	}
	if s.tags != nil {
		v.tagRules = s.tags.pushRules(ctx, repo.ID)
	}
	if s.pushRules != nil {
		v.rules = s.pushRules.Begin(ctx, repo, gitRepo, pusherID)
	}
	return v
}

// Call it once the push's commands are decoded, so one scan covers every ref.
func (v *PushVet) Expect(cmds []*packp.Command) {
	v.scan.Expect(cmds)
	if v.rules != nil {
		v.rules.Expect(newValues(cmds))
	}
}

func newValues(cmds []*packp.Command) []plumbing.Hash {
	var tips []plumbing.Hash
	for _, cmd := range cmds {
		if cmd.Action() != packp.Delete {
			tips = append(tips, cmd.New)
		}
	}
	return tips
}

// checkGrant asks again what let the push in, now for this ref: a pack can take minutes to arrive.
func (v *PushVet) checkGrant(cmd *packp.Command) error {
	if v.svc.grants == nil || v.pusherID == 0 || v.svc.repos.CanWrite(v.ctx, v.repo, v.pusherID) {
		return nil
	}
	if v.private {
		return ErrNoHeadGrant
	}
	grant, err := v.svc.grants.Check(v.ctx, v.repo, v.gitRepo, v.pusherID, cmd)
	if err != nil {
		return err
	}
	if v.grants == nil {
		v.grants = map[plumbing.ReferenceName]*HeadGrant{}
	}
	v.grants[cmd.Name] = grant
	return nil
}

// Grants are empty for a pusher with a role on the repository.
func (v *PushVet) Grants() map[plumbing.ReferenceName]*HeadGrant { return v.grants }

func (v *PushVet) Check(cmd *packp.Command) error {
	if gittransport.IsServerRef(cmd.Name) {
		if strings.HasPrefix(strings.ToLower(cmd.Name.String())+"/", queueRefs) {
			return ErrQueueRefPush
		}
		return ErrPullRefPush
	}
	if err := v.checkGrant(cmd); err != nil {
		return err
	}
	if v.view.nameTaken(cmd.Name) {
		return ErrRefNameUnavailable
	}
	ctx := v.ctx
	if v.private {
		ctx = WithPrivateRef(ctx)
	}
	if err := v.svc.protection.CheckPushCommand(ctx, v.repo.ID, v.pusherID, v.gitRepo, cmd); err != nil {
		return err
	}
	if v.svc.tags != nil {
		if err := v.svc.tags.checkPushCommand(ctx, v.tagRules, v.pusherID, cmd); err != nil {
			return err
		}
	}
	// Before the secret scan, so a push these rules refuse files no alert as blocked.
	if v.rules != nil {
		v.rules.Prepare()
		if cmd.Action() != packp.Delete {
			if err := v.rules.Check(ctx, cmd.Name, cmd.New); err != nil {
				return err
			}
		}
	}
	if err := v.checkLFS(cmd); err != nil {
		return err
	}
	// Before the secret scan too, for the same reason.
	move, err := v.svc.refs.beginMove(v.ctx, v.view, v.gitRepo, cmd, v.private)
	if err != nil {
		if !isPublishRefusal(err) {
			slog.Error("push: private branches unavailable", "repo_id", v.repo.ID, "error", err)
			return errPrivateCheckFailed
		}
		return err
	}
	v.move = refMove{}
	// The ref hasn't moved yet, so a panic in the scan can undo the move.
	accepted := false
	defer func() {
		if !accepted {
			move.settle(false)
		}
	}()
	if err := v.scan.Check(v.ctx, cmd); err != nil {
		return err
	}
	v.move, accepted = move, true
	return nil
}

// The pusher reads this, and the error behind it may name paths on the server.
var errPrivateCheckFailed = errors.New("could not check the private branches; try again")

// Settled ends what Check began.
func (v *PushVet) Settled(cmd *packp.Command, moved bool) {
	v.move.settle(moved)
	if moved && v.move.private {
		if v.hidden == nil {
			v.hidden = map[plumbing.ReferenceName]bool{}
		}
		v.hidden[cmd.Name] = true
	}
	if moved && v.move.notice != "" {
		v.messages = append(v.messages, v.move.notice)
	}
}

// Abandoned ends what Check began when nothing says whether the ref moved.
func (v *PushVet) Abandoned(*packp.Command) { v.move.release() }

func (v *PushVet) Options(options []string) {
	for _, o := range options {
		if o == "private" {
			v.private = true
			continue
		}
		v.messages = append(v.messages, fmt.Sprintf("Push option %q isn't known here and was ignored.", o))
	}
}

// PrivateRefs are the branches of this push that are private, or were until it deleted them.
func (v *PushVet) PrivateRefs() map[plumbing.ReferenceName]bool { return v.hidden }

// Messages are for the pusher, after the push.
func (v *PushVet) Messages() []string { return v.messages }

func (v *PushVet) Server() transport.Transport {
	st, sees := v.view.Transport(v.ctx, v.gitRepo)
	return gittransport.NewServer(st, gittransport.Hooks{Vet: v.Check, Settled: v.Settled, Abandoned: v.Abandoned, SeesCommit: sees,
		Limits: v.svc.quota.limitPacks(v.svc.limits, v.repo, v.pusherID), PackDir: gittransport.PackDir(v.gitRepo.Storer)})
}

func (v *PushVet) Scan() *PushScan { return v.scan }

// LFSCheck refuses a commit the server made when it names a Git LFS object that repo doesn't have, as one copied from a
// fork can.
func (s *PushVetService) LFSCheck(ctx context.Context, repo *model.Repository) RefCheck {
	return func(gitRepo *gogit.Repository, _, tip plumbing.Hash) error {
		if s.lfs == nil || !s.lfsCfg.Enabled || !s.lfsCfg.VerifyPointersOnPush {
			return nil
		}
		raw, err := unfiltered(gitRepo)
		if err != nil {
			return err
		}
		return newLFSPushCheck(s.lfs, repo, raw.Storer, s.lfsCfg.PushCheckMaxBlobs).check(ctx, tip)
	}
}

func (v *PushVet) checkLFS(cmd *packp.Command) error {
	if v.lfs == nil || cmd.Action() == packp.Delete {
		return nil
	}
	return v.lfs.check(v.ctx, cmd.New)
}
