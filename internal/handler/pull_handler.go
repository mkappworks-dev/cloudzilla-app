package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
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
	HeadSHA           string  `json:"head_sha"`
	// The heads of those below it in its Stack, lowest first.
	StackHeadSHAs  []string `json:"stack_head_shas"`
	PublishPrivate bool     `json:"publish_private"`
	// On its own, since people who may send nothing else of this may send it.
	AllowMaintainerEdits *bool `json:"allow_maintainer_edits"`
}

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
	h.Services.Event.RecordAsync(context.Background(), claims.UserID, claims.Username, &repoID, repo.Name, repo.OwnerName, model.EventPROpened, map[string]any{"number": pr.Number, "title": pr.Title})

	ctx = context.WithoutCancel(ctx)
	owner, repoName, defaultBranch := repo.OwnerName, repo.Name, repo.DefaultBranch
	concurrency.Go("pull.assign_code_owners", func() {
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
	})
}

// pageStackHeads is never nil: a page always says which pull requests below it would merge.
func pageStackHeads(r *http.Request) []string {
	if list := r.PostFormValue("stack_head_shas"); list != "" {
		return strings.Split(list, ",")
	}
	return []string{}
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

	var state, prTitle, mergeStrategy, mergeTitle, mergeMessage, isDraftStr, autoMergeAction, autoMergeStrategy, headSHA string
	var titlePresent, publish bool
	var stackHeads []string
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
		headSHA = r.FormValue("head_sha")
		stackHeads = pageStackHeads(r)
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
			if decoded.AllowMaintainerEdits = nil; !reflect.DeepEqual(decoded, updatePRRequest{}) {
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
		headSHA = req.HeadSHA
		stackHeads = req.StackHeadSHAs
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
				writeError(w, http.StatusUnprocessableEntity, "this repository does not allow "+service.StrategyDescription(autoMergeStrategy))
				return
			}
			refusal, err := h.Services.Merge.AutoRefusal(r.Context(), repo, claims.UserID, number, autoMergeStrategy)
			if err != nil {
				slog.Error("update pull: check push rules failed", "owner", owner, "repo", repoName, "pull_number", number, "error", err)
				writeError(w, http.StatusInternalServerError, "internal server error")
				return
			}
			if refusal != nil {
				writeError(w, http.StatusUnprocessableEntity, "auto-merge can't merge this: "+refusal.Error())
				return
			}
			showsTo, err := h.Services.Merge.ShowsTo(r.Context(), repo, number, &claims.UserID)
			if err != nil {
				slog.Error("update pull: look for private commits failed", "owner", owner, "repo", repoName, "pull_number", number, "error", err)
				writeError(w, http.StatusInternalServerError, "internal server error")
				return
			}
			if showsTo != nil && !publish {
				writeError(w, http.StatusConflict, service.ErrPublishUnconfirmed.Error())
				return
			}
			svcErr = h.Services.Pull.EnableAutoMerge(r.Context(), owner, repoName, number, claims.UserID, autoMergeStrategy, showsTo, headSHA)
		} else {
			svcErr = h.Services.Pull.DisableAutoMerge(r.Context(), owner, repoName, number, claims.UserID, claims.Username)
		}
		// A redrawn merge box names no head.
		unseen := errors.Is(svcErr, service.ErrHeadUnseen) && r.Header.Get("HX-Request") == "true"
		if errors.Is(svcErr, service.ErrHeadMoved) || unseen {
			writeError(w, http.StatusConflict, service.ErrHeadMoved.Error())
			return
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
		if headSHA == "" && r.Header.Get("HX-Request") == "true" {
			writeError(w, http.StatusConflict, service.ErrHeadMoved.Error())
			return
		}
		pr, err := h.Services.Merge.Pull(r.Context(), repo, existingPR, mergeStrategy, commitMessage, service.SeenHeads{Head: headSHA, Below: stackHeads}, service.PublishAnswer(publish), actor, nil)
		if refusal := refusalOf(err); refusal != nil {
			var refused *service.MergeRefusal
			if errors.As(err, &refused) && refused.Kind == service.MergeNeedsQueue && r.Header.Get("HX-Request") != "true" {
				refusal.msg += " with POST /api/v1/repos/" + owner + "/" + repoName + "/pulls/" + strconv.Itoa(number) + "/queue"
			}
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
	h.afterHeadCommit(r, claims, head, pr, upd, secrets)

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

// refusalOf is nil for an error that nobody but the log should read.
func refusalOf(err error) *mergeRefusal {
	var refusal *mergeRefusal
	if errors.As(err, &refusal) {
		return refusal
	}
	var refused *service.MergeRefusal
	if !errors.As(err, &refused) {
		return nil
	}
	status := http.StatusUnprocessableEntity
	switch refused.Kind {
	case service.MergeRaced:
		status = http.StatusConflict
	case service.MergeNoPull:
		status = http.StatusNotFound
	}
	return &mergeRefusal{status, refused.Msg}
}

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
