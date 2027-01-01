package handler

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

// maxResolveBodyBytes admits 50 files of up to 1 MiB of edited text, with room for JSON escaping.
const maxResolveBodyBytes = 64 << 20

type resolveConflictsRequest struct {
	BaseSHA     string              `json:"base_sha"`
	HeadSHA     string              `json:"head_sha"`
	Message     string              `json:"message"`
	Resolutions []resolutionRequest `json:"resolutions"`
}

type resolutionRequest struct {
	Path    string `json:"path"`
	Choice  string `json:"choice"`
	Content string `json:"content"`
}

func conflictResolutions(in []resolutionRequest) []service.ConflictResolution {
	out := make([]service.ConflictResolution, len(in))
	for i, x := range in {
		out[i] = service.ConflictResolution{Path: x.Path, Choice: service.Choice(x.Choice), Content: x.Content}
	}
	return out
}

// Commits against the tips the caller saw: if either has moved since, nothing is written.
func (h *Handler) ResolvePullConflicts(w http.ResponseWriter, r *http.Request) {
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
	var req resolveConflictsRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxResolveBodyBytes)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	baseTip, headTip := plumbing.NewHash(req.BaseSHA), plumbing.NewHash(req.HeadSHA)
	if baseTip.IsZero() || headTip.IsZero() {
		writeError(w, http.StatusBadRequest, "base_sha and head_sha are required")
		return
	}
	if len(req.Message) > maxMergeMessage {
		writeError(w, http.StatusBadRequest, "message is too long")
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
	// A merge commit in the branch would stop every later restack of it.
	if pr.StackPosition > 1 {
		writeError(w, http.StatusUnprocessableEntity, stackedUpdateMessage)
		return
	}
	if pr.NeedsRestack {
		writeError(w, http.StatusUnprocessableEntity, needsRestackUpdateMessage)
		return
	}
	author, err := h.Services.User.CommitAuthor(r.Context(), claims.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load user")
		return
	}

	secrets := h.branchSecretScan(r.Context(), head.Repo, pr.HeadBranch, claims.UserID)
	resolutions := conflictResolutions(req.Resolutions)
	if pr.CrossRepo {
		// Like Update branch: the secrets of the base's commits are in the base already. What the resolver typed isn't.
		secrets = secrets.AlertOnly()
		for _, res := range resolutions {
			if res.Choice != service.ChoiceContent {
				continue
			}
			if err := h.Services.PushScan.CheckWebContent(r.Context(), head.Repo, pr.HeadBranch, res.Path, []byte(res.Content), claims.UserID); service.IsRuleRefusal(err) {
				writeError(w, http.StatusUnprocessableEntity, err.Error())
				return
			} else if err != nil {
				slog.Error("resolve conflicts: secret check", "owner", owner, "repo", repoName, "pull", number, "error", err)
				writeError(w, http.StatusInternalServerError, "failed to resolve conflicts")
				return
			}
		}
	}
	check := h.headCheck(r, head, pr, claims.UserID, secrets)
	var upd service.RefUpdate
	if pr.CrossRepo {
		upd, err = h.Services.Code.ResolveForkPullConflicts(r.Context(), head.Refs, refs, pr.BaseBranch, pr.HeadBranch, baseTip, headTip, author, req.Message, resolutions, check)
	} else {
		upd, err = h.Services.Code.ResolvePullConflicts(r.Context(), refs, pr.BaseBranch, pr.HeadBranch, baseTip, headTip, author, req.Message, resolutions, check)
	}
	switch {
	case service.IsRuleRefusal(err),
		errors.Is(err, service.ErrWouldPublish),
		errors.Is(err, service.ErrResolutionMismatch),
		errors.Is(err, service.ErrConflictsUnresolvable),
		errors.Is(err, service.ErrTreeTooLarge),
		errors.Is(err, service.ErrQuotaReached),
		errors.Is(err, service.ErrRefNotFound):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	case errors.Is(err, service.ErrRefMoved):
		writeError(w, http.StatusConflict, branchMovedMsg)
		return
	case errors.Is(err, service.ErrBranchUpToDate):
		writeError(w, http.StatusConflict, "there are no conflicts to resolve")
		return
	case headCopyRefusal(err) != "":
		writeError(w, http.StatusUnprocessableEntity, headCopyRefusal(err))
		return
	case err != nil:
		slog.Error("resolve conflicts", "owner", owner, "repo", repoName, "pull", number, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to resolve conflicts")
		return
	}
	h.afterHeadCommit(r, claims, head, pr, upd, secrets)

	if r.Header.Get("HX-Request") == "true" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"head_sha": upd.New.String()})
}
