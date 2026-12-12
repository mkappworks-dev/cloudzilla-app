package service

import (
	"context"
	"errors"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// ErrPullRefPush refuses a push to refs/pull/*: the server writes those, and a client moving one would change what a
// fork pull request merges.
var ErrPullRefPush = errors.New("refs/pull/ is reserved for pull requests")

// PushVetService makes the vet hook both transports give gittransport.NewServer, so HTTP and SSH cannot drift.
type PushVetService struct {
	protection *BranchProtectionService
	scan       *PushScanService
	lfs        *store.LFSStore
	lfsCfg     config.LFSConfig
}

// WithLFS makes a push whose new pointers name unlinked objects refuse, when cfg.Enabled and VerifyPointersOnPush.
func (s *PushVetService) WithLFS(links *store.LFSStore, cfg config.LFSConfig) *PushVetService {
	s.lfs, s.lfsCfg = links, cfg
	return s
}

func NewPushVetService(protection *BranchProtectionService, scan *PushScanService) *PushVetService {
	return &PushVetService{protection: protection, scan: scan}
}

// PushVet vets the refs of one push: branch protection first, then LFS pointers, then the secret check.
type PushVet struct {
	ctx      context.Context
	pusherID int64
	repo     *model.Repository
	gitRepo  *gogit.Repository
	svc      *PushVetService
	scan     *PushScan
	lfs      *lfsPushCheck
}

// Begin starts the vet of one push by pusherID (0 for a deploy key).
func (s *PushVetService) Begin(ctx context.Context, repo *model.Repository, gitRepo *gogit.Repository, pusherID int64) *PushVet {
	v := &PushVet{ctx: ctx, pusherID: pusherID, repo: repo, gitRepo: gitRepo, svc: s, scan: s.scan.Begin(repo, gitRepo, pusherID)}
	if s.lfs != nil && s.lfsCfg.Enabled && s.lfsCfg.VerifyPointersOnPush {
		v.lfs = newLFSPushCheck(s.lfs, repo, gitRepo.Storer, s.lfsCfg.PushCheckMaxBlobs)
	}
	return v
}

// Expect names the push's commands, once decoded, so one scan covers every ref.
func (v *PushVet) Expect(cmds []*packp.Command) { v.scan.Expect(cmds) }

// Check is the vet hook for gittransport.NewServer.
func (v *PushVet) Check(cmd *packp.Command) error {
	if strings.HasPrefix(cmd.Name.String(), "refs/pull/") {
		return ErrPullRefPush
	}
	if err := v.svc.protection.CheckPushCommand(v.ctx, v.repo.ID, v.pusherID, v.gitRepo, cmd); err != nil {
		return err
	}
	if err := v.checkLFS(cmd); err != nil {
		return err
	}
	return v.scan.Check(v.ctx, cmd)
}

// Scan is what PushService.AfterPush finishes once the refs have moved.
func (v *PushVet) Scan() *PushScan { return v.scan }

func (v *PushVet) checkLFS(cmd *packp.Command) error {
	if v.lfs == nil || cmd.Action() == packp.Delete {
		return nil
	}
	return v.lfs.check(v.ctx, cmd.New)
}
