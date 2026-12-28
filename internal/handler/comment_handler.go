package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

type createCommentRequest struct {
	Body string `json:"body"`
}

type createPullCommentRequest struct {
	createCommentRequest
	ParentID int64 `json:"parent_id"`
	Resolve  bool  `json:"resolve"`
}

func commentEventBody(body string) string {
	const max = 280
	r := []rune(strings.TrimSpace(body))
	if len(r) <= max {
		return string(r)
	}
	return string(r[:max]) + "…"
}

func (h *Handler) ListIssueComments(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	if _, ok := h.readableRepoJSON(w, r, owner, repoName); !ok {
		return
	}
	issueNumber, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid issue number")
		return
	}

	var callerID *int64
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		callerID = &claims.UserID
	}
	issue, err := h.Services.Issue.Get(r.Context(), owner, repoName, issueNumber, callerID)
	if err != nil {
		writeError(w, http.StatusNotFound, "issue not found")
		return
	}

	comments, err := h.Services.Comment.ListByIssue(r.Context(), issue.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list comments")
		return
	}
	writeJSON(w, http.StatusOK, comments)
}

func (h *Handler) CreateIssueComment(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return
	}
	issueNumber, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid issue number")
		return
	}

	hxRequest := r.Header.Get("HX-Request") == "true"
	formPost := !hxRequest && isFormEncoded(r)
	var body string
	if hxRequest || formPost {
		if err := r.ParseForm(); err != nil {
			writeError(w, http.StatusBadRequest, "invalid form")
			return
		}
		body = r.FormValue("body")
	} else {
		var req createCommentRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		body = req.Body
	}

	if strings.TrimSpace(body) == "" {
		writeError(w, http.StatusBadRequest, "body required")
		return
	}

	issue, err := h.Services.Issue.Get(r.Context(), owner, repoName, issueNumber, &claims.UserID)
	if err != nil {
		writeError(w, http.StatusNotFound, "issue not found")
		return
	}

	if issue.IsLocked {
		if !h.Services.Repo.CanManage(r.Context(), repo, claims.UserID) {
			writeError(w, http.StatusForbidden, "issue is locked")
			return
		}
	}

	comment, err := h.Services.Comment.CreateForIssue(r.Context(), *repo, issue.ID, issue.Number, claims.UserID, claims.Username, body)
	if refusedContribution(w, err) {
		return
	}
	if err != nil {
		slog.Error("create issue comment: store create failed",
			"owner", owner, "repo", repoName, "issue_number", issueNumber, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	concurrency.Go("notify.issue_comment", func() {
		h.Services.Notification.NotifyIssueComment(context.WithoutCancel(r.Context()), *repo, *issue, claims.UserID, claims.Username)
	})
	go h.Services.Webhook.Dispatch(repo.ID, "issue_comment", h.Services.Webhook.CommentPayload("created", *repo, *comment, issue, nil))

	repoID := repo.ID
	concurrency.Go("event.record.issue_comment", func() {
		h.Services.Event.Record(context.Background(), claims.UserID, claims.Username, &repoID, repoName, owner, model.EventComment, map[string]any{
			"number": issue.Number,
			"kind":   "issue",
			"body":   commentEventBody(body),
		})
	})

	if formPost {
		http.Redirect(w, r, "/"+owner+"/"+repoName+"/issues/"+strconv.Itoa(issue.Number)+"#comment-"+strconv.FormatInt(comment.ID, 10), http.StatusSeeOther)
		return
	}
	if hxRequest {
		h.render(w, h.withAvatars(r, comment.AuthorName), fragments.Comment(view.CommentFragData{
			Comment: view.RenderedComment{Comment: *comment, BodyHTML: h.bodyRenderer(r, repo, comment.Body)(comment.Body, comment.ImportedAuthor)},
		}))
		return
	}
	writeJSON(w, http.StatusCreated, comment)
}

func (h *Handler) CreatePullComment(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return
	}
	pullNumber, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pull request number")
		return
	}

	hxRequest := r.Header.Get("HX-Request") == "true"
	formPost := !hxRequest && isFormEncoded(r)
	var req createPullCommentRequest
	if hxRequest || formPost {
		if err := r.ParseForm(); err != nil {
			writeError(w, http.StatusBadRequest, "invalid form")
			return
		}
		req.Body = r.FormValue("body")
		req.Resolve = r.FormValue("resolve") == "true"
		if v := r.FormValue("parent_id"); v != "" {
			if req.ParentID, err = strconv.ParseInt(v, 10, 64); err != nil {
				writeError(w, http.StatusBadRequest, "invalid parent id")
				return
			}
		}
	} else {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}
	body := req.Body

	if strings.TrimSpace(body) == "" {
		writeError(w, http.StatusBadRequest, "body required")
		return
	}

	pull, err := h.Services.Pull.Get(r.Context(), owner, repoName, pullNumber, viewerOf(r))
	if err != nil {
		writeError(w, http.StatusNotFound, "pull request not found")
		return
	}

	if req.Resolve {
		if req.ParentID == 0 {
			writeError(w, http.StatusUnprocessableEntity, service.ErrResolveNeedsConversation.Error())
			return
		}
		if _, ok := h.resolvableConversation(w, r, repo, pull, req.ParentID, claims.UserID); !ok {
			return
		}
	}

	var comment *model.Comment
	if req.ParentID != 0 {
		comment, err = h.Services.Comment.ReplyForPull(r.Context(), *repo, pull.ID, pull.Number, req.ParentID, req.Resolve, claims.UserID, claims.Username, body)
	} else {
		comment, err = h.Services.Comment.CreateForPull(r.Context(), *repo, pull.ID, pull.Number, claims.UserID, claims.Username, body)
	}
	if errors.Is(err, service.ErrCommentNotFound) {
		writeError(w, http.StatusNotFound, "comment not found")
		return
	}
	if refusedContribution(w, err) {
		return
	}
	if err != nil {
		slog.Error("create pull comment: store create failed",
			"owner", owner, "repo", repoName, "pull_number", pullNumber, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	concurrency.Go("notify.pr_comment", func() {
		h.Services.Notification.NotifyPRComment(context.WithoutCancel(r.Context()), *repo, *pull, claims.UserID, claims.Username)
	})
	go h.Services.Webhook.DispatchPull(repo.ID, pull.ID, "issue_comment", h.Services.Webhook.CommentPayload("created", *repo, *comment, nil, pull))

	repoID := repo.ID
	concurrency.Go("event.record.pr_comment", func() {
		h.Services.Event.Record(context.Background(), claims.UserID, claims.Username, &repoID, repoName, owner, model.EventComment, map[string]any{
			"number": pull.Number,
			"kind":   "pull",
			"body":   commentEventBody(body),
		})
	})

	commentURL := "/" + owner + "/" + repoName + "/pulls/" + strconv.Itoa(pull.Number) + "/conversation#comment-" + strconv.FormatInt(comment.ID, 10)
	if formPost {
		http.Redirect(w, r, commentURL, http.StatusSeeOther)
		return
	}
	if hxRequest {
		if comment.ParentID != nil {
			if req.Resolve {
				toast(w, "success", movedToResolved)
			} else {
				toast(w, "success", "Reply posted")
			}
			h.renderPullConversation(w, r, repo, pull, comment.ID, view.ConversationCardState{Open: !req.Resolve})
			return
		}
		if strings.HasSuffix(r.Header.Get("HX-Target"), "#conv-open-list") {
			toast(w, "success", "Comment added")
		} else {
			toastWithLink(w, "Comment added", "View", commentURL)
		}
		h.render(w, h.withAvatars(r, comment.AuthorName), fragments.Conversation(view.PullConversation{
			ConversationViewer: h.conversationViewer(r, repo, pull, h.Services.Repo.CanWrite(r.Context(), repo, claims.UserID)),
			First:              view.RenderedComment{Comment: *comment, BodyHTML: h.bodyRenderer(r, repo, comment.Body)(comment.Body, comment.ImportedAuthor)},
		}))
		return
	}
	writeJSON(w, http.StatusCreated, comment)
}

func (h *Handler) resolvableConversation(w http.ResponseWriter, r *http.Request, repo *model.Repository, pull *model.PullRequest, id, userID int64) (*model.Comment, bool) {
	first, err := h.Services.Comment.PullConversation(r.Context(), pull.ID, id)
	if errors.Is(err, service.ErrCommentNotFound) {
		writeError(w, http.StatusNotFound, "comment not found")
		return nil, false
	}
	if err != nil {
		slog.Error("load conversation failed", "owner", repo.OwnerName, "repo", repo.Name, "comment_id", id, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return nil, false
	}
	if h.refusedByBan(w, r, repo, userID) {
		return nil, false
	}
	if !h.mayResolve(r.Context(), repo, pull, first.AuthorID, userID) {
		writeError(w, http.StatusForbidden, "forbidden")
		return nil, false
	}
	return first, true
}

func (h *Handler) ResolveConversation(w http.ResponseWriter, r *http.Request) {
	h.setConversationResolved(w, r, true)
}

func (h *Handler) UnresolveConversation(w http.ResponseWriter, r *http.Request) {
	h.setConversationResolved(w, r, false)
}

func (h *Handler) setConversationResolved(w http.ResponseWriter, r *http.Request, resolved bool) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	repo, ok := h.readableRepoJSON(w, r, chi.URLParam(r, "owner"), chi.URLParam(r, "repo"))
	if !ok {
		return
	}
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pull request number")
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "commentID"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid comment id")
		return
	}
	pull, err := h.Services.Pull.Get(r.Context(), repo.OwnerName, repo.Name, number, viewerOf(r))
	if err != nil {
		writeError(w, http.StatusNotFound, "pull request not found")
		return
	}
	first, ok := h.resolvableConversation(w, r, repo, pull, id, claims.UserID)
	if !ok {
		return
	}
	if first.ID != id {
		writeError(w, http.StatusUnprocessableEntity, service.ErrResolveReply.Error())
		return
	}

	message := movedToUnresolved
	if resolved {
		message = movedToResolved
		err = h.Services.Comment.Resolve(r.Context(), id, claims.UserID, claims.Username)
	} else {
		err = h.Services.Comment.Unresolve(r.Context(), id)
	}
	if err != nil {
		slog.Error("set conversation resolved failed", "owner", repo.OwnerName, "repo", repo.Name, "comment_id", id, "resolved", resolved, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		toast(w, "success", message)
		h.renderPullConversation(w, r, repo, pull, id, view.ConversationCardState{Open: !resolved, Reopened: !resolved})
		return
	}
	updated, err := h.Services.Comment.PullConversation(r.Context(), pull.ID, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

const (
	movedToResolved   = "Moved to Resolved"
	movedToUnresolved = "Moved to Unresolved"
)

func (h *Handler) conversationViewer(r *http.Request, repo *model.Repository, pull *model.PullRequest, canWrite bool) view.ConversationViewer {
	who := view.ConversationViewer{
		Owner: repo.OwnerName, RepoName: repo.Name, PullNumber: pull.Number, PullOpen: pull.State == model.PRStateOpen,
		ThreadResolvers: view.ThreadResolvers{PullAuthorID: pull.AuthorID, CanWrite: canWrite},
	}
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		n := h.commentNotice(r, repo, model.CommentSubject{Kind: model.OnPull, ID: pull.ID})
		who.ViewerID, who.Username, who.CantComment = n.Actor(claims.UserID), claims.Username, n.Refused()
	}
	return who
}

func (h *Handler) renderPullConversation(w http.ResponseWriter, r *http.Request, repo *model.Repository, pull *model.PullRequest, commentID int64, state view.ConversationCardState) {
	comments, err := h.Services.Comment.ListConversation(r.Context(), commentID)
	if err != nil || len(comments) == 0 {
		slog.Error("render pull conversation failed", "owner", repo.OwnerName, "repo", repo.Name, "comment_id", commentID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	render := h.bodyRenderer(r, repo, commentBodies(comments)...)
	rendered := make([]view.RenderedComment, len(comments))
	for i, c := range comments {
		rendered[i] = view.RenderedComment{Comment: c, BodyHTML: render(c.Body, c.ImportedAuthor)}
	}
	conversation := view.PullConversations(rendered, h.conversationViewer(r, repo, pull, h.Services.Repo.CanWrite(r.Context(), repo, viewerIDOf(r))))[0]
	conversation.ConversationCardState = state
	h.render(w, h.withAvatars(h.withOfferedNames(r, repo.ID), commentAuthors(rendered)...), fragments.Conversation(conversation))
}

func (h *Handler) UpdateComment(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "commentID"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid comment id")
		return
	}

	var body string
	if r.Header.Get("HX-Request") == "true" {
		if err := r.ParseForm(); err != nil {
			writeError(w, http.StatusBadRequest, "invalid form")
			return
		}
		body = r.FormValue("body")
	} else {
		var req createCommentRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		body = req.Body
	}

	if strings.TrimSpace(body) == "" {
		writeError(w, http.StatusBadRequest, "body required")
		return
	}

	_, pull, ok := h.commentOnURL(w, r, repo, id, claims.UserID)
	if !ok {
		return
	}
	if h.refusedByBan(w, r, repo, claims.UserID) {
		return
	}

	comment, err := h.Services.Comment.Update(r.Context(), id, claims.UserID, body)
	if err != nil {
		if err.Error() == "forbidden" {
			writeError(w, http.StatusForbidden, "forbidden")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to update comment")
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		if pull != nil {
			toast(w, "success", "Comment saved")
			h.renderPullConversation(w, r, repo, pull, comment.ID, view.ConversationCardState{Open: true})
			return
		}
		h.render(w, h.withAvatars(r, comment.AuthorName), fragments.Comment(view.CommentFragData{
			Comment: view.RenderedComment{Comment: *comment, BodyHTML: h.bodyRenderer(r, repo, comment.Body)(comment.Body, comment.ImportedAuthor)},
		}))
		return
	}
	writeJSON(w, http.StatusOK, comment)
}

func (h *Handler) DeleteComment(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	id, err := strconv.ParseInt(chi.URLParam(r, "commentID"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid comment id")
		return
	}

	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return
	}

	existing, pull, ok := h.commentOnURL(w, r, repo, id, claims.UserID)
	if !ok {
		return
	}
	if h.refusedByBan(w, r, repo, claims.UserID) {
		return
	}

	canWrite := h.Services.Repo.CanWrite(r.Context(), repo, claims.UserID)
	if existing.AuthorID != claims.UserID && !canWrite {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}

	conversationGone, err := h.Services.Comment.Delete(r.Context(), id)
	if errors.Is(err, service.ErrCommentNotFound) {
		writeError(w, http.StatusNotFound, "comment not found")
		return
	}
	if errors.Is(err, service.ErrReviewSummaryKept) {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete comment")
		return
	}
	if pull != nil && r.Header.Get("HX-Request") == "true" {
		toast(w, "success", "Comment deleted")
		conversation := existing.ID
		if existing.ParentID != nil {
			conversation = *existing.ParentID
		}
		if conversationGone {
			w.Header().Set("HX-Retarget", "#"+view.ConversationDOMID(conversation))
			w.Header().Set("HX-Reswap", "delete")
			w.WriteHeader(http.StatusOK)
			return
		}
		h.renderPullConversation(w, r, repo, pull, conversation, view.ConversationCardState{Open: true})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) commentOnURL(w http.ResponseWriter, r *http.Request, repo *model.Repository, id, viewerID int64) (*model.Comment, *model.PullRequest, bool) {
	notFound := func() (*model.Comment, *model.PullRequest, bool) {
		writeError(w, http.StatusNotFound, "comment not found")
		return nil, nil, false
	}
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		return notFound()
	}
	c, err := h.Services.Comment.GetByID(r.Context(), id)
	if err != nil || c.RepoID != repo.ID {
		return notFound()
	}
	if strings.Contains(chi.RouteContext(r.Context()).RoutePattern(), "/pulls/") {
		pull, err := h.Services.Pull.Get(r.Context(), repo.OwnerName, repo.Name, number, viewerOf(r))
		if err != nil || c.PullID == nil || *c.PullID != pull.ID {
			return notFound()
		}
		return c, pull, true
	}
	issue, err := h.Services.Issue.Get(r.Context(), repo.OwnerName, repo.Name, number, &viewerID)
	if err != nil || c.IssueID == nil || *c.IssueID != issue.ID {
		return notFound()
	}
	return c, nil, true
}

func (h *Handler) IssueCommentsFragment(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return
	}
	issueNumber, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid issue number")
		return
	}

	var callerID *int64
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		callerID = &claims.UserID
	}
	issue, err := h.Services.Issue.Get(r.Context(), owner, repoName, issueNumber, callerID)
	if err != nil {
		writeError(w, http.StatusNotFound, "issue not found")
		return
	}

	comments, err := h.Services.Comment.ListByIssue(r.Context(), issue.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load comments")
		return
	}

	if comments == nil {
		comments = []model.Comment{}
	}
	render := h.bodyRenderer(r, repo, commentBodies(comments)...)
	renderedComments := make([]RenderedComment, len(comments))
	for i, c := range comments {
		renderedComments[i] = RenderedComment{Comment: c, BodyHTML: render(c.Body, c.ImportedAuthor)}
	}
	h.render(w, h.withAvatars(h.withOfferedNames(r, repo.ID), commentAuthors(renderedComments)...), fragments.Comments(view.CommentsFragData{Comments: renderedComments}))
}
