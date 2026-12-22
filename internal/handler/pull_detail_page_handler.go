package handler

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

// PagePullDetail renders the pull request detail page with reviews and merge controls.
func (h *Handler) PagePullDetail(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		http.Error(w, "invalid pull number", http.StatusBadRequest)
		return
	}

	repo, err := h.Services.Repo.Get(r.Context(), owner, repoName)
	if err != nil {
		h.NotFound(w, r)
		return
	}

	var viewerID *int64
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		viewerID = &claims.UserID
	}
	if !h.Services.Repo.CanRead(r.Context(), repo, viewerID) {
		h.NotFound(w, r)
		return
	}

	pull, err := h.Services.Pull.Get(r.Context(), owner, repoName, number)
	if err != nil {
		h.NotFound(w, r)
		return
	}
	h.hidePullHead(r, pull)

	pullLabels2, _ := h.Services.Label.GetForPull(r.Context(), pull.ID)
	if pullLabels2 == nil {
		pullLabels2 = []model.Label{}
	}
	allLabels2, _ := h.Services.Label.ListByRepo(r.Context(), owner, repoName)
	if allLabels2 == nil {
		allLabels2 = []model.Label{}
	}
	pullAssignees, _ := h.Services.Assignee.GetForPull(r.Context(), pull.ID)
	if pullAssignees == nil {
		pullAssignees = []model.User{}
	}

	canWrite2 := false
	canManage2 := false
	var callerID *int64
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		canWrite2 = h.Services.Repo.CanWrite(r.Context(), repo, claims.UserID)
		canManage2 = h.Services.Repo.CanManage(r.Context(), repo, claims.UserID)
		id := claims.UserID
		callerID = &id
	}

	var headStatuses []model.CommitStatus
	if headCommit, _, err := h.Services.Code.ResolveRef(r.Context(), owner, repoName, pull.HeadRef()); err == nil {
		headStatuses, _ = h.Services.CommitStatus.List(r.Context(), owner, repoName, headCommit.Hash.String())
	}
	if headStatuses == nil {
		headStatuses = []model.CommitStatus{}
	}

	pullMilestone, _ := h.Services.Milestone.GetForPull(r.Context(), pull.ID, callerID)
	allPullDetailMilestones, _ := h.Services.Milestone.ListByRepo(r.Context(), owner, repoName, callerID)
	if allPullDetailMilestones == nil {
		allPullDetailMilestones = []model.Milestone{}
	}

	reviews, _ := h.Services.PullReview.ListByPull(r.Context(), owner, repoName, number)
	if reviews == nil {
		reviews = []model.PullReview{}
	}

	rawComments, err := h.Services.Comment.ListByPull(r.Context(), pull.ID)
	if err != nil {
		slog.Warn("pull detail: comment list failed; rendering without conversation",
			"owner", owner, "repo", repoName, "pull_number", number, "error", err)
	}
	render := h.bodyRenderer(r, repo, append([]string{pull.Body}, commentBodies(rawComments)...)...)
	// The body renders before the comments so it is first in line for the request's highlight budget.
	bodyHTML := render(pull.Body)
	comments := make([]view.RenderedComment, 0, len(rawComments))
	for _, c := range rawComments {
		comments = append(comments, view.RenderedComment{
			Comment:  c,
			BodyHTML: render(c.Body),
		})
	}

	viewer := viewerIDOf(r)
	reviewThreads, unresolvedThreads, err := h.reviewThreadItems(r, repo, pull, owner, repoName, viewer, canWrite2)
	if err != nil {
		slog.Warn("pull detail: review threads failed; reviews render without their thread lists, the timeline without open threads",
			"owner", owner, "repo", repoName, "pull_number", number, "error", err)
	}

	mergeabilityBox := h.loadMergeInputs(r.Context(), repo, owner, repoName, pull, canWrite2, canManage2)
	mergeabilityBox.NoChecks = len(headStatuses) == 0 && mergeabilityBox.RequiredChecks == 0
	if required, err := h.Services.CommitStatus.RequiredContexts(r.Context(), repo.ID, pull.BaseBranch); err != nil {
		slog.Warn("pull detail: required checks lookup failed; the merge box won't state the other checks",
			"owner", owner, "repo", repoName, "pull_number", pull.Number, "error", err)
	} else {
		mergeabilityBox.OtherChecks = otherChecks(headStatuses, required)
	}
	if pull.AutoMergeEnabled && pull.AutoMergeBy != nil {
		if armer, err := h.Services.User.GetByID(r.Context(), *pull.AutoMergeBy); err == nil {
			mergeabilityBox.AutoMergeByName = armer.Username
		}
	}
	if canWrite2 && pull.State == model.PRStateOpen {
		commits, err := h.Services.Code.PullCommitsUnverified(r.Context(), owner, repoName, pull.BaseBranch, pull.HeadRef())
		if err != nil {
			slog.Warn("pull detail: commit list failed; the squash message won't list them",
				"owner", owner, "repo", repoName, "pull_number", pull.Number, "error", err)
		}
		mergeabilityBox.SquashMessage = service.DefaultSquashMessage(pull.Title, pull.Number, commits)
	}

	var authorUsername string
	if author, err := h.Services.User.GetByID(r.Context(), pull.AuthorID); err == nil {
		authorUsername = author.Username
	} else {
		slog.Warn("pull detail: author lookup failed; falling back to name",
			"owner", owner, "repo", repoName, "pull_number", pull.Number, "error", err)
	}

	seenParticipant := map[string]bool{}
	participants := make([]string, 0, len(comments)+len(reviews)+1)
	addParticipant := func(name string) {
		if name != "" && !seenParticipant[name] {
			seenParticipant[name] = true
			participants = append(participants, name)
		}
	}
	addParticipant(firstNonEmpty(authorUsername, pull.AuthorName))
	for _, c := range rawComments {
		addParticipant(c.AuthorName)
	}
	for _, rv := range reviews {
		addParticipant(rv.AuthorName)
	}

	linkedIssueModels, err := h.Services.Issue.LinkedForPull(r.Context(), pull.ID, callerID)
	if err != nil {
		slog.Warn("pull detail: linked issues list failed; rendering without them",
			"owner", owner, "repo", repoName, "pull_number", number, "error", err)
	}
	repoIssueModels, err := h.Services.Issue.List(r.Context(), owner, repoName, callerID)
	if err != nil {
		slog.Warn("pull detail: repo issue list failed; link picker will be empty",
			"owner", owner, "repo", repoName, "pull_number", number, "error", err)
	}

	threadSub, err := h.threadSubscriptionData(r, repo, model.ThreadKindPull, "pulls", pull.Number)
	if err != nil {
		slog.Warn("pull detail: subscription lookup failed; rendering as not subscribed", "owner", owner, "repo", repoName, "pull_number", number, "error", err)
	}

	pullEvents, err := h.Services.PullEvent.ListByPull(r.Context(), pull.ID)
	if err != nil {
		slog.Warn("pull detail: timeline event list failed; rendering without them",
			"owner", owner, "repo", repoName, "pull_number", number, "error", err)
	}

	collaborators, err := h.Services.Repo.ListAssignable(r.Context(), repo)
	if err != nil {
		slog.Warn("pull detail: list collaborators failed", "owner", owner, "repo", repoName, "error", err)
	}

	teamRequests, err := h.Services.PullReview.ListTeamRequests(r.Context(), pull.ID)
	if err != nil {
		slog.Warn("pull detail: team review requests failed", "owner", owner, "repo", repoName, "error", err)
	}
	var requestableTeams []model.TeamRepoGrant
	if canWrite2 {
		if requestableTeams, err = h.Services.PullReview.RequestableTeams(r.Context(), repo); err != nil {
			slog.Warn("pull detail: requestable teams failed", "owner", owner, "repo", repoName, "error", err)
		}
	}

	var headBranchAction string
	if canWrite2 && callerID != nil {
		headBranchAction = h.headBranchAction(r.Context(), repo, pull, *callerID)
	}

	chromeCounts := h.pullChromeCounts(r.Context(), repo, owner, repoName, pull, convBadge|checksBadge)
	chromeCounts.ConvCount = len(rawComments) + submittedReviewCount(reviews)
	chromeCounts.ChecksTotal, chromeCounts.ChecksPassed = checkCounts(headStatuses)
	chromeCounts.Blockers = blockerStrip(mergeabilityBox, owner, repoName, pull)

	r = h.withAvatars(r, slices.Concat(participants, collaboratorUsernames(collaborators), usernames(pullAssignees))...)
	h.render(w, r, pages.PullDetail(view.PullDetailData{
		BasePage: h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "pull_requests", canManage2).
			WithVisit("pull", pull.Title, fmt.Sprintf("/%s/%s/pulls/%d", owner, repoName, pull.Number), pull.Number),
		Repo:               *repo,
		Pull:               *pull,
		Owner:              owner,
		RepoName:           repoName,
		AuthorUsername:     authorUsername,
		BodyHTML:           bodyHTML,
		Labels:             pullLabels2,
		Assignees:          pullAssignees,
		AllLabels:          allLabels2,
		Milestone:          pullMilestone,
		AllMilestones:      allPullDetailMilestones,
		CanWrite:           canWrite2,
		Collaborators:      collaboratorUsernames(collaborators),
		HeadStatuses:       headStatuses,
		Reviews:            reviews,
		TeamRequests:       teamRequests,
		RequestableTeams:   requestableTeams,
		Comments:           comments,
		Participants:       participants,
		LinkedIssues:       linkedIssuesToView(owner, repoName, linkedIssueModels),
		LinkableIssues:     linkedIssuesToView(owner, repoName, repoIssueModels),
		ThreadSubscription: threadSub,
		Events:             pullEvents,
		PullChromeCounts:   chromeCounts,
		AutoMergeEnabled:   pull.AutoMergeEnabled,
		AutoMergeStrategy:  pull.AutoMergeStrategy,
		Mergeability:       mergeabilityBox,
		HeadBranchAction:   headBranchAction,
		PendingCount:       h.pendingCount(r.Context(), pull.ID, viewer),
		ReviewThreads:      reviewThreads,
		UnresolvedThreads:  unresolvedThreads,
	}))
}

// reviewThreadItems reads the threads once for both lists: each review's threads, and the open ones the timeline ends
// with on an open pull request.
func (h *Handler) reviewThreadItems(r *http.Request, repo *model.Repository, pull *model.PullRequest, owner, repoName string, viewer int64, canWrite bool) (map[int64][]view.ReviewThreadItem, []view.UnresolvedThreadItem, error) {
	threads, err := h.Services.PullLineComment.ListThreads(r.Context(), pull.ID, viewer)
	if err != nil {
		return nil, nil, err
	}
	comments, err := h.Services.PullLineComment.ListByPull(r.Context(), owner, repoName, pull.Number, viewer)
	if err != nil {
		return nil, nil, err
	}
	var unresolved []view.UnresolvedThreadItem
	if pull.State == model.PRStateOpen {
		renderBody := h.bodyRenderer(r, repo, lineCommentBodies(comments)...)
		render := func(cs []model.PullLineComment) []view.RenderedLineComment {
			return h.lineCommentViews(r, renderBody, owner, repoName, pull.HeadRef(), cs)
		}
		unresolved = view.UnresolvedThreads(threads, comments, render, view.ThreadResolvers{ViewerID: viewer, PullAuthorID: pull.AuthorID, CanWrite: canWrite})
	}
	return view.ReviewThreadsByReview(threads, comments), unresolved, nil
}

// headBranchAction is "delete" while a merged pull request's head branch exists and the viewer may delete it,
// "restore" once it is gone and the commit it merged is known, and "" otherwise.
func (h *Handler) headBranchAction(ctx context.Context, repo *model.Repository, pull *model.PullRequest, userID int64) string {
	if pull.State != model.PRStateMerged || pull.CrossRepo || repo.ContentReadOnly() {
		return ""
	}
	name := pull.HeadBranch
	if h.Services.Code.RefHash(ctx, repo.OwnerName, repo.Name, plumbing.NewBranchReferenceName(name)) == "" {
		if pull.MergedHeadSHA != "" {
			return "restore"
		}
		return ""
	}
	if name == repo.DefaultBranch || name == pull.BaseBranch {
		return ""
	}
	if h.Services.BranchProtection.CheckDelete(ctx, repo.ID, userID, name) != nil {
		return ""
	}
	if others, err := h.Services.Repo.OpenPullsFromHead(ctx, repo, name); err != nil || len(others) > 0 {
		return ""
	}
	return "delete"
}
