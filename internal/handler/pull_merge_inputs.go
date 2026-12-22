package handler

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

// loadMergeInputs reads everything the merge box's state depends on. The Conversation tab renders the box from it and
// every tab derives its blocker strip from it, so the two can't disagree.
func (h *Handler) loadMergeInputs(ctx context.Context, repo *model.Repository, owner, repoName string, pull *model.PullRequest, canWrite, canManage bool) components.MergeabilityBoxData {
	warn := func(msg string, err error) {
		slog.Warn("merge inputs: "+msg, "owner", owner, "repo", repoName, "pull_number", pull.Number, "error", err)
	}
	box := components.MergeabilityBoxData{
		PatchURL:   fmt.Sprintf("/api/repos/%s/%s/pulls/%d", owner, repoName, pull.Number),
		BaseBranch: pull.BaseBranch,
		HeadBranch: pull.HeadBranch,
		HeadLabel:  view.PullHeadLabel(pull),
		ChecksURL:  fmt.Sprintf("/%s/%s/pulls/%d/checks", owner, repoName, pull.Number),
		FilesURL:   fmt.Sprintf("/%s/%s/pulls/%d/files", owner, repoName, pull.Number),
		CanWrite:   canWrite,
		CanManage:  canManage,
		Draft:      pull.IsDraft,

		AutoMergeEnabled:  pull.AutoMergeEnabled,
		AutoMergeStrategy: pull.AutoMergeStrategy,
	}

	canMerge, _, _ := h.Services.PullReview.CanMerge(ctx, pull.ID)
	box.ChangesRequested = !canMerge
	if box.ChangesRequested {
		blockers, err := h.Services.PullReview.ChangesRequestedBy(ctx, pull.ID)
		if err != nil {
			warn("listing requests for changes failed; the merge box won't name them", err)
		}
		for _, b := range blockers {
			box.Blockers = append(box.Blockers, components.BlockingReview{ID: b.ID, Reviewer: b.AuthorName})
		}
	}

	mg, err := h.Services.Code.Mergeability(ctx, owner, repoName, pull.BaseBranch, pull.HeadRef())
	if err != nil {
		warn("mergeability failed; rendering as unavailable", err)
		box.Unavailable = true
	} else {
		box.Ahead = mg.Ahead
		box.Behind = mg.Behind
		box.HasConflicts = mg.HasConflicts
		box.ConflictPaths = mg.ConflictPaths
		box.UpToDate = !mg.HasConflicts && mg.Ahead == 0
		box.Mergeable = !mg.HasConflicts && mg.Ahead > 0
		box.CanFastForward = !mg.HasConflicts && mg.Ahead > 0 && mg.Behind == 0
		box.CanThreeWayMerge = !mg.HasConflicts && mg.Ahead > 0
		box.CanSquash = !mg.HasConflicts && mg.Ahead > 0
		box.CanRebase = !mg.HasConflicts && mg.Ahead > 0
	}
	h.resolveConflictsOffer(ctx, &box, repo, owner, repoName, pull, canWrite, warn)
	box.UpdateFromFork = pull.CrossRepo && !box.Unavailable && box.Behind > 0
	box.CanUpdateBranch = canWrite && !pull.CrossRepo && !repo.ContentReadOnly() && !pull.IsDraft && !box.Unavailable &&
		!box.HasConflicts && box.Ahead > 0 && box.Behind > 0
	if repo.ContentReadOnly() {
		box.CanFastForward, box.CanThreeWayMerge, box.CanSquash, box.CanRebase = false, false, false, false
	}
	if settings, err := h.Services.Repo.PullSettings(ctx, repo.ID); err != nil {
		warn("pull settings failed; offering every merge method", err)
	} else {
		fits := box.CanFastForward || box.CanThreeWayMerge || box.CanSquash || box.CanRebase
		box.CanFastForward = box.CanFastForward && settings.AllowFastForward
		box.CanThreeWayMerge = box.CanThreeWayMerge && settings.AllowMergeCommit
		box.CanSquash = box.CanSquash && settings.AllowSquashMerge
		box.CanRebase = box.CanRebase && settings.AllowRebaseMerge
		box.NoMethodFits = fits && !box.CanFastForward && !box.CanThreeWayMerge && !box.CanSquash && !box.CanRebase
	}

	if required, passing, failing, err := h.Services.CommitStatus.RequiredCheckCounts(ctx, pull.ID); err != nil {
		warn("commit status counts failed; hiding checks signal", err)
	} else {
		box.RequiredChecks, box.PassingChecks, box.FailingChecks = required, passing, failing
	}
	if required, approved, stale, err := h.Services.PullReview.Counts(ctx, pull.ID); err != nil {
		warn("review counts failed; hiding reviews signal", err)
	} else {
		box.RequiredReviews, box.ApprovedReviews, box.StaleApprovals = required, approved, stale
	}
	box.RuleBlocks = h.ruleBlocks(ctx, repo, pull, box, warn)
	if pull.State == model.PRStateOpen {
		if n, err := h.Services.PullLineComment.CountUnresolved(ctx, pull.ID); err != nil {
			warn("unresolved thread count failed; the merge box won't note them", err)
		} else {
			box.UnresolvedThreads = n
			if n > 0 {
				if id, err := h.Services.PullLineComment.FirstUnresolvedThread(ctx, pull.ID); err != nil {
					warn("first unresolved thread lookup failed; the note links to the Files tab", err)
				} else {
					box.FirstUnresolvedThreadID = id
				}
			}
		}
	}
	return box
}

// otherChecks tallies the statuses whose context the base branch doesn't require.
func otherChecks(statuses []model.CommitStatus, required []string) components.CheckTally {
	var t components.CheckTally
	for _, s := range statuses {
		if slices.Contains(required, s.Context) {
			continue
		}
		t.Total++
		switch s.State {
		case model.CommitStatusSuccess:
			t.Passed++
		case model.CommitStatusFailure, model.CommitStatusError:
			t.Failed++
		}
	}
	return t
}

// ruleBlocks lists the branch protection rules, beyond reviews and checks, that hold the merge back. A lookup that
// fails shows none: the merge itself checks again and refuses.
func (h *Handler) ruleBlocks(ctx context.Context, repo *model.Repository, pull *model.PullRequest, box components.MergeabilityBoxData, warn func(string, error)) []components.RuleBlock {
	if pull.State != model.PRStateOpen || box.Unavailable {
		return nil
	}
	var headSHA string
	if head, _, err := h.Services.Code.ResolveRef(ctx, repo.OwnerName, repo.Name, pull.HeadRef()); err == nil {
		headSHA = head.Hash.String()
	}
	strategy := "merge"
	if box.CanFastForward {
		strategy = "ff"
	}
	blocks, err := h.Services.BranchProtection.MergeBlocks(ctx, repo.ID, pull, headSHA, strategy, ctxUserID(ctx))
	if err != nil {
		warn("branch protection rules failed; the merge box won't name them", err)
		return nil
	}
	out := make([]components.RuleBlock, len(blocks))
	for i, b := range blocks {
		out[i] = components.RuleBlock{Kind: components.BlockerKind(b.Kind), Label: b.Label}
	}
	return out
}

// blockerStrip turns the merge inputs into the strip under the header; only an open pull request can merge.
func blockerStrip(box components.MergeabilityBoxData, owner, repoName string, pull *model.PullRequest) []components.Blocker {
	if pull.State != model.PRStateOpen {
		return nil
	}
	return components.MergeBlockers(box, fmt.Sprintf("/%s/%s/pulls/%d", owner, repoName, pull.Number))
}

// pullBlockers is the strip for a tab that doesn't render the merge box.
func (h *Handler) pullBlockers(ctx context.Context, repo *model.Repository, owner, repoName string, pull *model.PullRequest, canWrite, canManage bool) []components.Blocker {
	if pull.State != model.PRStateOpen {
		return nil
	}
	return blockerStrip(h.loadMergeInputs(ctx, repo, owner, repoName, pull, canWrite, canManage), owner, repoName, pull)
}

// crossRepoResolveNote is shown on a fork pull request's conflicts instead of the resolver button.
const crossRepoResolveNote = "The head branch is in a fork, which Cloudzilla never writes to, so the conflicts can't be resolved here."

// resolveConflictsOffer decides whether the merge box offers the resolver, reading the conflicts only when a writer
// could use them so the other tabs' blocker strips cost nothing extra.
func (h *Handler) resolveConflictsOffer(ctx context.Context, box *components.MergeabilityBoxData, repo *model.Repository, owner, repoName string, pull *model.PullRequest, canWrite bool, warn func(string, error)) {
	if !box.HasConflicts || box.Unavailable || !canWrite || pull.State != model.PRStateOpen || repo.ContentReadOnly() {
		return
	}
	if pull.CrossRepo {
		box.ResolveNote = crossRepoResolveNote
		return
	}
	conflicts, err := h.Services.Code.PullConflicts(ctx, owner, repoName, pull.BaseBranch, pull.HeadRef())
	if err != nil {
		warn("reading the conflicts failed; the merge box won't offer the resolver", err)
		return
	}
	if u := conflicts.Unresolvable; u.Cause != "" {
		box.ResolveNote = "These conflicts can't be resolved here: " + u.Cause
		if u.Path != "" {
			box.ResolveNote += " (" + u.Path + ")"
		}
		box.ResolveNote += "."
		return
	}
	if len(conflicts.Files) > 0 {
		box.CanResolveConflicts = true
		box.ResolveURL = fmt.Sprintf("/%s/%s/pulls/%d/resolve-conflicts", owner, repoName, pull.Number)
	}
}
