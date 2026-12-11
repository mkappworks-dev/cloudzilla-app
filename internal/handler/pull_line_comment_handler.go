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
	"github.com/mkappworks-dev/cloudzilla-app/internal/markdown"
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

	comments, err := h.Services.PullLineComment.ListByPull(r.Context(), owner, repoName, number)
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
	var line int
	var threadID int64

	if isFormEncoded(r) || r.Header.Get("HX-Request") == "true" {
		if err := r.ParseForm(); err != nil {
			writeError(w, http.StatusBadRequest, "invalid form")
			return
		}
		threadID, _ = strconv.ParseInt(r.FormValue("thread_id"), 10, 64)
		path = r.FormValue("path")
		diffSide = r.FormValue("diff_side")
		line, _ = strconv.Atoi(r.FormValue("line"))
		if line <= 0 && threadID == 0 {
			writeError(w, http.StatusBadRequest, "invalid line number")
			return
		}
		body = r.FormValue("body")
	} else {
		var req struct {
			ThreadID int64  `json:"thread_id"`
			Path     string `json:"path"`
			DiffSide string `json:"diff_side"`
			Line     int    `json:"line"`
			Body     string `json:"body"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		threadID = req.ThreadID
		path = req.Path
		diffSide = req.DiffSide
		line = req.Line
		body = req.Body
	}

	comment, err := h.Services.PullLineComment.Create(r.Context(), owner, repoName, number, claims.UserID, claims.Username, threadID, path, diffSide, line, body)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		h.renderThread(w, r, repo, owner, repoName, number, comment.ThreadID, claims.UserID, threadRenderOpts{expanded: true, newSlot: threadID == 0})
		return
	}
	writeJSON(w, http.StatusCreated, comment)
}

func (h *Handler) GetLineCommentForm(w http.ResponseWriter, r *http.Request) {
	_, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	if _, ok := h.readableRepoJSON(w, r, owner, repoName); !ok {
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

	side := r.URL.Query().Get("side")
	if side == "" {
		side = "right"
	}
	if side != "left" && side != "right" {
		writeError(w, http.StatusBadRequest, "invalid side")
		return
	}

	h.render(w, r, fragments.LineCommentForm(view.LineCommentFormFragData{
		Side:       side,
		Owner:      owner,
		RepoName:   repoName,
		PullNumber: number,
		Path:       path,
		Line:       line,
	}))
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

	_, existing, ok := h.lineCommentOnURLPull(r.Context(), owner, repoName, number, id)
	if !ok {
		writeError(w, http.StatusNotFound, "comment not found")
		return
	}
	if existing.AuthorID != claims.UserID && !h.Services.Repo.CanWrite(r.Context(), repo, claims.UserID) {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}

	threadDeleted, err := h.Services.PullLineComment.Delete(r.Context(), owner, repoName, id)
	if err != nil {
		slog.Error("delete line comment failed", "owner", owner, "repo", repoName, "id", id, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		if threadDeleted {
			// An empty body swapped over the row removes it.
			w.WriteHeader(http.StatusOK)
			return
		}
		h.renderThread(w, r, repo, owner, repoName, number, existing.ThreadID, claims.UserID, threadRenderOpts{expanded: true})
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

	if _, _, ok := h.lineCommentOnURLPull(r.Context(), owner, repoName, number, id); !ok {
		writeError(w, http.StatusNotFound, "comment not found")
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
		h.renderThread(w, r, repo, owner, repoName, number, comment.ThreadID, claims.UserID, threadRenderOpts{expanded: true})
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

	pr, comment, ok := h.lineCommentOnURLPull(r.Context(), owner, repoName, number, id)
	if !ok {
		writeError(w, http.StatusNotFound, "comment not found")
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

	if !h.suggestionApplicable(w, r, owner, repoName, pr, comment.ThreadID) {
		return
	}

	author, err := h.Services.User.CommitAuthor(r.Context(), claims.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load user")
		return
	}
	upd, err := h.Services.Code.ApplySuggestion(
		owner, repoName, pr.HeadBranch, comment.Path,
		comment.Line, comment.SuggestionBody,
		author,
	)
	if err != nil {
		if errors.Is(err, service.ErrRefMoved) {
			writeError(w, http.StatusConflict, branchMovedMsg)
			return
		}
		if errors.Is(err, service.ErrSuggestionLFS) {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to apply suggestion: "+err.Error())
		return
	}
	h.Services.Push.AfterWebCommit(repo, webCommitActor(claims), upd)
	if _, err := h.Services.PullLineComment.MarkApplied(r.Context(), id, upd.New.String(), claims.UserID, claims.Username); err != nil {
		slog.Warn("apply suggestion: committed but not marked applied; the suggestion will still offer Apply",
			"owner", owner, "repo", repoName, "pull_number", number, "comment_id", id, "error", err)
	}

	w.WriteHeader(http.StatusNoContent)
}

// suggestionApplicable answers 409 for a suggestion whose thread is Outdated or anchored to an older version of the
// file, since its line number may no longer name the line it was written for.
func (h *Handler) suggestionApplicable(w http.ResponseWriter, r *http.Request, owner, repoName string, pr *model.PullRequest, threadID int64) bool {
	err := h.Services.PullLineComment.CheckApplicable(r.Context(), owner, repoName, pr, threadID)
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

// maxSuggestionBatch bounds one commit's size; more suggestions than this are not a review comment's worth.
const maxSuggestionBatch = 50

// ApplySuggestionBatch commits several suggestions to the head branch as one commit: all of them or none.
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
		pr, c, ok = h.lineCommentOnURLPull(r.Context(), owner, repoName, number, id)
		if !ok {
			writeError(w, http.StatusNotFound, fmt.Sprintf("comment %d not found", id))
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
		if !h.suggestionApplicable(w, r, owner, repoName, pr, c.ThreadID) {
			return
		}
		comments = append(comments, c)
		edits = append(edits, service.SuggestionEdit{Path: c.Path, Line: c.Line, Replacement: c.SuggestionBody})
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
	upd, err := h.Services.Code.ApplySuggestions(owner, repoName, pr.HeadBranch, edits, author)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrRefMoved):
			writeError(w, http.StatusConflict, branchMovedMsg)
		case errors.Is(err, service.ErrSuggestionConflict), errors.Is(err, service.ErrSuggestionLFS):
			writeError(w, http.StatusUnprocessableEntity, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "failed to apply suggestions: "+err.Error())
		}
		return
	}
	h.Services.Push.AfterWebCommit(repo, webCommitActor(claims), upd)
	for _, c := range comments {
		if _, err := h.Services.PullLineComment.MarkApplied(r.Context(), c.ID, upd.New.String(), claims.UserID, claims.Username); err != nil {
			slog.Warn("apply suggestions: committed but not marked applied; the suggestion will still offer Apply",
				"owner", owner, "repo", repoName, "pull_number", number, "comment_id", c.ID, "error", err)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

type threadRenderOpts struct {
	// expanded shows a resolved thread open.
	expanded bool
	// newSlot appends a fresh new-thread slot row after the thread, for the form that started it.
	newSlot bool
}

// renderThread answers a thread write with the thread, re-rendered.
func (h *Handler) renderThread(w http.ResponseWriter, r *http.Request, repo *model.Repository, owner, repoName string, number int, threadID, userID int64, opts threadRenderOpts) {
	pr, err := h.Services.Pull.Get(r.Context(), owner, repoName, number)
	if err != nil {
		writeError(w, http.StatusNotFound, "pull request not found")
		return
	}
	thread, err := h.Services.PullLineComment.GetThread(r.Context(), threadID)
	if err != nil || thread.PullID != pr.ID {
		writeError(w, http.StatusNotFound, "thread not found")
		return
	}
	all, _ := h.Services.PullLineComment.ListByPull(r.Context(), owner, repoName, number)
	var inThread []model.PullLineComment
	for _, c := range all {
		if c.ThreadID == threadID {
			inThread = append(inThread, c)
		}
	}
	frag := view.NewThreadFragData(owner, repoName, pr, view.RenderedThread{
		PullReviewThread: *thread,
		Comments:         h.lineCommentViews(r.Context(), owner, repoName, pr.HeadRef(), inThread),
	}, userID, h.Services.Repo.CanWrite(r.Context(), repo, userID))
	frag.Expanded = opts.expanded
	out := templ.Component(fragments.LineThread(frag))
	if opts.newSlot {
		out = templ.Join(out, fragments.LineCommentSlot(view.ThreadKeyOf(*thread)))
	}
	h.render(w, h.withAvatars(r, lineCommentAuthors(inThread)...), out)
}

// threadOnURLPull loads the pull request the URL names and review thread id, provided the thread is on that pull
// request. Thread IDs are global, so without this check access to one repo would reach threads in any other.
func (h *Handler) threadOnURLPull(ctx context.Context, owner, repoName string, number int, id int64) (*model.PullRequest, *model.PullReviewThread, bool) {
	pr, err := h.Services.Pull.Get(ctx, owner, repoName, number)
	if err != nil {
		return nil, nil, false
	}
	t, err := h.Services.PullLineComment.GetThread(ctx, id)
	if err != nil || t.RepoID != pr.RepoID || t.PullID != pr.ID {
		return nil, nil, false
	}
	return pr, t, true
}

// ResolveReviewThread and UnresolveReviewThread are allowed for the thread's starter, the pull request's author and
// writers, in any pull request state.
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
	pr, thread, ok := h.threadOnURLPull(r.Context(), owner, repoName, number, id)
	if !ok {
		writeError(w, http.StatusNotFound, "thread not found")
		return
	}
	if thread.StartedByID != claims.UserID && pr.AuthorID != claims.UserID && !h.Services.Repo.CanWrite(r.Context(), repo, claims.UserID) {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}

	if resolved {
		err = h.Services.PullLineComment.Resolve(r.Context(), id, claims.UserID, claims.Username)
	} else {
		err = h.Services.PullLineComment.Unresolve(r.Context(), id)
	}
	if err != nil {
		slog.Error("set thread resolved failed", "owner", owner, "repo", repoName, "thread", id, "resolved", resolved, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		h.renderThread(w, r, repo, owner, repoName, number, id, claims.UserID, threadRenderOpts{expanded: !resolved})
		return
	}
	updated, err := h.Services.PullLineComment.GetThread(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

// lineCommentViews renders each comment's markdown with its suggestion block taken out of the body, and for a pending
// suggestion reads the head-branch line it would replace.
func (h *Handler) lineCommentViews(ctx context.Context, owner, repoName, headBranch string, comments []model.PullLineComment) []RenderedLineComment {
	files := map[string][]string{}
	views := make([]RenderedLineComment, 0, len(comments))
	for _, c := range comments {
		v := RenderedLineComment{PullLineComment: c, BodyHTML: markdown.RenderCtx(ctx, service.WithoutSuggestion(c.Body))}
		if c.IsSuggestion && c.AppliedAt == nil && c.DiffSide == "right" {
			lines, read := files[c.Path]
			if !read {
				if raw, err := h.Services.Code.GetRawBlob(owner, repoName, headBranch, c.Path); err == nil {
					lines = strings.Split(string(raw), "\n")
				}
				files[c.Path] = lines
			}
			if c.Line >= 1 && c.Line <= len(lines) {
				v.Original, v.HasOriginal = lines[c.Line-1], true
			}
		}
		views = append(views, v)
	}
	return views
}

// lineCommentOnURLPull loads the pull request the URL names and line comment id,
// provided the comment is on that pull request. Comment IDs are global, so without
// this check access to one repo would reach line comments in any other.
func (h *Handler) lineCommentOnURLPull(ctx context.Context, owner, repoName string, number int, id int64) (*model.PullRequest, *model.PullLineComment, bool) {
	pr, err := h.Services.Pull.Get(ctx, owner, repoName, number)
	if err != nil {
		return nil, nil, false
	}
	c, err := h.Services.PullLineComment.GetComment(ctx, id)
	if err != nil || c.RepoID != pr.RepoID || c.PullID != pr.ID {
		return nil, nil, false
	}
	return pr, c, true
}
