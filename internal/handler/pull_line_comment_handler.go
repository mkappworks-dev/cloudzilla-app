package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

func (h *Handler) ListLineComments(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pull number")
		return
	}

	if _, ok := h.readableRepoJSON(w, r, owner, repoName); !ok {
		return
	}

	comments, err := h.Services.PullLineComment.ListByPull(r.Context(), owner, repoName, number, viewerIDOf(r))
	if err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	writeJSON(w, http.StatusOK, comments)
}

func (h *Handler) CreateLineComment(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pull number")
		return
	}

	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return
	}

	var path, diffSide, body string
	var startLine, line int
	var threadID int64
	var pending, resolve bool

	if isFormEncoded(r) || r.Header.Get("HX-Request") == "true" {
		if err := r.ParseForm(); err != nil {
			writeError(w, http.StatusBadRequest, "invalid form")
			return
		}
		threadID, _ = strconv.ParseInt(r.FormValue("thread_id"), 10, 64)
		path = r.FormValue("path")
		diffSide = r.FormValue("diff_side")
		line, _ = strconv.Atoi(r.FormValue("line"))
		startLine, _ = strconv.Atoi(r.FormValue("start_line"))
		if line <= 0 && threadID == 0 {
			writeError(w, http.StatusBadRequest, "invalid line number")
			return
		}
		body = r.FormValue("body")
		pending = r.FormValue("pending") == "true"
		resolve = r.FormValue("resolve") == "true"
	} else {
		var req struct {
			ThreadID  int64  `json:"thread_id"`
			Path      string `json:"path"`
			DiffSide  string `json:"diff_side"`
			StartLine int    `json:"start_line"`
			Line      int    `json:"line"`
			Body      string `json:"body"`
			Pending   bool   `json:"pending"`
			Resolve   bool   `json:"resolve"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		threadID = req.ThreadID
		path = req.Path
		diffSide = req.DiffSide
		startLine, line = req.StartLine, req.Line
		body = req.Body
		pending, resolve = req.Pending, req.Resolve
	}

	if resolve && pending {
		writeError(w, http.StatusUnprocessableEntity, "a pending reply can't resolve a conversation")
		return
	}
	var comment *model.PullLineComment
	switch {
	case resolve:
		if threadID != 0 {
			pr, thread, ok := h.threadOnURLPull(r.Context(), owner, repoName, number, threadID, claims.UserID)
			if !ok {
				writeError(w, http.StatusNotFound, "thread not found")
				return
			}
			if !h.mayResolve(r.Context(), repo, pr, thread.StartedByID, claims.UserID) {
				writeError(w, http.StatusForbidden, "forbidden")
				return
			}
		}
		comment, err = h.Services.PullLineComment.CreateResolving(r.Context(), owner, repoName, number, claims.UserID, claims.Username, threadID, body)
	case pending:
		comment, err = h.Services.PullLineComment.CreatePending(r.Context(), owner, repoName, number, claims.UserID, claims.Username, threadID, path, diffSide, startLine, line, body)
	default:
		comment, err = h.Services.PullLineComment.Create(r.Context(), owner, repoName, number, claims.UserID, claims.Username, threadID, path, diffSide, startLine, line, body)
	}
	if refusedContribution(w, err) {
		return
	}
	switch {
	case errors.Is(err, service.ErrContributionCheckFailed):
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	case errors.Is(err, service.ErrThreadNotFound):
		writeError(w, http.StatusNotFound, "thread not found")
		return
	case errors.Is(err, service.ErrPendingNotAllowed):
		writeError(w, http.StatusForbidden, err.Error())
		return
	case err != nil:
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		message := "Reply posted"
		if resolve {
			message = movedToResolved
		}
		h.renderThread(w, r, repo, owner, repoName, number, comment.ThreadID, claims.UserID, threadRenderOpts{message: message, expanded: !resolve, newSlot: threadID == 0, pendingChanged: comment.IsPending()})
		return
	}
	writeJSON(w, http.StatusCreated, comment)
}

func (h *Handler) GetLineCommentForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := middleware.ClaimsFromContext(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return
	}
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pull number")
		return
	}
	path := r.URL.Query().Get("path")
	line, _ := strconv.Atoi(r.URL.Query().Get("line"))
	if line <= 0 {
		writeError(w, http.StatusBadRequest, "invalid line number")
		return
	}
	startLine, _ := strconv.Atoi(r.URL.Query().Get("start_line"))
	if !service.ValidCommentRange(startLine, line) {
		writeError(w, http.StatusBadRequest, "invalid start line")
		return
	}

	side := r.URL.Query().Get("side")
	if side == "" {
		side = "right"
	}
	if side != "left" && side != "right" {
		writeError(w, http.StatusBadRequest, "invalid side")
		return
	}

	data := view.LineCommentFormFragData{
		Side:       side,
		Owner:      owner,
		RepoName:   repoName,
		PullNumber: number,
		Path:       path,
		StartLine:  startLine,
		Line:       line,
	}
	if pr, err := h.Services.Pull.Get(r.Context(), owner, repoName, number, viewerOf(r)); err == nil {
		userID := viewerIDOf(r)
		if n := h.commentNotice(r, repo, model.CommentSubject{Kind: model.OnPull, ID: pr.ID}); n.Refused() {
			writeError(w, http.StatusForbidden, n.Message)
			return
		}
		data.CanReview = view.CanReviewPull(pr, userID, h.Services.Repo.CanWrite(r.Context(), repo, userID))
		data.PendingCount = h.pendingCount(r.Context(), pr.ID, userID)
	}
	h.render(w, r, fragments.LineCommentForm(data))
}

func (h *Handler) DeleteLineComment(w http.ResponseWriter, r *http.Request) {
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
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pull number")
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid comment id")
		return
	}

	pr, existing, ok := h.lineCommentOnURLPull(r.Context(), owner, repoName, number, id, claims.UserID)
	if !ok {
		writeError(w, http.StatusNotFound, "comment not found")
		return
	}
	if h.refusedByBan(w, r, repo, claims.UserID) {
		return
	}
	// A writer's right to delete others' comments covers published ones only; a pending comment was 404 above unless it is theirs.
	if existing.AuthorID != claims.UserID && !h.Services.Repo.CanWrite(r.Context(), repo, claims.UserID) {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}

	threadDeleted, err := h.Services.PullLineComment.Delete(r.Context(), owner, repoName, id, claims.UserID)
	if err != nil {
		slog.Error("delete line comment failed", "owner", owner, "repo", repoName, "id", id, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		if threadDeleted {
			if onConversationTab(r) {
				toast(w, "success", commentDeleted)
			}
			var out templ.Component
			if existing.IsPending() {
				out = h.reviewControlsOOB(r, repo, owner, repoName, number, claims.UserID)
			} else {
				out = h.pullStatusPartial(r, repo, pr, claims.UserID)
			}
			// htmx skips the row's own swap when the body holds only partials.
			w.Header().Set("HX-Reswap", "delete")
			h.render(w, r, out)
			return
		}
		h.renderThread(w, r, repo, owner, repoName, number, existing.ThreadID, claims.UserID, threadRenderOpts{message: commentDeleted, expanded: true, pendingChanged: existing.IsPending()})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) UpdateLineComment(w http.ResponseWriter, r *http.Request) {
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
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pull number")
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid comment id")
		return
	}

	var body string
	if r.Header.Get("HX-Request") == "true" || isFormEncoded(r) {
		if err := r.ParseForm(); err != nil {
			writeError(w, http.StatusBadRequest, "invalid form")
			return
		}
		body = r.FormValue("body")
	} else {
		var req struct {
			Body string `json:"body"`
		}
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

	if _, _, ok := h.lineCommentOnURLPull(r.Context(), owner, repoName, number, id, claims.UserID); !ok {
		writeError(w, http.StatusNotFound, "comment not found")
		return
	}

	if h.refusedByBan(w, r, repo, claims.UserID) {
		return
	}
	comment, err := h.Services.PullLineComment.Update(r.Context(), id, claims.UserID, body)
	if err != nil {
		if err.Error() == "forbidden" {
			writeError(w, http.StatusForbidden, "forbidden")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to update comment")
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		h.renderThread(w, r, repo, owner, repoName, number, comment.ThreadID, claims.UserID, threadRenderOpts{message: "Comment saved", expanded: true, edited: true})
		return
	}
	writeJSON(w, http.StatusOK, comment)
}

func (h *Handler) ApplySuggestion(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	repo, ok := h.contentWritableRepoJSON(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pull number")
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid comment id")
		return
	}

	pr, comment, ok := h.lineCommentOnURLPull(r.Context(), owner, repoName, number, id, claims.UserID)
	if !ok {
		writeError(w, http.StatusNotFound, "comment not found")
		return
	}
	if comment.IsPending() {
		writeError(w, http.StatusUnprocessableEntity, service.ErrPendingSuggestion.Error())
		return
	}
	if !comment.IsSuggestion {
		writeError(w, http.StatusUnprocessableEntity, "comment is not a suggestion")
		return
	}
	// A left-side line numbers the base file, but applying edits the head branch.
	if comment.DiffSide != "right" {
		writeError(w, http.StatusUnprocessableEntity, "only right-side suggestions can be applied")
		return
	}
	if pr.State != "open" {
		writeError(w, http.StatusUnprocessableEntity, "cannot apply suggestion to a closed or merged pull request")
		return
	}
	if comment.AppliedAt != nil {
		writeError(w, http.StatusConflict, "this suggestion was already applied")
		return
	}
	if pr.CrossRepo {
		writeError(w, http.StatusUnprocessableEntity, crossRepoUpdateMessage)
		return
	}

	if !h.suggestionApplicable(w, r, owner, repoName, pr, comment.ThreadID, claims.UserID) {
		return
	}

	author, err := h.Services.User.CommitAuthor(r.Context(), claims.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load user")
		return
	}
	secrets := h.branchSecretScan(r.Context(), repo, pr.HeadBranch, claims.UserID)
	upd, err := h.Services.Code.ApplySuggestion(
		r.Context(), refs, pr.HeadBranch,
		service.SuggestionEdit{Path: comment.Path, StartLine: comment.StartLine, Line: comment.Line, Replacement: comment.SuggestionBody},
		author, h.pushCheck(r, repo, pr.HeadBranch, claims.UserID, service.ByServer, secrets),
	)
	if err != nil {
		if service.IsRuleRefusal(err) {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		if errors.Is(err, service.ErrRefMoved) {
			writeError(w, http.StatusConflict, branchMovedMsg)
			return
		}
		if errors.Is(err, service.ErrSuggestionLFS) || errors.Is(err, service.ErrTreeTooLarge) {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to apply suggestion: "+err.Error())
		return
	}
	h.Services.Push.AfterScannedCommit(r.Context(), repo, webCommitActor(claims), upd, secrets)
	if _, err := h.Services.PullLineComment.MarkApplied(r.Context(), id, upd.New.String(), claims.UserID, claims.Username); err != nil {
		slog.Warn("apply suggestion: committed but not marked applied; the suggestion will still offer Apply",
			"owner", owner, "repo", repoName, "pull_number", number, "comment_id", id, "error", err)
	}

	w.WriteHeader(http.StatusNoContent)
}

// Answers 409 for a suggestion whose thread is Outdated or anchored to an older version of the file, since its line number
// may no longer name the line it was written for.
func (h *Handler) suggestionApplicable(w http.ResponseWriter, r *http.Request, owner, repoName string, pr *model.PullRequest, threadID, viewerID int64) bool {
	err := h.Services.PullLineComment.CheckApplicable(r.Context(), owner, repoName, pr, threadID, viewerID)
	switch {
	case err == nil:
		return true
	case errors.Is(err, service.ErrThreadOutdated), errors.Is(err, service.ErrThreadStale):
		writeError(w, http.StatusConflict, "this suggestion's line has changed; reload the Files tab")
	default:
		slog.Error("apply suggestion: check thread anchor failed", "owner", owner, "repo", repoName, "thread_id", threadID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to check suggestion")
	}
	return false
}

const maxSuggestionBatch = 50

// One commit: all of the suggestions or none.
func (h *Handler) ApplySuggestionBatch(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	repo, ok := h.contentWritableRepoJSON(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pull number")
		return
	}

	var ids []int64
	if isFormEncoded(r) || r.Header.Get("HX-Request") == "true" {
		if err := r.ParseForm(); err != nil {
			writeError(w, http.StatusBadRequest, "invalid form")
			return
		}
		for _, f := range strings.Split(r.FormValue("ids"), ",") {
			if id, err := strconv.ParseInt(strings.TrimSpace(f), 10, 64); err == nil {
				ids = append(ids, id)
			}
		}
	} else {
		var req struct {
			IDs []int64 `json:"ids"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		ids = req.IDs
	}
	ids = slices.Compact(slices.Sorted(slices.Values(ids)))
	if len(ids) == 0 || len(ids) > maxSuggestionBatch {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("send between 1 and %d suggestion ids", maxSuggestionBatch))
		return
	}

	var pr *model.PullRequest
	comments := make([]*model.PullLineComment, 0, len(ids))
	edits := make([]service.SuggestionEdit, 0, len(ids))
	for _, id := range ids {
		var c *model.PullLineComment
		pr, c, ok = h.lineCommentOnURLPull(r.Context(), owner, repoName, number, id, claims.UserID)
		if !ok {
			writeError(w, http.StatusNotFound, fmt.Sprintf("comment %d not found", id))
			return
		}
		if c.IsPending() {
			writeError(w, http.StatusUnprocessableEntity, service.ErrPendingSuggestion.Error())
			return
		}
		if !c.IsSuggestion || c.DiffSide != "right" {
			writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("comment %d is not a right-side suggestion", id))
			return
		}
		if c.AppliedAt != nil {
			writeError(w, http.StatusConflict, fmt.Sprintf("suggestion %d was already applied", id))
			return
		}
		if !h.suggestionApplicable(w, r, owner, repoName, pr, c.ThreadID, claims.UserID) {
			return
		}
		comments = append(comments, c)
		edits = append(edits, service.SuggestionEdit{Path: c.Path, StartLine: c.StartLine, Line: c.Line, Replacement: c.SuggestionBody})
	}
	if pr.CrossRepo {
		writeError(w, http.StatusUnprocessableEntity, crossRepoUpdateMessage)
		return
	}
	if pr.State != model.PRStateOpen {
		writeError(w, http.StatusUnprocessableEntity, "cannot apply suggestions to a closed or merged pull request")
		return
	}

	author, err := h.Services.User.CommitAuthor(r.Context(), claims.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load user")
		return
	}
	secrets := h.branchSecretScan(r.Context(), repo, pr.HeadBranch, claims.UserID)
	upd, err := h.Services.Code.ApplySuggestions(r.Context(), refs, pr.HeadBranch, edits, author, h.pushCheck(r, repo, pr.HeadBranch, claims.UserID, service.ByServer, secrets))
	if err != nil {
		switch {
		case service.IsRuleRefusal(err):
			writeError(w, http.StatusUnprocessableEntity, err.Error())
		case errors.Is(err, service.ErrRefMoved):
			writeError(w, http.StatusConflict, branchMovedMsg)
		case errors.Is(err, service.ErrSuggestionConflict), errors.Is(err, service.ErrSuggestionLFS), errors.Is(err, service.ErrTreeTooLarge):
			writeError(w, http.StatusUnprocessableEntity, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "failed to apply suggestions: "+err.Error())
		}
		return
	}
	h.Services.Push.AfterScannedCommit(r.Context(), repo, webCommitActor(claims), upd, secrets)
	for _, c := range comments {
		if _, err := h.Services.PullLineComment.MarkApplied(r.Context(), c.ID, upd.New.String(), claims.UserID, claims.Username); err != nil {
			slog.Warn("apply suggestions: committed but not marked applied; the suggestion will still offer Apply",
				"owner", owner, "repo", repoName, "pull_number", number, "comment_id", c.ID, "error", err)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

const commentDeleted = "Comment deleted"

func onConversationTab(r *http.Request) bool { return r.URL.Query().Get("view") == "conversation" }

type threadRenderOpts struct {
	message  string
	reopened bool
	expanded bool
	newSlot  bool
	// pendingChanged re-renders the review button and dialog, since both show the pending count.
	pendingChanged bool
	edited         bool
}

// An edit or a pending comment can't change what blocks the merge, so neither pays for the header's merge inputs.
func (o threadRenderOpts) changesStatus() bool { return !o.edited && !o.pendingChanged }

func (h *Handler) renderThread(w http.ResponseWriter, r *http.Request, repo *model.Repository, owner, repoName string, number int, threadID, userID int64, opts threadRenderOpts) {
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	pr, err := h.Services.Pull.Get(r.Context(), owner, repoName, number, viewerOf(r))
	if err != nil {
		writeError(w, http.StatusNotFound, "pull request not found")
		return
	}
	thread, err := h.Services.PullLineComment.GetThread(r.Context(), threadID, userID)
	if err != nil || thread.PullID != pr.ID {
		writeError(w, http.StatusNotFound, "thread not found")
		return
	}
	all, _ := h.Services.PullLineComment.ListByPull(r.Context(), owner, repoName, number, userID)
	var inThread []model.PullLineComment
	for _, c := range all {
		if c.ThreadID == threadID {
			inThread = append(inThread, c)
		}
	}
	var status templ.Component = templ.NopComponent
	if opts.changesStatus() {
		status = h.pullStatusPartial(r, repo, pr, userID)
	}
	if onConversationTab(r) {
		toast(w, "success", opts.message)
		who := h.conversationViewer(r, repo, pr, h.Services.Repo.CanWrite(r.Context(), repo, userID))
		cards := h.renderThreadConversations(r, refs, repo, pr, []model.PullReviewThread{*thread}, inThread, who)
		if len(cards) == 0 {
			w.WriteHeader(http.StatusOK)
			return
		}
		cards[0].ConversationCardState = view.ConversationCardState{Open: opts.expanded, Reopened: opts.reopened}
		h.render(w, h.withAvatars(h.withOfferedNames(r, repo.ID), lineCommentAuthors(inThread)...), templ.Join(fragments.ThreadConversation(cards[0]), status))
		return
	}
	notice := h.commentNotice(r, repo, model.CommentSubject{Kind: model.OnPull, ID: pr.ID})
	frag := view.NewThreadFragData(owner, repoName, pr, view.RenderedThread{
		PullReviewThread: *thread,
		Comments:         h.lineCommentViews(r, refs, h.bodyRenderer(r, repo, lineCommentBodies(inThread)...), owner, repoName, pr.HeadRef(), inThread),
	}, notice.Actor(userID), h.Services.Repo.CanWrite(r.Context(), repo, userID)).WithCommenting(notice).WithPending(h.pendingCount(r.Context(), pr.ID, userID))
	frag.Expanded = opts.expanded
	out := templ.Join(fragments.LineThread(frag), status)
	if opts.newSlot {
		out = templ.Join(out, fragments.LineCommentSlot(view.ThreadKeyOf(*thread)))
	}
	if opts.pendingChanged {
		out = templ.Join(out, h.reviewControlsOOB(r, repo, owner, repoName, number, userID))
	}
	h.render(w, h.withAvatars(h.withOfferedNames(r, repo.ID), lineCommentAuthors(inThread)...), out)
}

// Thread IDs are global, so without the pull request check access to one repo would reach threads in any other; without the
// visibility check, a thread of another user's pending comments would answer.
func (h *Handler) threadOnURLPull(ctx context.Context, owner, repoName string, number int, id, viewerID int64) (*model.PullRequest, *model.PullReviewThread, bool) {
	pr, err := h.Services.Pull.Get(ctx, owner, repoName, number, &viewerID)
	if err != nil {
		return nil, nil, false
	}
	t, err := h.Services.PullLineComment.GetThread(ctx, id, viewerID)
	if err != nil || t.RepoID != pr.RepoID || t.PullID != pr.ID {
		return nil, nil, false
	}
	return pr, t, true
}

func (h *Handler) mayResolve(ctx context.Context, repo *model.Repository, pr *model.PullRequest, startedByID, userID int64) bool {
	return startedByID == userID || pr.AuthorID == userID || h.Services.Repo.CanWrite(ctx, repo, userID)
}

func (h *Handler) ResolveReviewThread(w http.ResponseWriter, r *http.Request) {
	h.setThreadResolved(w, r, true)
}

func (h *Handler) UnresolveReviewThread(w http.ResponseWriter, r *http.Request) {
	h.setThreadResolved(w, r, false)
}

func (h *Handler) setThreadResolved(w http.ResponseWriter, r *http.Request, resolved bool) {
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
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pull number")
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid thread id")
		return
	}
	pr, thread, ok := h.threadOnURLPull(r.Context(), owner, repoName, number, id, claims.UserID)
	if !ok {
		writeError(w, http.StatusNotFound, "thread not found")
		return
	}
	if h.refusedByBan(w, r, repo, claims.UserID) {
		return
	}
	if !h.mayResolve(r.Context(), repo, pr, thread.StartedByID, claims.UserID) {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}

	if resolved {
		err = h.Services.PullLineComment.Resolve(r.Context(), id, claims.UserID, claims.Username)
		if errors.Is(err, service.ErrThreadPending) {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
	} else {
		err = h.Services.PullLineComment.Unresolve(r.Context(), id)
	}
	if err != nil {
		slog.Error("set thread resolved failed", "owner", owner, "repo", repoName, "thread", id, "resolved", resolved, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		message := movedToUnresolved
		if resolved {
			message = movedToResolved
		}
		h.renderThread(w, r, repo, owner, repoName, number, id, claims.UserID, threadRenderOpts{message: message, expanded: !resolved, reopened: !resolved})
		return
	}
	updated, err := h.Services.PullLineComment.GetThread(r.Context(), id, claims.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func lineCommentBodies(comments []model.PullLineComment) []string {
	out := make([]string, len(comments))
	for i, c := range comments {
		out[i] = service.WithoutSuggestion(c.Body)
	}
	return out
}

func (h *Handler) lineCommentViews(r *http.Request, refs service.RefView, renderBody bodyRender, owner, repoName, headBranch string, comments []model.PullLineComment) []RenderedLineComment {
	files := map[string][]string{}
	views := make([]RenderedLineComment, 0, len(comments))
	for _, c := range comments {
		v := RenderedLineComment{PullLineComment: c, BodyHTML: renderBody(service.WithoutSuggestion(c.Body), c.ImportedAuthor)}
		if c.IsSuggestion && c.AppliedAt == nil && c.DiffSide == "right" {
			lines, read := files[c.Path]
			if !read {
				if raw, err := h.Services.Code.GetRawBlob(r.Context(), refs, headBranch, c.Path); err == nil {
					lines = strings.Split(string(raw), "\n")
				}
				files[c.Path] = lines
			}
			if c.Line >= 1 && c.Line <= len(lines) {
				v.Original, v.HasOriginal = strings.Join(lines[c.FirstLine()-1:c.Line], "\n"), true
			}
		}
		views = append(views, v)
	}
	return views
}

// Comment IDs are global, so without the pull request check access to one repo would reach line comments in any other;
// without the visibility check, another user's pending comment would answer.
func (h *Handler) lineCommentOnURLPull(ctx context.Context, owner, repoName string, number int, id, viewerID int64) (*model.PullRequest, *model.PullLineComment, bool) {
	pr, err := h.Services.Pull.Get(ctx, owner, repoName, number, &viewerID)
	if err != nil {
		return nil, nil, false
	}
	c, err := h.Services.PullLineComment.GetComment(ctx, id, viewerID)
	if err != nil || c.RepoID != pr.RepoID || c.PullID != pr.ID {
		return nil, nil, false
	}
	return pr, c, true
}

func (h *Handler) reviewControlsOOB(r *http.Request, repo *model.Repository, owner, repoName string, number int, userID int64) templ.Component {
	pr, err := h.Services.Pull.Get(r.Context(), owner, repoName, number, viewerOf(r))
	if err != nil {
		return templ.NopComponent
	}
	return fragments.PullReviewControls(fragments.PullChromeData{
		Base:         basePage(r, h.Services),
		OwnerName:    owner,
		Repo:         repo,
		Pull:         pr,
		CanWrite:     h.Services.Repo.CanWrite(r.Context(), repo, userID),
		PendingCount: h.pendingCount(r.Context(), pr.ID, userID),
	})
}

// pullStatusPartial re-renders the header's status, since a branch rule can block the merge on unresolved conversations.
func (h *Handler) pullStatusPartial(r *http.Request, repo *model.Repository, pr *model.PullRequest, userID int64) templ.Component {
	if pr.State != model.PRStateOpen {
		return templ.NopComponent
	}
	ctx, owner, repoName := r.Context(), repo.OwnerName, repo.Name
	refs, err := h.Services.RefAccess.View(ctx, repo, &userID)
	if err != nil {
		slog.Warn("pull status: view failed; the header keeps its old status", "owner", owner, "repo", repoName, "pull_number", pr.Number, "error", err)
		return templ.NopComponent
	}
	head, _, err := h.Services.Code.ResolveRef(ctx, refs, pr.HeadRef())
	if err != nil {
		slog.Warn("pull status: ref resolution failed; the header keeps its old status", "owner", owner, "repo", repoName, "pull_number", pr.Number, "error", err)
		return templ.NopComponent
	}
	tab := "/files"
	if onConversationTab(r) {
		tab = "/conversation"
	}
	st := h.pullStack(ctx, refs, pr)
	blockers := h.pullBlockers(ctx, refs, repo, owner, repoName, pr, st, h.Services.Repo.CanWrite(ctx, repo, userID), h.Services.Repo.CanManage(ctx, repo, userID))
	return fragments.PullStatusPartial(stackChain(owner, repoName, st, pr, tab), h.ciBadge(ctx, refs, repo, head.Hash.String()), blockers)
}

func (h *Handler) pendingCount(ctx context.Context, pullID, userID int64) int {
	if userID == 0 {
		return 0
	}
	n, err := h.Services.PullReview.PendingCount(ctx, pullID, userID)
	if err != nil {
		slog.Warn("pending review count failed", "pull_id", pullID, "user_id", userID, "error", err)
	}
	return n
}
