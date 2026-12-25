package service

import (
	"context"
	"strconv"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func (r *recordImporter) pulls(ctx context.Context) error {
	err := importPages(ctx, r, model.ImportPull, r.src.pulls,
		func(p sourcePull) model.ImportItem {
			return model.ImportItem{Key: strconv.Itoa(p.number), SourceURL: p.url}
		}, r.addPull)
	if err != nil {
		return err
	}
	return r.fetchHeadObjects(ctx)
}

func (r *recordImporter) addPull(ctx context.Context, it model.ImportItem, p sourcePull) error {
	if ok, err := r.numbered(ctx, it, p.number, p.created); !ok {
		return err
	}
	for _, branch := range []string{p.head, p.base} {
		if plumbing.NewBranchReferenceName(branch).Validate() != nil {
			return r.problem(ctx, it, "One of its branches has a name that isn't valid here.")
		}
	}
	if err := r.src.pullDetails(ctx, &p); err != nil && !sourceRefused(err) {
		return err
	}
	pull := model.PullRequest{
		Number: p.number, State: model.PRStateOpen, HeadBranch: p.head, BaseBranch: p.base, CreatedAt: p.created, UpdatedAt: p.updated,
		IsDraft: p.draft && !p.closed && !p.merged,
	}
	if pull.IsDraft {
		pull.DraftAt = &p.created
	}
	var err error
	if pull.Title, pull.Body, err = r.words(ctx, p.words(it)); err != nil {
		return err
	}
	thing, commits := r.thing(p.sourceIssue), ""
	switch {
	case p.merged:
		pull.State, pull.MergedAt = model.PRStateMerged, orTime(p.mergedAt, p.updated)
		thing.ClosedBy = r.person(p.mergedBy)
	case p.closed:
		pull.State, pull.ClosedAt = model.PRStateClosed, orTime(p.closedAt, p.updated)
	}
	if err := r.locateHead(ctx, &pull, p); err != nil {
		return err
	}
	if pull.MergedHeadSHA != "" {
		if list, err := r.s.repo.code.PullCommitsUnverified(ctx, r.repo.OwnerName, r.repo.Name, pull.MergedBaseSHA, pull.MergedHeadSHA); err == nil {
			commits = strconv.Itoa(len(list))
		}
	}
	return r.s.items.AddPull(ctx, r.repo.ID, it, pull, thing, commits)
}

// locateHead makes pull an ordinary pull request of this repository while its branch still says what the source's did.
// Any other one takes the state of a fork's pull request whose fork is gone, which reads refs/pull/<number>/head.
func (r *recordImporter) locateHead(ctx context.Context, pull *model.PullRequest, p sourcePull) error {
	code := r.s.repo.code
	owner, name := r.repo.OwnerName, r.repo.Name
	known := func(sha string) bool {
		if !plumbing.IsHash(sha) {
			return false
		}
		_, _, err := code.ResolveRef(ctx, owner, name, sha)
		return err == nil
	}
	branch := code.RefHash(ctx, owner, name, plumbing.NewBranchReferenceName(p.head))
	fetched := code.RefHash(ctx, owner, name, PullHeadRef(p.number))
	if known(p.headSHA) {
		pull.HeadSHA = p.headSHA
	} else {
		pull.HeadSHA = fetched
	}

	switch {
	case p.fromFork:
		pull.HeadRepo = clip(oneLine(p.headRepo), importMaxNameLen)
		if pull.HeadRepo == "" {
			pull.HeadRepo = "unknown repository"
		}
	case p.merged, !p.closed && branch != "", p.closed && branch != "" && branch == p.headSHA:
		pull.HeadRepoID = &r.repo.ID
		if !p.closed {
			pull.HeadSHA = branch
		}
	default:
		pull.HeadRepo = r.sourcePath[1:]
	}
	if pull.HeadRepoID == nil && fetched == "" && pull.HeadSHA != "" {
		if err := code.SetPullHeadRef(ctx, owner, name, p.number, plumbing.NewHash(pull.HeadSHA)); err != nil {
			return err
		}
	}

	if !p.merged {
		return nil
	}
	if known(p.mergeCommit) {
		pull.MergedCommitSHA = p.mergeCommit
	}
	base := p.baseSHA
	if !known(base) && pull.MergedCommitSHA != "" {
		if commit, _, err := code.ResolveRef(ctx, owner, name, pull.MergedCommitSHA); err == nil && len(commit.ParentHashes) > 0 {
			base = commit.ParentHashes[0].String()
		}
	}
	if known(base) && pull.HeadSHA != "" {
		pull.MergedBaseSHA, pull.MergedHeadSHA = base, pull.HeadSHA
	}
	return nil
}

// fetchHeadObjects gets the LFS objects of open pull requests from forks: the clone's branches don't name them, and a
// merge here would bring pointers without content.
func (r *recordImporter) fetchHeadObjects(ctx context.Context) error {
	numbers, err := r.s.items.OpenPullsWithoutBranch(ctx, r.repo.ID)
	if err != nil {
		return err
	}
	var heads []plumbing.Hash
	for _, n := range numbers {
		if sha := r.s.repo.code.RefHash(ctx, r.repo.OwnerName, r.repo.Name, PullHeadRef(n)); sha != "" {
			heads = append(heads, plumbing.NewHash(sha))
		}
	}
	it := model.ImportItem{Kind: model.ImportLFS, Key: "pulls"}
	if len(heads) == 0 {
		return nil
	}
	if msg := r.s.fetchLFS(ctx, r.run.job, r.repo, importAuth(r.run.job.AuthUsername, r.run.token.reveal()), heads...); msg != "" {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		return r.problem(ctx, it, msg)
	}
	return r.s.items.Forget(ctx, r.repo.ID, it.Kind, it.Key)
}
