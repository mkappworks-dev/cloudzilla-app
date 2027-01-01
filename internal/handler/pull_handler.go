package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

const crossRepoUpdateMessage = "the head branch is in another repository: update it there"

type createPRRequest struct {
	Title      string `json:"title"`
	Body       string `json:"body"`
	HeadBranch string `json:"head_branch"`
	BaseBranch string `json:"base_branch"`
	IsDraft    bool   `json:"is_draft"`
	// HeadRepo is "owner/name" of the repository holding HeadBranch; empty means the base itself.
	HeadRepo             string `json:"head_repo"`
	AllowMaintainerEdits bool   `json:"allow_maintainer_edits"`
}

type updatePRRequest struct {
	State             string  `json:"state"`
	Title             *string `json:"title"`
	Body              *string `json:"body"`
	MergeStrategy     string  `json:"merge_strategy"`
	MergeTitle        string  `json:"merge_title"`
	MergeMessage      string  `json:"merge_message"`
	IsDraft           *bool   `json:"is_draft"`
	AutoMerge         string  `json:"auto_merge"` // "enable"; any other non-empty value disables
	AutoMergeStrategy string  `json:"auto_merge_strategy"`
	PublishPrivate    bool    `json:"publish_private"`
	// On its own, since people who may send nothing else of this may send it.
	AllowMaintainerEdits *bool `json:"allow_maintainer_edits"`
}

var autoMergeAuthor = service.GitAuthor{Name: "auto-merge", Email: "auto-merge@localhost"}

func (h *Handler) ListPulls(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repo := chi.URLParam(r, "repo")
	found, ok := h.readableRepoJSON(w, r, owner, repo)
	if !ok {
		return
	}
	refs, ok := h.refView(w, r, found)
	if !ok {
		return
	}
	state, ok := listStateParam(w, r, "open", "closed", "merged")
	if !ok {
		return
	}
	paging, msg := parsePageParams(r.URL.Query())
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	prs, total, err := h.Services.Pull.ListPage(r.Context(), refs, state, paging.perPage, paging.offset())
	if err != nil {
		slog.Error("list pulls failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	setPageHeaders(w, r, paging, total, false)
	writeJSON(w, http.StatusOK, prs)
}

func (h *Handler) GetPull(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repo := chi.URLParam(r, "repo")
	if _, ok := h.readableRepoJSON(w, r, owner, repo); !ok {
		return
	}
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pull number")
		return
	}
	pr, err := h.Services.Pull.Get(r.Context(), owner, repo, number, viewerOf(r))
	if err != nil {
		writeError(w, http.StatusNotFound, "pull request not found")
		return
	}
	h.hidePullHead(r, pr)
	writeJSON(w, http.StatusOK, pr)
}

func (h *Handler) CreatePull(w http.ResponseWriter, r *http.Request) {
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
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}

	var req createPRRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.AllowMaintainerEdits && writeMaintainerEditsError(w, h.mayAllowMaintainerEdits(r.Context(), repo, req.HeadRepo, req.HeadBranch, claims)) {
		return
	}
	pr, err := h.Services.Pull.CreateFromHead(r.Context(), owner, repoName, req.HeadRepo, claims.UserID, req.Title, req.Body, req.HeadBranch, req.BaseBranch, req.IsDraft, claims.Targets)
	if err != nil {
		if status, msg := pullCreateRefusal(err, req.BaseBranch); status != 0 {
			writeError(w, status, msg)
			return
		}
		slog.Error("create pull: service create failed",
			"owner", owner, "repo", repoName, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	if req.AllowMaintainerEdits {
		h.allowOnCreate(r.Context(), repo, pr, claims)
	}
	h.pullOpened(r.Context(), refs, repo, pr, claims)
	h.Services.HeadGrant.Show(r.Context(), pr, &claims.UserID)
	writeJSON(w, http.StatusCreated, pr)
}

// pullCreateRefusal answers 0 for an error that is the server's.
func pullCreateRefusal(err error, base string) (status int, msg string) {
	if msg := service.ContributionRefusal(err); msg != "" {
		return http.StatusForbidden, msg
	}
	switch {
	case errors.Is(err, service.ErrPullForbidden):
		return http.StatusForbidden, "forbidden"
	case errors.Is(err, service.ErrPullIntoMirror):
		return http.StatusUnprocessableEntity, pullIntoMirrorMessage
	case errors.Is(err, service.ErrPullNoChanges):
		return http.StatusUnprocessableEntity, pullNoChangesMessage(base)
	case errors.Is(err, service.ErrPullHeadNotInTree), errors.Is(err, service.ErrPullHeadBranchMissing), errors.Is(err, service.ErrPullBaseBranchMissing),
		errors.Is(err, service.ErrPullShowsPrivate), errors.Is(err, service.ErrPullHeadTooLarge):
		return http.StatusUnprocessableEntity, err.Error()
	}
	return 0, ""
}

// pullOpened does everything that follows a new pull request.
func (h *Handler) pullOpened(ctx context.Context, refs service.RefView, repo *model.Repository, pr *model.PullRequest, claims middleware.Claims) {
	h.Services.Webhook.DispatchPull(repo.ID, pr.ID, "pull_request", h.Services.Webhook.PullPayload("opened", *repo, *pr))
	repoID := repo.ID
	go h.Services.Event.Record(context.Background(), claims.UserID, claims.Username, &repoID, repo.Name, repo.OwnerName, model.EventPROpened, map[string]any{"number": pr.Number, "title": pr.Title})

	go func(ctx context.Context, owner, repoName string, pr *model.PullRequest, defaultBranch string) {
		files, err := h.Services.Code.PullFiles(ctx, refs, pr.BaseBranch, pr.HeadRef())
		if err != nil {
			return
		}
		changedFiles := make([]string, 0, len(files))
		for _, f := range files {
			changedFiles = append(changedFiles, f.NewPath)
		}
		rules, err := h.Services.Code.GetCodeOwners(ctx, refs, defaultBranch)
		if err != nil || len(rules) == 0 {
			return
		}
		owners := h.Services.Code.MatchCodeOwners(ctx, rules, changedFiles)
		users, err := h.Services.User.GetManyByNamedUsers(context.Background(), owners)
		if err != nil {
			slog.Warn("assign code owners: user lookup failed", "owner", owner, "repo", repoName, "error", err)
		}
		for _, u := range users {
			_ = h.Services.Assignee.AddToPull(context.Background(), owner, repoName, pr.Number, u.Username, claims.UserID, claims.Username)
		}
		h.Services.PullReview.RequestOwnerTeams(context.Background(), owner, repoName, pr.Number, claims.UserID, claims.Username, owners)
	}(context.WithoutCancel(ctx), repo.OwnerName, repo.Name, pr, repo.DefaultBranch)
}

func (h *Handler) UpdatePull(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pull request number")
		return
	}

	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return
	}

	var state, prTitle, mergeStrategy, mergeTitle, mergeMessage, isDraftStr, autoMergeAction, autoMergeStrategy string
	var titlePresent, publish bool
	var req *updatePRRequest
	if r.Header.Get("HX-Request") == "true" {
		if err := r.ParseForm(); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		state = r.FormValue("state")
		prTitle = r.FormValue("title")
		titlePresent = r.PostForm.Has("title")
		mergeStrategy = r.FormValue("merge_strategy")
		mergeTitle = r.FormValue("merge_title")
		mergeMessage = r.FormValue("merge_message")
		isDraftStr = r.FormValue("is_draft")
		autoMergeAction = r.FormValue("auto_merge")
		autoMergeStrategy = r.FormValue("auto_merge_strategy")
		publish = r.FormValue("publish_private") == "true"
		if r.PostForm.Has("allow_maintainer_edits") {
			h.setMaintainerEdits(w, r, claims, repo, number, r.PostForm.Get("allow_maintainer_edits") == "true")
			return
		}
	} else {
		var decoded updatePRRequest
		if err := json.NewDecoder(r.Body).Decode(&decoded); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		if on := decoded.AllowMaintainerEdits; on != nil {
			if decoded.AllowMaintainerEdits = nil; decoded != (updatePRRequest{}) {
				writeError(w, http.StatusUnprocessableEntity, "send allow_maintainer_edits on its own, without other fields")
				return
			}
			h.setMaintainerEdits(w, r, claims, repo, number, *on)
			return
		}
		req = &decoded
		state = req.State
		if req.Title != nil {
			prTitle = *req.Title
			titlePresent = true
		}
		mergeStrategy = req.MergeStrategy
		mergeTitle = req.MergeTitle
		mergeMessage = req.MergeMessage
		autoMergeAction = req.AutoMerge
		autoMergeStrategy = req.AutoMergeStrategy
		publish = req.PublishPrivate
	}
	if !h.Services.Repo.CanWrite(r.Context(), repo, claims.UserID) {
		writeError(w, http.StatusForbidden, h.writeRefusal(r.Context(), repo, claims.UserID))
		return
	}
	if mergeStrategy == "" {
		mergeStrategy = "ff"
	}

	if state != "" && state != "open" && state != "closed" && state != "merged" {
		writeError(w, http.StatusBadRequest, "state must be 'open', 'closed', or 'merged'")
		return
	}

	// Merging writes the base branch, so pulls:write alone must not do it.
	if (state == "merged" || autoMergeAction == "enable") && !claims.HasScope(model.ScopeRepoWrite) {
		middleware.WriteInsufficientScope(w, model.ScopeRepoWrite)
		return
	}
	if publish && claims.FromApp() {
		writeError(w, http.StatusForbidden, "an app can't agree to publish private commits; merge it on the web or with a personal access token")
		return
	}
	if state == "merged" || autoMergeAction == "enable" {
		if err := service.CheckContentWritable(repo); err != nil {
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
	}

	if titlePresent {
		if prTitle = strings.TrimSpace(prTitle); prTitle == "" {
			writeError(w, http.StatusUnprocessableEntity, "title cannot be empty")
			return
		}
		pr, err := h.Services.Pull.UpdateTitle(r.Context(), owner, repoName, number, prTitle, claims.UserID, claims.Targets)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		h.recordPullEvent(r.Context(), owner, repoName, pr, claims.UserID, claims.Username, model.PullEventRenamed, prTitle)
		if r.Header.Get("HX-Request") == "true" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeJSON(w, http.StatusOK, pr)
		return
	}

	// Detected by field presence, since body may legitimately be empty.
	if (r.Header.Get("HX-Request") == "true" && r.PostForm.Has("body")) || (req != nil && req.Body != nil) {
		newBody := r.FormValue("body")
		if req != nil && req.Body != nil {
			newBody = *req.Body
		}
		pr, err := h.Services.Pull.UpdateBody(r.Context(), owner, repoName, number, newBody, claims.UserID, claims.Targets)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		h.recordPullEvent(r.Context(), owner, repoName, pr, claims.UserID, claims.Username, model.PullEventDescribed, "")
		if r.Header.Get("HX-Request") == "true" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeJSON(w, http.StatusOK, pr)
		return
	}

	if isDraftStr != "" || (req != nil && req.IsDraft != nil) {
		newDraft := isDraftStr == "true" || (req != nil && req.IsDraft != nil && *req.IsDraft)
		if err := h.Services.Pull.SetDraft(r.Context(), owner, repoName, number, newDraft); err != nil {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		pr, err := h.Services.Pull.Get(r.Context(), owner, repoName, number, viewerOf(r))
		if err != nil {
			slog.Error("update pull: reload after draft toggle failed",
				"owner", owner, "repo", repoName, "pull_number", number, "error", err)
			writeError(w, http.StatusInternalServerError, "internal server error")
			return
		}
		draftEvent := model.PullEventReadied
		if newDraft {
			draftEvent = model.PullEventDrafted
		}
		h.recordPullEvent(r.Context(), owner, repoName, pr, claims.UserID, claims.Username, draftEvent, "")
		if r.Header.Get("HX-Request") == "true" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeJSON(w, http.StatusOK, pr)
		return
	}

	if autoMergeAction != "" {
		var svcErr error
		if autoMergeAction == "enable" {
			if autoMergeStrategy == "" {
				autoMergeStrategy = "ff"
			}
			if settings, err := h.Services.Repo.PullSettings(r.Context(), repo.ID); err != nil {
				slog.Error("update pull: load pull settings failed", "owner", owner, "repo", repoName, "error", err)
				writeError(w, http.StatusInternalServerError, "internal server error")
				return
			} else if !settings.AllowsStrategy(autoMergeStrategy) {
				writeError(w, http.StatusUnprocessableEntity, "this repository does not allow "+strategyDescription(autoMergeStrategy))
				return
			}
			refusal, err := h.autoMergeRefusal(r.Context(), repo, claims.UserID, number, autoMergeStrategy)
			if err != nil {
				slog.Error("update pull: check push rules failed", "owner", owner, "repo", repoName, "pull_number", number, "error", err)
				writeError(w, http.StatusInternalServerError, "internal server error")
				return
			}
			if refusal != nil {
				writeError(w, http.StatusUnprocessableEntity, "auto-merge can't merge this: "+refusal.Error())
				return
			}
			showsTo, err := h.mergeShowsTo(r.Context(), repo, number, &claims.UserID)
			if err != nil {
				slog.Error("update pull: look for private commits failed", "owner", owner, "repo", repoName, "pull_number", number, "error", err)
				writeError(w, http.StatusInternalServerError, "internal server error")
				return
			}
			if showsTo != nil && !publish {
				writeError(w, http.StatusConflict, service.ErrPublishUnconfirmed.Error())
				return
			}
			svcErr = h.Services.Pull.EnableAutoMerge(r.Context(), owner, repoName, number, claims.UserID, autoMergeStrategy, showsTo)
		} else {
			svcErr = h.Services.Pull.DisableAutoMerge(r.Context(), owner, repoName, number, claims.UserID, claims.Username)
		}
		if svcErr != nil {
			writeError(w, http.StatusUnprocessableEntity, svcErr.Error())
			return
		}
		pr, err := h.Services.Pull.Get(r.Context(), owner, repoName, number, viewerOf(r))
		if err != nil {
			slog.Error("update pull: reload after auto-merge change failed",
				"owner", owner, "repo", repoName, "pull_number", number, "error", err)
			writeError(w, http.StatusInternalServerError, "internal server error")
			return
		}
		if r.Header.Get("HX-Request") == "true" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeJSON(w, http.StatusOK, pr)
		return
	}

	if state == "merged" {
		existingPR, err := h.Services.Pull.Get(r.Context(), owner, repoName, number, viewerOf(r))
		if err != nil {
			writeError(w, http.StatusNotFound, "pull request not found")
			return
		}
		actor := service.CloseActor{UserID: claims.UserID, Username: claims.Username, Targets: claims.Targets}
		if len(mergeTitle)+len(mergeMessage) > maxMergeMessage {
			writeError(w, http.StatusUnprocessableEntity, "the merge commit message is too long")
			return
		}
		commitMessage, err := mergeCommitMessage(mergeTitle, mergeMessage)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		pr, err := h.mergePull(r.Context(), repo, existingPR, mergeStrategy, commitMessage, service.PublishAnswer(publish), actor, nil)
		var refusal *mergeRefusal
		if errors.As(err, &refusal) {
			writeError(w, refusal.status, refusal.msg)
			return
		}
		if err != nil {
			slog.Error("update pull: merge failed",
				"owner", owner, "repo", repoName, "pull_number", number, "error", err)
			writeError(w, http.StatusInternalServerError, "internal server error")
			return
		}
		if r.Header.Get("HX-Request") == "true" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeJSON(w, http.StatusOK, pr)
		return
	}

	pr, err := h.Services.Pull.SetState(r.Context(), owner, repoName, number, model.PRState(state), claims.UserID)
	if errors.Is(err, service.ErrPullOnAnotherList) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		slog.Error("update pull: set state failed",
			"owner", owner, "repo", repoName, "pull_number", number, "state", state, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	h.Services.StateEffects.PullStateChanged(r.Context(), repo, claims.UserID, claims.Username, middleware.AllowsRepoWrite(claims), pr)

	if r.Header.Get("HX-Request") == "true" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, pr)
}

func (h *Handler) UpdatePullBranch(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pull request number")
		return
	}
	repo, ok := h.contentWritableRepoJSON(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	pr, err := h.Services.Pull.Get(r.Context(), owner, repoName, number, viewerOf(r))
	if err != nil {
		writeError(w, http.StatusNotFound, "pull request not found")
		return
	}
	if pr.State != model.PRStateOpen {
		writeError(w, http.StatusUnprocessableEntity, "only an open pull request can be updated")
		return
	}
	head, ok := h.pullHead(w, r, claims, repo, refs, pr)
	if !ok || h.baseCommitsRefused(w, r, repo, head, pr) {
		return
	}
	if pr.StackPosition > 1 {
		writeError(w, http.StatusUnprocessableEntity, stackedUpdateMessage)
		return
	}
	if pr.NeedsRestack {
		writeError(w, http.StatusUnprocessableEntity, needsRestackUpdateMessage)
		return
	}
	headCommit, _, err := h.Services.Code.ResolveRef(r.Context(), head.Refs, pr.HeadBranch)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "the head branch no longer exists")
		return
	}
	author, err := h.Services.User.CommitAuthor(r.Context(), claims.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load user")
		return
	}
	secrets := h.branchSecretScan(r.Context(), head.Repo, pr.HeadBranch, claims.UserID)
	var upd service.RefUpdate
	if pr.CrossRepo {
		// The secrets are in the base already, and refusing them would leave the branch unable to follow it.
		secrets = secrets.AlertOnly()
		upd, err = h.Services.Code.UpdateForkPullBranch(r.Context(), head.Refs, refs, pr.BaseBranch, pr.HeadBranch, headCommit.Hash, author, h.headCheck(r, head, pr, claims.UserID, secrets))
	} else {
		upd, err = h.Services.Code.UpdatePullBranch(r.Context(), refs, pr.BaseBranch, pr.HeadBranch, headCommit.Hash, author, h.headCheck(r, head, pr, claims.UserID, secrets))
	}
	switch {
	case service.IsRuleRefusal(err):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	case errors.Is(err, service.ErrRefMoved):
		writeError(w, http.StatusConflict, branchMovedMsg)
		return
	case errors.Is(err, service.ErrBranchUpToDate):
		writeError(w, http.StatusConflict, err.Error())
		return
	case headCopyRefusal(err) != "":
		writeError(w, http.StatusUnprocessableEntity, headCopyRefusal(err))
		return
	case err != nil:
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	h.Services.Push.AfterScannedCommit(r.Context(), head.Repo, head.Maintainer.Actor(webCommitActor(claims)), upd, secrets)

	if r.Header.Get("HX-Request") == "true" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"head_sha": upd.New.String()})
}

func (h *Handler) recordPullEvent(ctx context.Context, _, _ string, pr *model.PullRequest, actorID int64, actorName, eventType, detail string) {
	h.Services.PullEvent.RecordBestEffort(ctx, pr, actorID, actorName, eventType, detail)
}

type mergeRefusal struct {
	status int
	msg    string
}

func (e *mergeRefusal) Error() string { return e.msg }

const maxMergeMessage = 10000

// Both blank leaves the default message.
func mergeCommitMessage(title, body string) (string, error) {
	title, body = strings.TrimSpace(title), strings.TrimSpace(body)
	switch {
	case title == "" && body == "":
		return "", nil
	case title == "":
		return "", errors.New("the merge commit title can't be blank when a message is given")
	case body == "":
		return title, nil
	}
	return title + "\n\n" + body, nil
}

// Does everything a merge entails, so no merge path can skip a step. author, when nil, is actor's commit identity.
func (h *Handler) mergePull(ctx context.Context, repo *model.Repository, pr *model.PullRequest, strategy, message string, publish service.PublishConsent, actor service.CloseActor, author *service.GitAuthor) (*model.PullRequest, error) {
	owner, repoName := repo.OwnerName, repo.Name
	if sees, err := h.Services.Pull.VisibleTo(ctx, pr, &actor.UserID); err != nil {
		return nil, err
	} else if !sees {
		return nil, &mergeRefusal{http.StatusNotFound, "pull request not found"}
	}
	if pr.State != model.PRStateOpen {
		return nil, &mergeRefusal{http.StatusUnprocessableEntity, "only an open pull request can be merged"}
	}
	if pr.StackID != nil {
		return h.mergeStack(ctx, repo, pr, strategy, message, publish, actor, author)
	}
	auto := author != nil
	if pr.NeedsRestack {
		return nil, &mergeRefusal{http.StatusUnprocessableEntity, needsRestackMessage(pr)}
	}
	if pr.IsDraft {
		return nil, &mergeRefusal{http.StatusUnprocessableEntity, "cannot merge a draft pull request"}
	}
	settings, err := h.Services.Repo.PullSettings(ctx, repo.ID)
	if err != nil {
		return nil, fmt.Errorf("load pull settings: %w", err)
	}
	if !settings.AllowsStrategy(strategy) {
		return nil, &mergeRefusal{http.StatusUnprocessableEntity, "this repository does not allow " + strategyDescription(strategy)}
	}
	if ok, reason, _ := h.Services.PullReview.CanMerge(ctx, pr.ID); !ok {
		return nil, &mergeRefusal{http.StatusUnprocessableEntity, "merge blocked: " + reason}
	}
	var headHash plumbing.Hash
	var headSHA string
	if headCommit, _, err := h.Services.Code.ResolveRef(ctx, service.FullView(repo), pr.HeadRef()); err == nil {
		headHash = headCommit.Hash
		headSHA = headHash.String()
	}
	if err := h.Services.BranchProtection.CheckMerge(ctx, repo.ID, pr, headSHA, service.MergeBy{UserID: actor.UserID, Strategy: strategy}); err != nil {
		return nil, &mergeRefusal{http.StatusUnprocessableEntity, "merge blocked: " + err.Error()}
	}
	if author == nil {
		a, err := h.Services.User.CommitAuthor(ctx, actor.UserID)
		if err != nil {
			return nil, fmt.Errorf("load commit author: %w", err)
		}
		author = &a
	}
	var commitRefs []service.ClosingRef
	if pr.BaseBranch == repo.DefaultBranch && !headHash.IsZero() {
		refs, err := h.Services.Code.ClosingRefsInMerge(ctx, service.FullView(repo), pr.BaseBranch, headHash)
		if err != nil {
			slog.Warn("merge pull: reading closing references failed; commit messages won't close issues",
				"owner", owner, "repo", repoName, "pull_number", pr.Number, "error", err)
		}
		commitRefs = refs
	}

	var baseSHA string
	if baseCommit, _, err := h.Services.Code.ResolveRef(ctx, service.FullView(repo), pr.BaseBranch); err == nil {
		baseSHA = baseCommit.Hash.String()
	}

	// Counted before the merge: afterwards a fast-forward or merge commit leaves nothing between base and head.
	mergedCommits := ""
	commits, err := h.Services.Code.PullCommitsUnverified(ctx, service.FullView(repo), pr.BaseBranch, pr.HeadRef())
	if err == nil {
		mergedCommits = strconv.Itoa(len(commits))
	}
	if (strategy == "merge" || strategy == "squash") && pr.BaseBranch == repo.DefaultBranch {
		for _, ref := range service.ParseClosingRefs(message) {
			if !slices.Contains(commitRefs, ref) {
				commitRefs = append(commitRefs, ref)
			}
		}
	}

	switch {
	case message != "":
	case strategy == "squash":
		message = service.DefaultSquashMessage(pr.Title, pr.Number, commits)
	case strategy == "merge" && pr.CrossRepo:
		// The service would name the head ref, which is internal; the fork's branch is what a reader knows.
		message = service.DefaultMergeMessage(pr.HeadRepo+":"+pr.HeadBranch, pr.BaseBranch)
	}

	if headHash.IsZero() {
		return nil, &mergeRefusal{http.StatusUnprocessableEntity, "merge blocked: the head branch can't be read"}
	}
	if err := h.mergeRuleRefusal(ctx, repo, actor.UserID, service.Merge{Pull: pr, Head: headHash, Strategy: strategy, Message: message, Auto: auto}); err != nil {
		return nil, err
	}

	lfsOIDs, err := h.mergedLFS(ctx, repo, pr, headHash)
	if err != nil {
		return nil, err
	}

	secrets, err := h.Services.PushScan.ForMerge(ctx, repo, actor.UserID, pr.BaseBranch, headHash)
	if err != nil {
		return nil, fmt.Errorf("scan for secrets: %w", err)
	}
	if err := mergeSecretRefusal(secrets.Check(ctx, service.Merge{Pull: pr, Head: headHash, Strategy: strategy})); err != nil {
		return nil, err
	}

	merging := service.FullView(repo).Merging(actor.UserID, publish)
	var mergedHash plumbing.Hash
	switch strategy {
	case "merge":
		mergedHash, err = h.Services.Code.ThreeWayMergePullRequest(ctx, merging, pr.BaseBranch, pr.HeadRef(), headHash, *author, message)
	case "squash":
		mergedHash, err = h.Services.Code.SquashMergePullRequest(ctx, merging, pr.BaseBranch, pr.HeadRef(), headHash, *author, message)
	case "rebase":
		mergedHash, err = h.Services.Code.RebaseMergePullRequest(ctx, merging, pr.BaseBranch, pr.HeadRef(), headHash)
	default:
		mergedHash, err = h.Services.Code.MergePullRequest(ctx, merging, pr.BaseBranch, pr.HeadRef(), headHash)
	}
	if errors.Is(err, service.ErrRefMoved) {
		return nil, &mergeRefusal{http.StatusConflict, branchMovedMsg}
	}
	if errors.Is(err, service.ErrPublishUnconfirmed) {
		return nil, &mergeRefusal{http.StatusConflict, err.Error()}
	}
	if err != nil {
		return nil, &mergeRefusal{http.StatusUnprocessableEntity, err.Error()}
	}
	secrets.Landed(plumbing.NewHash(baseSHA), mergedHash)
	// Linked only now, so a refused merge leaves nothing of the fork's in the base.
	if err := h.Services.LFS.Link(context.WithoutCancel(ctx), repo.ID, lfsOIDs); err != nil {
		slog.Error("merge pull: linking lfs objects failed; the branch names objects the repository can't serve",
			"owner", owner, "repo", repoName, "pull_number", pr.Number, "error", err)
	}

	bg := context.WithoutCancel(ctx)
	merged, err := h.finishMerge(ctx, repo, actor, landing{
		number: pr.Number, base: baseSHA, head: headSHA, result: mergedHash.String(), commits: mergedCommits, refs: commitRefs,
	})
	if err != nil {
		return nil, err
	}
	h.runPushWorkflows(bg, repo, actor.UserID, pr.BaseBranch, baseSHA)
	if merged.Private() {
		h.Services.Push.DispatchPrivateMerge(bg, repo, actor.Username, pr.BaseBranch, plumbing.NewHash(baseSHA), mergedHash)
	}
	h.Services.PushMirror.OnRefsChangedAsync(repo.ID)
	if settings.DeleteBranchOnMerge && !pr.CrossRepo && !headHash.IsZero() {
		if err := h.deletePullHead(bg, repo, pr, actor, headHash); err != nil {
			slog.Info("merge pull: head branch kept",
				"owner", owner, "repo", repoName, "pull_number", pr.Number, "branch", pr.HeadBranch, "reason", err)
		}
	}
	return merged, nil
}

// mergeShowsTo returns the invite list that the merge shows private commits to, 0 for everybody, or nil when it shows
// none. It asks for the pull request and those below it in its Stack, which merge with it.
func (h *Handler) mergeShowsTo(ctx context.Context, repo *model.Repository, number int, viewer *int64) (*int64, error) {
	pr, err := h.Services.Pull.Get(ctx, repo.OwnerName, repo.Name, number, viewer)
	if err != nil {
		return nil, err
	}
	base, heads := pr.BaseBranch, []string{pr.HeadRef()}
	if pr.StackID != nil {
		st, err := h.Services.Stack.ForPull(ctx, repo.ID, pr.Number)
		if err != nil {
			return nil, err
		}
		base = st.Members[0].BaseBranch
		for _, m := range st.Members[:max(st.Index(pr.ID), 0)] {
			heads = append(heads, m.HeadBranch)
		}
	}
	to, err := h.Services.Code.MergeShowsTo(ctx, repo, base, heads)
	if errors.Is(err, service.ErrRefNotFound) {
		return nil, nil
	}
	return to, err
}

func (h *Handler) mergeRuleRefusal(ctx context.Context, repo *model.Repository, userID int64, m service.Merge) error {
	err := h.Services.PushRule.CheckMerge(ctx, repo, userID, m)
	switch {
	case err == nil:
		return nil
	case service.IsRuleRefusal(err):
		return &mergeRefusal{http.StatusUnprocessableEntity, "merge blocked: " + err.Error()}
	}
	return fmt.Errorf("check push rules: %w", err)
}

func mergeSecretRefusal(err error) error {
	var secret *service.SecretDetectedError
	if errors.As(err, &secret) {
		return &mergeRefusal{http.StatusUnprocessableEntity, "merge blocked: " + err.Error()}
	}
	return err
}

func (h *Handler) autoMergeRefusal(ctx context.Context, repo *model.Repository, userID int64, number int, strategy string) (refusal, err error) {
	pr, err := h.Services.Pull.Get(ctx, repo.OwnerName, repo.Name, number, &userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	head, _, err := h.Services.Code.ResolveRef(ctx, service.FullView(repo), pr.HeadRef())
	if err != nil {
		return nil, nil
	}
	m := service.Merge{Pull: pr, Head: head.Hash, Strategy: strategy, Auto: true}
	if refusal, err := h.Services.PushRule.MergeRefusal(ctx, repo, 0, m, []string{strategy}); refusal != nil || err != nil {
		return refusal, err
	}
	secrets, err := h.Services.PushScan.ForMerge(ctx, repo, userID, pr.BaseBranch, head.Hash)
	if err != nil {
		return nil, err
	}
	err = secrets.Check(ctx, m)
	var secret *service.SecretDetectedError
	if errors.As(err, &secret) {
		return err, nil
	}
	return nil, err
}

// landing is a pull request whose commits a merge has put on the base branch: its own are base..head, and result is
// the base's commit after it.
type landing struct {
	number             int
	base, head, result string
	commits            string
	refs               []service.ClosingRef
}

// finishMerge does everything a merge entails for one pull request once the base branch holds its commits.
func (h *Handler) finishMerge(ctx context.Context, repo *model.Repository, actor service.CloseActor, l landing) (*model.PullRequest, error) {
	owner, repoName := repo.OwnerName, repo.Name
	merged, err := h.Services.Pull.SetState(ctx, owner, repoName, l.number, model.PRStateMerged, actor.UserID)
	if err != nil {
		return nil, fmt.Errorf("set merged state: %w", err)
	}
	if l.base != "" && l.head != "" {
		if err := h.Services.Pull.RecordMergedRange(ctx, merged.ID, l.base, l.head); err != nil {
			slog.Warn("merge pull: recording the merged range failed; its commits and diff will be unavailable",
				"owner", owner, "repo", repoName, "pull_number", merged.Number, "error", err)
		}
	}
	if err := h.Services.Pull.RecordMergedCommit(ctx, merged.ID, l.result); err != nil {
		slog.Warn("merge pull: recording the merge commit failed; the state card won't link it",
			"owner", owner, "repo", repoName, "pull_number", merged.Number, "error", err)
	}
	h.recordPullEvent(ctx, owner, repoName, merged, actor.UserID, actor.Username, model.PullEventMerged, l.commits)
	go h.Services.Webhook.DispatchPull(repo.ID, merged.ID, "pull_request", h.Services.Webhook.PullPayload("merged", *repo, *merged))
	bg := context.WithoutCancel(ctx)
	go h.Services.Notification.NotifyPRStateChange(bg, *repo, *merged, actor.UserID, actor.Username)
	repoID := repo.ID
	go h.Services.Event.Record(bg, actor.UserID, actor.Username, &repoID, repoName, owner, model.EventPRMerged, map[string]any{"number": merged.Number, "title": merged.Title})
	h.Services.IssueCloser.CloseForPull(bg, actor, repo, merged, l.refs)
	return merged, nil
}

func strategyDescription(strategy string) string {
	switch strategy {
	case "merge":
		return "merge commits"
	case "squash":
		return "squash merges"
	case "rebase":
		return "rebase merges"
	default:
		return "fast-forward merges"
	}
}

// Runs before the merge moves the branch, and with LFS disabled too: the branch keeps the pointers, and the fork may be
// gone when LFS is back on.
func (h *Handler) mergedLFS(ctx context.Context, repo *model.Repository, pr *model.PullRequest, head plumbing.Hash) ([]string, error) {
	if !pr.CrossRepo || pr.HeadRepoID == nil {
		return nil, nil
	}
	pointers, err := h.Services.Code.LFSPointers(ctx, service.FullView(repo), pr.BaseBranch, head)
	if err != nil {
		return nil, fmt.Errorf("find lfs pointers: %w", err)
	}
	oids, err := h.Services.LFS.MergeObjects(ctx, repo, *pr.HeadRepoID, pointers)
	if errors.Is(err, service.ErrQuotaReached) {
		return nil, &mergeRefusal{http.StatusUnprocessableEntity, err.Error()}
	}
	return oids, err
}

// A merge moves the branch without a git push, so its `on: push` Runs are created here; the other AfterPush side effects
// stay out because the merge path already runs its own webhooks and events.
func (h *Handler) runPushWorkflows(ctx context.Context, repo *model.Repository, userID int64, branch, oldSHA string) {
	tip, _, err := h.Services.Code.ResolveRef(ctx, service.FullView(repo), branch)
	if err != nil {
		slog.Warn("merge pull: resolve new tip for workflow runs failed", "repo_id", repo.ID, "branch", branch, "error", err)
		return
	}
	cmd := &packp.Command{Name: plumbing.NewBranchReferenceName(branch), New: tip.Hash}
	if oldSHA != "" {
		cmd.Old = plumbing.NewHash(oldSHA)
	}
	go h.Services.WorkflowRun.OnPush(ctx, repo, userID, []*packp.Command{cmd})
}

func (h *Handler) tryAutoMerge(owner, repoName string, pullID int64) {
	ctx := context.Background()

	pr, err := h.Services.Pull.GetByID(ctx, pullID)
	if err != nil {
		return
	}
	if !pr.AutoMergeEnabled || pr.State != model.PRStateOpen || pr.IsDraft {
		return
	}
	repo, err := h.Services.Repo.Get(ctx, owner, repoName)
	if err != nil || service.CheckContentWritable(repo) != nil {
		return
	}

	var user *model.User
	if pr.AutoMergeBy != nil {
		u, err := h.Services.User.GetByID(ctx, *pr.AutoMergeBy)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			slog.Error("auto-merge: load arming user failed", "owner", owner, "repo", repoName, "pull_number", pr.Number, "error", err)
			return
		}
		if err == nil && h.Services.Repo.CanWrite(ctx, repo, u.ID) {
			sees, err := h.Services.Pull.VisibleTo(ctx, pr, &u.ID)
			if err != nil {
				slog.Error("auto-merge: reading the invite list failed", "owner", owner, "repo", repoName, "pull_number", pr.Number, "error", err)
				return
			}
			if sees {
				user = u
			}
		}
	}
	if user == nil {
		if err := h.Services.Pull.DisableAutoMerge(ctx, owner, repoName, pr.Number, 0, ""); err != nil {
			slog.Warn("auto-merge: disarm failed", "owner", owner, "repo", repoName, "pull_number", pr.Number, "error", err)
		}
		return
	}

	actor := service.CloseActor{UserID: user.ID, Username: user.Username}
	author := autoMergeAuthor
	if _, err := h.mergePull(ctx, repo, pr, pr.AutoMergeStrategy, "", h.Services.Pull.AutoMergeConsent(pr.ID), actor, &author); err != nil {
		var refusal *mergeRefusal
		if !errors.As(err, &refusal) {
			slog.Error("auto-merge failed", "owner", owner, "repo", repoName, "pull_number", pr.Number, "error", err)
		}
	}
}

// hidePullHead also returns the switch of edits by maintainers, nil for a viewer who may not know about it.
func (h *Handler) hidePullHead(r *http.Request, pr *model.PullRequest) *service.MaintainerEdits {
	var viewerID *int64
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		viewerID = &claims.UserID
	}
	h.Services.Pull.HideUnreadableHead(r.Context(), pr, viewerID)
	return h.Services.HeadGrant.Show(r.Context(), pr, viewerID)
}

func (h *Handler) PullDiffExpandFragment(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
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
	e, dir, ok := parseDiffExpand(w, r)
	if !ok {
		return
	}

	pull, err := h.Services.Pull.Get(r.Context(), owner, repoName, number, viewerOf(r))
	if err != nil {
		writeError(w, http.StatusNotFound, "pull request not found")
		return
	}
	h.hidePullHead(r, pull)
	_, head, known := pullDiffRefs(pull)
	if !known {
		writeError(w, http.StatusNotFound, "pull request diff unavailable")
		return
	}

	at := r.URL.Query().Get("at")
	if at != "" {
		base, _, _ := pullDiffRefs(pull)
		commits, err := h.Services.Code.PullCommitsUnverified(r.Context(), refs, base, head)
		if err != nil || !slices.ContainsFunc(commits, func(c service.CommitSummary) bool { return c.FullHash == at }) {
			writeError(w, http.StatusNotFound, "commit not found in this pull request")
			return
		}
		head = at
	}

	e.At, e.Endpoint = at, view.PullDiffExpandEndpoint(owner, repoName, number)
	h.expandDiff(w, r, e, dir, func(ctx context.Context, gap view.DiffGap) ([]service.DiffLine, error) {
		return h.Services.Code.ContextLines(ctx, refs, head, e.Path, e.Blob, e.Language, gap.From, gap.To, gap.Delta)
	})
}
