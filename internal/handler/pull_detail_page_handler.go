package handler

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func (h *Handler) PagePullDetail(w http.ResponseWriter, r *http.Request) {
	h.pagePull(w, r, false)
}

func (h *Handler) PagePullConversation(w http.ResponseWriter, r *http.Request) {
	h.pagePull(w, r, true)
}

func (h *Handler) pagePull(w http.ResponseWriter, r *http.Request, conversation bool) {
	readAt := time.Now()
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
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	refs = refs.Pinned()

	pull, err := h.Services.Pull.Get(r.Context(), owner, repoName, number, viewerOf(r))
	if err != nil {
		h.NotFound(w, r)
		return
	}
	edits := h.hidePullHead(r, pull)
	st := h.pullStack(r.Context(), refs, pull)
	heads := h.shownHeads(r.Context(), refs, pull, st)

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

	headStatuses := h.headStatuses(r.Context(), refs, pull)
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

	rawComments, err := h.Services.Comment.ListConversationsByPull(r.Context(), pull.ID)
	if err != nil {
		slog.Warn("pull detail: comment list failed; rendering without conversation",
			"owner", owner, "repo", repoName, "pull_number", number, "error", err)
	}
	comments := make([]view.RenderedComment, 0, len(rawComments))
	for _, c := range rawComments {
		comments = append(comments, view.RenderedComment{Comment: c})
	}

	viewer := viewerIDOf(r)
	var (
		bodyHTML      string
		conversations view.ConversationList
		pullEvents    []model.PullEvent
	)
	who := h.conversationViewer(r, repo, pull, canWrite2)
	threads, lineComments, err := h.threadsWithComments(r, repo, pull, viewer)
	if err != nil {
		slog.Warn("pull detail: review threads failed; the page renders without the conversations on code",
			"owner", owner, "repo", repoName, "pull_number", number, "error", err)
	}
	if conversation {
		render := h.bodyRenderer(r, repo, commentBodies(rawComments)...)
		for i := range comments {
			comments[i].BodyHTML = render(comments[i].Body, comments[i].ImportedAuthor)
		}
		conversations.General = view.PullConversations(comments, who)
		conversations.Code = h.renderThreadConversations(r, refs, repo, pull, threads, lineComments, who)
		conversations.MarkNew(h.conversationReads(r.Context(), pull.ID, viewer))
	} else {
		bodyHTML = h.bodyRenderer(r, repo, pull.Body)(pull.Body, pull.ImportedAuthor)
		pullEvents, err = h.Services.PullEvent.ListFor(r.Context(), refs, pull.ID)
		if err != nil {
			slog.Warn("pull detail: timeline event list failed; rendering without them",
				"owner", owner, "repo", repoName, "pull_number", number, "error", err)
		}
		pullEvents = eventsFor(edits, pullEvents)
		pullEvents = slices.DeleteFunc(pullEvents, func(ev model.PullEvent) bool {
			if ev.Type != model.PullEventReverted {
				return false
			}
			_, err := h.Services.Pull.Get(r.Context(), owner, repoName, ev.PullNumber(), viewerOf(r))
			return err != nil
		})
	}

	mergeabilityBox := h.mergeBox(r.Context(), refs, repo, pull, st, heads, headStatuses, viewer, canWrite2, canManage2)

	seenParticipant := map[string]bool{}
	participants := make([]string, 0, len(comments)+len(reviews)+1)
	addParticipant := func(name string) {
		if name != "" && !seenParticipant[name] {
			seenParticipant[name] = true
			participants = append(participants, name)
		}
	}
	addParticipant(pull.AuthorName)
	for _, c := range rawComments {
		if c.DeletedAt == nil {
			addParticipant(c.AuthorName)
		}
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

	collaborators, err := h.Services.Repo.ListAssignable(r.Context(), repo)
	if err != nil {
		slog.Warn("pull detail: list collaborators failed", "owner", owner, "repo", repoName, "error", err)
	}
	collaborators = h.whoSee(r.Context(), pull, collaborators)

	teamRequests, err := h.Services.PullReview.ListTeamRequests(r.Context(), pull.ID)
	if err != nil {
		slog.Warn("pull detail: team review requests failed", "owner", owner, "repo", repoName, "error", err)
	}
	var requestableTeams []model.TeamRepoGrant
	if canWrite2 {
		if requestableTeams, err = h.Services.PullReview.RequestableTeams(r.Context(), repo, pull); err != nil {
			slog.Warn("pull detail: requestable teams failed", "owner", owner, "repo", repoName, "error", err)
		}
	}

	var headBranchAction string
	if canWrite2 && callerID != nil {
		headBranchAction = h.headBranchAction(r.Context(), refs, repo, pull, *callerID)
	}

	own, tab := checksBadge, ""
	if conversation {
		own |= convBadge
		tab = "/conversation"
	}
	chromeCounts := h.pullChromeCounts(r.Context(), refs, repo, owner, repoName, pull, pullViewer{viewer, canWrite2, readAt}, own)
	if conversation {
		chromeCounts.ConversationCounts = conversations.Counts()
	}
	chromeCounts.ChecksTotal, chromeCounts.ChecksPassed = checkCounts(headStatuses)
	chromeCounts.Blockers = blockerStrip(mergeabilityBox, owner, repoName, pull)
	chromeCounts.Stack = stackChain(owner, repoName, st, pull, tab)

	r = h.withAvatars(h.withOfferedNames(r, repo.ID), slices.Concat(participants, commentAuthors(comments), threadAuthors(conversations.Code), collaboratorUsernames(collaborators), usernames(pullAssignees))...)
	audience, err := h.pullAudience(r.Context(), repo, pull, viewerID)
	if err != nil {
		slog.Error("pull: who can see it", "repo_id", repo.ID, "number", pull.Number, "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	var confirm components.ConfirmFactors
	if canManage2 {
		confirm = h.confirmFactors(r, *callerID)
	}
	data := view.PullDetailData{
		BasePage: h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "pull_requests", canManage2).
			WithVisit("pull", pull.Title, fmt.Sprintf("/%s/%s/pulls/%d", owner, repoName, pull.Number), pull.Number),
		Repo:               *repo,
		Pull:               *pull,
		Owner:              owner,
		RepoName:           repoName,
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
		PullChromeCounts:   chromeCounts,
		AutoMergeEnabled:   pull.AutoMergeEnabled,
		AutoMergeStrategy:  pull.AutoMergeStrategy,
		Mergeability:       mergeabilityBox,
		HeadBranchAction:   headBranchAction,
		Conversations:      conversations,
		Audience:           audience,
		MaintainerEdits:    maintainerEditsView(edits, pull),
		CanManage:          canManage2,
		Confirm:            confirm,
		Deletion:           h.deletionStanding(r, repo, canManage2, model.ThreadKindPull, pull.Number, pull.AuthorID),
	}
	if conversation {
		h.render(w, r, pages.PullConversation(data))
		return
	}
	data.Activity = view.PullActivity(view.ActivitySource{
		Pull: *pull, Author: pull.AuthorName, Events: pullEvents, Reviews: reviews,
		Comments: rawComments, Threads: threads, LineComments: lineComments,
	})
	h.render(w, r, pages.PullDetail(data))
}

func (h *Handler) pullAudience(ctx context.Context, repo *model.Repository, pull *model.PullRequest, viewer *int64) (*view.PullAudience, error) {
	if !pull.Private() || viewer == nil {
		return nil, nil
	}
	var out *view.PullAudience
	for _, id := range []*int64{pull.Lists.Head, pull.Lists.Base} {
		if id == nil || out != nil && out.ListID == *id {
			continue
		}
		list, err := h.Services.InviteList.Get(ctx, repo, *viewer, *id)
		if err != nil {
			return nil, err
		}
		if out == nil {
			out = &view.PullAudience{ListID: list.ID, Names: list.Awake(), Manages: list.Changes() || list.Admin, CanReveal: list.Changes() && pull.State != model.PRStateOpen}
			continue
		}
		out.CanReveal = out.CanReveal && list.Changes()
		awake := list.Awake()
		out.Names = slices.DeleteFunc(out.Names, func(name string) bool { return !slices.Contains(awake, name) })
	}
	return out, nil
}

func (h *Handler) threadsWithComments(r *http.Request, repo *model.Repository, pull *model.PullRequest, viewerID int64) ([]model.PullReviewThread, []model.PullLineComment, error) {
	threads, err := h.Services.PullLineComment.ListThreads(r.Context(), pull.ID, viewerID)
	if err != nil {
		return nil, nil, err
	}
	comments, err := h.Services.PullLineComment.ListByPull(r.Context(), repo.OwnerName, repo.Name, pull.Number, viewerID)
	return threads, comments, err
}

func (h *Handler) renderThreadConversations(r *http.Request, refs service.RefView, repo *model.Repository, pull *model.PullRequest, threads []model.PullReviewThread, comments []model.PullLineComment, who view.ConversationViewer) []view.ThreadConversation {
	renderBody := h.bodyRenderer(r, repo, lineCommentBodies(comments)...)
	out := view.ThreadConversations(threads, comments, func(cs []model.PullLineComment) []view.RenderedLineComment {
		return h.lineCommentViews(r, refs, renderBody, repo.OwnerName, repo.Name, pull.HeadRef(), cs)
	}, who)
	snippets := h.Services.Code.ThreadSnippets(r.Context(), refs, pull, threads)
	for i := range out {
		out[i].SetSnippet(snippets[out[i].ID])
	}
	return out
}

func threadAuthors(conversations []view.ThreadConversation) []string {
	var out []string
	for _, t := range conversations {
		for _, c := range t.Comments {
			out = append(out, c.AuthorName)
		}
	}
	return out
}

func (h *Handler) headBranchAction(ctx context.Context, refs service.RefView, repo *model.Repository, pull *model.PullRequest, userID int64) string {
	if pull.State != model.PRStateMerged || pull.CrossRepo || repo.ContentReadOnly() {
		return ""
	}
	name := pull.HeadBranch
	if h.Services.Code.RefHash(ctx, refs, plumbing.NewBranchReferenceName(name)) == "" {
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
