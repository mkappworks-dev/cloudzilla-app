package handler

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

type addToQueueRequest struct {
	MergeStrategy  string `json:"merge_strategy"`
	MergeTitle     string `json:"merge_title"`
	MergeMessage   string `json:"merge_message"`
	PublishPrivate bool   `json:"publish_private"`
	HeadSHA        string `json:"head_sha"`
	// The heads of those below it in its Stack, lowest first.
	StackHeadSHAs []string `json:"stack_head_shas"`
}

type queuePullResponse struct {
	Number  int    `json:"number"`
	Title   string `json:"title,omitempty"`
	HeadSHA string `json:"head_sha"`
}

type queueChecksResponse struct {
	Total  int      `json:"total"`
	Passed int      `json:"passed"`
	Failed []string `json:"failed"`
}

// queueEntryResponse is only Place and Private for an entry that the caller can't see.
type queueEntryResponse struct {
	Place         int                  `json:"place,omitempty"`
	Private       bool                 `json:"private"`
	State         string               `json:"state,omitempty"`
	WaitsFor      string               `json:"waits_for,omitempty"`
	Pulls         []queuePullResponse  `json:"pulls,omitempty"`
	MergeStrategy string               `json:"merge_strategy,omitempty"`
	AddedBy       string               `json:"added_by,omitempty"`
	AddedAt       *time.Time           `json:"added_at,omitempty"`
	BaseSHA       string               `json:"base_sha,omitempty"`
	CommitSHA     string               `json:"commit_sha,omitempty"`
	Checks        *queueChecksResponse `json:"checks,omitempty"`
}

type mergeQueueResponse struct {
	Branch         string               `json:"branch"`
	Enabled        bool                 `json:"enabled"`
	Builds         int                  `json:"builds,omitempty"`
	TimeoutMinutes int                  `json:"timeout_minutes,omitempty"`
	Entries        []queueEntryResponse `json:"entries"`
}

func newQueueEntryResponse(e *model.MergeQueueEntry) queueEntryResponse {
	out := queueEntryResponse{
		State: string(e.State), MergeStrategy: e.Strategy, AddedBy: e.AddedByName, AddedAt: &e.CreatedAt, CommitSHA: e.CommitSHA,
	}
	if e.CommitSHA != "" {
		out.BaseSHA = e.BaseSHA
	}
	out.WaitsFor, _, _ = strings.Cut(e.Note, " ")
	for _, m := range e.Pulls {
		out.Pulls = append(out.Pulls, queuePullResponse{Number: m.Number, HeadSHA: m.HeadSHA})
	}
	return out
}

func (h *Handler) queuePullRequest(w http.ResponseWriter, r *http.Request) (repo *model.Repository, pr *model.PullRequest, claims middleware.Claims, ok bool) {
	claims, ok = middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return nil, nil, claims, false
	}
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pull request number")
		return nil, nil, claims, false
	}
	if repo, ok = h.writableRepoJSON(w, r, chi.URLParam(r, "owner"), chi.URLParam(r, "repo"), claims.UserID); !ok {
		return nil, nil, claims, false
	}
	pr, err = h.Services.Pull.Get(r.Context(), repo.OwnerName, repo.Name, number, viewerOf(r))
	if err != nil {
		writeError(w, http.StatusNotFound, "pull request not found")
		return nil, nil, claims, false
	}
	return repo, pr, claims, true
}

func (h *Handler) mergeQueueError(w http.ResponseWriter, r *http.Request, err error) {
	if refusal := refusalOf(err); refusal != nil {
		writeError(w, refusal.status, refusal.msg)
		return
	}
	if errors.Is(err, service.ErrForbidden) {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}
	slog.Error("merge queue", "method", r.Method, "path", r.URL.Path, "error", err)
	writeError(w, http.StatusInternalServerError, "internal server error")
}

func (h *Handler) AddToMergeQueue(w http.ResponseWriter, r *http.Request) {
	repo, pr, claims, ok := h.queuePullRequest(w, r)
	if !ok {
		return
	}
	var req addToQueueRequest
	var approves []string
	htmx := r.Header.Get("HX-Request") == "true"
	if htmx {
		if err := r.ParseForm(); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		req = addToQueueRequest{
			MergeStrategy: r.PostFormValue("merge_strategy"), MergeTitle: r.PostFormValue("merge_title"), MergeMessage: r.PostFormValue("merge_message"),
			PublishPrivate: r.PostFormValue("publish_private") == "true", HeadSHA: r.PostFormValue("head_sha"), StackHeadSHAs: pageStackHeads(r),
		}
		approves = strings.Split(r.PostFormValue("approves_runs"), ",")
	} else if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	} else {
		approves = append(slices.Clone(req.StackHeadSHAs), req.HeadSHA)
	}
	if req.PublishPrivate && claims.FromApp() {
		writeError(w, http.StatusForbidden, "an app can't agree to publish private commits; add it on the web or with a personal access token")
		return
	}
	if len(req.MergeTitle)+len(req.MergeMessage) > maxMergeMessage {
		writeError(w, http.StatusUnprocessableEntity, "the merge commit message is too long")
		return
	}
	message, err := mergeCommitMessage(req.MergeTitle, req.MergeMessage)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if htmx && req.HeadSHA == "" {
		writeError(w, http.StatusConflict, service.ErrHeadMoved.Error())
		return
	}
	_, branch, err := h.Services.MergeQueue.RuleFor(r.Context(), pr)
	if err != nil {
		h.mergeQueueError(w, r, err)
		return
	}
	// No token may approve a fork's Run on the Run page either.
	if claims.Scoped {
		approves = nil
	}
	e, err := h.Services.MergeQueue.Add(r.Context(), repo, pr, service.QueueAsk{
		Strategy: req.MergeStrategy, Message: message, Publish: service.PublishAnswer(req.PublishPrivate),
		Actor: service.CloseActor{UserID: claims.UserID, Username: claims.Username, Targets: claims.Targets},
		Seen:  service.SeenHeads{Head: req.HeadSHA, Below: req.StackHeadSHAs}, Approves: approves,
	})
	if htmx && errors.Is(err, service.ErrRunUnapproved) {
		writeError(w, http.StatusConflict, "adding this needs your approval for Runs of a commit from a fork, and the page didn't say so: reload the page and look at the commit first")
		return
	}
	if err != nil {
		h.mergeQueueError(w, r, err)
		return
	}
	if htmx {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	entry := newQueueEntryResponse(e)
	entry.Private = pr.Private()
	writeJSON(w, http.StatusCreated, struct {
		Branch string `json:"branch"`
		queueEntryResponse
	}{branch, entry})
}

func (h *Handler) RemoveFromMergeQueue(w http.ResponseWriter, r *http.Request) {
	repo, pr, claims, ok := h.queuePullRequest(w, r)
	if !ok {
		return
	}
	err := h.Services.MergeQueue.Remove(r.Context(), repo, pr, service.CloseActor{UserID: claims.UserID, Username: claims.Username, Targets: claims.Targets})
	if err != nil {
		h.mergeQueueError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) GetMergeQueue(w http.ResponseWriter, r *http.Request) {
	repo, ok := h.readableRepoJSON(w, r, chi.URLParam(r, "owner"), chi.URLParam(r, "repo"))
	if !ok {
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	branch := r.URL.Query().Get("branch")
	if branch == "" {
		branch = repo.DefaultBranch
	}
	line, err := h.Services.MergeQueue.Line(r.Context(), refs, repo, branch)
	if errors.Is(err, service.ErrRefNotFound) {
		writeError(w, http.StatusNotFound, "branch not found")
		return
	}
	if err != nil {
		h.mergeQueueError(w, r, err)
		return
	}
	out := mergeQueueResponse{Branch: branch, Enabled: line.Rule != nil, Entries: []queueEntryResponse{}}
	if line.Rule != nil {
		out.Builds, out.TimeoutMinutes = line.Rule.MergeQueueBuilds, line.Rule.MergeQueueTimeoutMinutes
	}
	for i, p := range line.Places {
		entry := queueEntryResponse{Private: true}
		if p.Entry != nil {
			entry = newQueueEntryResponse(p.Entry)
			for j := range entry.Pulls {
				entry.Pulls[j].Title = p.Pulls[j].Title
				entry.Private = entry.Private || p.Pulls[j].Private()
			}
			if p.Entry.TestedSHA != "" {
				entry.Checks = &queueChecksResponse{Total: p.Checks.Total, Passed: p.Checks.Passed, Failed: append([]string{}, p.Checks.Failed...)}
			}
		}
		entry.Place = i + 1
		out.Entries = append(out.Entries, entry)
	}
	writeJSON(w, http.StatusOK, out)
}
