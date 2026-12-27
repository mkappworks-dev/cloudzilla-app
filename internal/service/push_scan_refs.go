package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// RefScan is the secret scan of a ref the server moves itself. It reads the commits no branch or tag holds, so a commit
// left behind by a refused push, or one only refs/pull/* reaches, is judged as if it were pushed.
type RefScan struct {
	ctx       context.Context
	svc       *PushScanService
	repo      *model.Repository
	actorID   int64
	ref       plumbing.ReferenceName
	alertOnly bool
	scan      *PushScan
	cmd       *packp.Command
}

func (s *PushScanService) ForRef(ctx context.Context, repo *model.Repository, actorID int64, ref plumbing.ReferenceName) *RefScan {
	return &RefScan{ctx: ctx, svc: s, repo: repo, actorID: actorID, ref: ref}
}

// AlertOnly lets the ref move whatever the scan finds; the scan after it files the alerts.
func (r *RefScan) AlertOnly() *RefScan {
	r.alertOnly = true
	return r
}

// Check is a RefCheck.
func (r *RefScan) Check(gitRepo *gogit.Repository, old, tip plumbing.Hash) error {
	r.scan = r.svc.Begin(r.repo, gitRepo, r.actorID)
	r.cmd = &packp.Command{Name: r.ref, Old: old, New: tip}
	r.scan.Expect([]*packp.Command{r.cmd})
	if r.alertOnly {
		r.scan.walkTo(tip)
		return nil
	}
	return r.scan.Check(r.ctx, r.cmd)
}

// Moved starts the scan after the push. Call it once the ref has moved.
func (r *RefScan) Moved() {
	if r.scan != nil {
		r.scan.postReceiveAsync(r.cmd)
	}
}

func (p *PushScan) postReceiveAsync(cmd *packp.Command) {
	concurrency.Go("secret_scan.post_receive", func() {
		ctx, cancel := context.WithTimeout(context.Background(), afterPushTimeout)
		defer cancel()
		p.PostReceive(ctx, []*packp.Command{cmd})
	})
}

// MergeScan is the secret scan of one merge, of a pull request or of a Stack.
type MergeScan struct {
	scan  *PushScan
	git   *gogit.Repository
	base  plumbing.ReferenceName
	heads map[plumbing.Hash]bool
	// Whether a merge of commits that a private branch holds shows their secrets to more people.
	mayPublish bool
}

// ForMerge scans heads, the pinned commits about to land on base.
func (s *PushScanService) ForMerge(ctx context.Context, repo *model.Repository, actorID int64, base string, heads ...plumbing.Hash) (*MergeScan, error) {
	gitRepo, err := s.code.openRepo(ctx, repo.OwnerName, repo.Name)
	if err != nil {
		return nil, err
	}
	m := &MergeScan{scan: s.Begin(repo, gitRepo, actorID), git: gitRepo, base: plumbing.NewBranchReferenceName(base), heads: make(map[plumbing.Hash]bool)}
	if s.code.refAccess != nil {
		if m.mayPublish, err = s.code.refAccess.lists.Strict(ctx, repo.ID); err != nil {
			return nil, err
		}
	}
	m.scan.tips = heads
	for _, h := range heads {
		m.heads[h] = true
	}
	return m, nil
}

// Check judges a squash on its net change: what the squashed commits added and took back never reaches the branch.
func (m *MergeScan) Check(ctx context.Context, merge Merge) error {
	p, cmd := m.scan, &packp.Command{Name: m.base, New: merge.Head}
	if merge.Strategy != "squash" {
		return p.Check(ctx, cmd)
	}
	p.walkTo(merge.Head)
	if len(p.reachable([]plumbing.Hash{merge.Head})) == 0 {
		return nil
	}
	net, err := squashNet(m.git, m.base.Short(), merge.Head)
	if err != nil {
		p.stop("read squash", err)
		return nil
	}
	commits, byHash := p.commits, p.byHash
	defer func() {
		p.commits, p.byHash = commits, byHash
		// net has the head's hash but not its changes.
		delete(p.scanned, net.Hash)
		delete(p.findings, net.Hash)
	}()
	p.commits, p.byHash = []*object.Commit{net}, map[plumbing.Hash]*object.Commit{net.Hash: net}
	return p.Check(ctx, cmd)
}

// Landed starts the scan after the push on the commits the merge put on base, which went from old to tip. A merge that
// brought in only what a visible branch or tag held needs none.
func (m *MergeScan) Landed(old, tip plumbing.Hash) {
	if len(m.scan.commits) > 0 || m.mayPublish {
		m.scan.commits = m.landed(old, tip)
		m.scan.byHash = make(map[plumbing.Hash]*object.Commit, len(m.scan.commits))
		for _, c := range m.scan.commits {
			m.scan.byHash[c.Hash] = c
		}
	}
	m.scan.postReceiveAsync(&packp.Command{Name: m.base, Old: old, New: tip})
}

// landed walks from tip through the heads' new commits and the ones the merge itself made.
func (m *MergeScan) landed(old, tip plumbing.Hash) []*object.Commit {
	seen := make(map[plumbing.Hash]bool)
	var out []*object.Commit
	type step struct {
		hash plumbing.Hash
		// made is false below a head's commit, whose older parents the repository already held.
		made bool
	}
	stack := []step{{tip, true}}
	for len(stack) > 0 {
		at := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		_, isNew := m.scan.byHash[at.hash]
		if seen[at.hash] || !isNew && (!at.made || at.hash == old || m.heads[at.hash]) {
			continue
		}
		c, err := object.GetCommit(m.scan.store, at.hash)
		if err != nil {
			slog.Error("secret-scan: read merged commit", "repo_id", m.scan.repo.ID, "error", err)
			continue
		}
		seen[at.hash] = true
		out = append(out, c)
		for _, ph := range c.ParentHashes {
			stack = append(stack, step{ph, !isNew})
		}
	}
	return parentsFirstCommits(out)
}

// squashNet is head as if it were one commit on its merge base with base.
func squashNet(git *gogit.Repository, base string, head plumbing.Hash) (*object.Commit, error) {
	headCommit, err := git.CommitObject(head)
	if err != nil {
		return nil, err
	}
	baseCommit, _, err := resolveRef(git, base)
	if err != nil {
		return nil, err
	}
	net := *headCommit
	net.ParentHashes = nil
	mb, err := findMergeBase(git, baseCommit, headCommit)
	if errors.Is(err, ErrNoCommonAncestor) {
		return &net, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find merge base: %w", err)
	}
	net.ParentHashes = []plumbing.Hash{mb.Hash}
	return &net, nil
}
