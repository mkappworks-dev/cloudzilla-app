package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

type resolveRestackRequest struct {
	BaseSHA string `json:"base_sha"`
	FromSHA string `json:"from_sha"`
	HeadSHA string `json:"head_sha"`
	Commits []struct {
		SHA         string              `json:"sha"`
		Resolutions []resolutionRequest `json:"resolutions"`
	} `json:"commits"`
	// Apply moves the branch; without it the answers are only tried.
	Apply bool `json:"apply"`
}

func (h *Handler) pageResolveRestack(w http.ResponseWriter, r *http.Request, refs service.RefView, repo *model.Repository, pull *model.PullRequest, userID int64) {
	ctx := r.Context()
	preview, err := h.Services.Stack.PreviewResolve(ctx, repo, userID, pull, nil)
	settled := false
	for _, c := range preview.Commits {
		settled = settled || len(c.Files) > 0
	}
	if err != nil || preview.Conflicts.Unresolvable.Cause != "" || preview.Next < 0 && !settled {
		var refused *service.RestackRefusedError
		if err != nil && !errors.As(err, &refused) && !errors.Is(err, service.ErrNothingLeft) {
			slog.Warn("resolve page: reading the restack failed", "repo_id", repo.ID, "pull_number", pull.Number, "error", err)
		}
		http.Redirect(w, r, fmt.Sprintf("/%s/%s/pulls/%d", repo.OwnerName, repo.Name, pull.Number), http.StatusSeeOther)
		return
	}
	step := resolveStep(preview)
	restack := &view.ResolveRestack{FromTip: preview.Pins.From.String(), Step: step, Approvers: h.approversOf(ctx, repo, pull, preview.Pins.Head.String())}
	if st := h.pullStack(ctx, refs, pull); st != nil {
		i := st.Index(pull.ID)
		if i > 0 {
			restack.Parent = st.Members[i-1].Number
		}
		if i+1 < len(st.Members) {
			restack.Above = st.Members[i+1].Number
		}
	}
	h.renderResolver(w, r, repo, pull, userID, view.ResolvePayload{
		BaseTip:   preview.Pins.Base.String(),
		HeadTip:   preview.Pins.Head.String(),
		SubmitURL: fmt.Sprintf("/api/v1/repos/%s/%s/pulls/%d/restack/resolve", repo.OwnerName, repo.Name, pull.Number),
		Files:     step.Files,
		Restack:   restack,
	})
}

// approversOf names the reviewers whose latest verdict approves head.
func (h *Handler) approversOf(ctx context.Context, repo *model.Repository, pull *model.PullRequest, head string) []string {
	out := []string{}
	reviews, err := h.Services.PullReview.ListByPull(ctx, repo.OwnerName, repo.Name, pull.Number)
	if err != nil {
		slog.Warn("resolve page: listing approvals failed; it won't name them", "pull_id", pull.ID, "error", err)
		return out
	}
	latest := map[string]model.PullReview{}
	for _, rv := range reviews {
		if !rv.Counts || rv.SubmittedAt == nil || rv.DismissedAt != nil || rv.State != model.PRReviewApproved && rv.State != model.PRReviewChangesRequested {
			continue
		}
		if old, ok := latest[rv.AuthorName]; !ok || rv.SubmittedAt.After(*old.SubmittedAt) {
			latest[rv.AuthorName] = rv
		}
	}
	for _, rv := range reviews {
		if l, ok := latest[rv.AuthorName]; ok && l.ID == rv.ID && rv.State == model.PRReviewApproved && rv.CommitSHA == head {
			out = append(out, rv.AuthorName)
		}
	}
	return out
}

func resolveStep(p service.RestackPreview) view.ResolveStep {
	step := view.ResolveStep{Current: p.Next, Commits: make([]view.ResolveCommit, len(p.Commits))}
	for i, c := range p.Commits {
		step.Commits[i] = view.ResolveCommit{SHA: c.Hash.String(), Title: c.Title, State: string(c.State), Files: c.Files}
	}
	if p.Next < 0 {
		return step
	}
	if u := p.Conflicts.Unresolvable; u.Cause != "" {
		step.Blocked = u.Cause
		if u.Path != "" {
			step.Blocked += " (" + u.Path + ")"
		}
		return step
	}
	step.Files = resolveFiles(p.Conflicts.Files)
	for i, f := range p.Conflicts.Files {
		switch f.DeletedOn {
		case "base":
			step.Files[i].Label = "Changed here, deleted on the base"
		case "head":
			step.Files[i].Label = "Deleted here, changed on the base"
		}
	}
	return step
}

// ResolveRestack tries a restack with the caller's answers, or does it when they ask to apply. The answers count only
// against the commits the caller read: if a branch has moved since, nothing is written.
func (h *Handler) ResolveRestack(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	ctx := r.Context()
	owner, repoName := chi.URLParam(r, "owner"), chi.URLParam(r, "repo")
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pull request number")
		return
	}
	repo, ok := h.contentWritableRepoJSON(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}
	var req resolveRestackRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxResolveBodyBytes)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	answers := service.RestackAnswers{Pins: service.RestackPins{
		Base: plumbing.NewHash(req.BaseSHA), From: plumbing.NewHash(req.FromSHA), Head: plumbing.NewHash(req.HeadSHA),
	}}
	if answers.Pins.Base.IsZero() || answers.Pins.From.IsZero() || answers.Pins.Head.IsZero() {
		writeError(w, http.StatusBadRequest, "base_sha, from_sha and head_sha are required")
		return
	}
	for _, c := range req.Commits {
		answers.Commits = append(answers.Commits, service.CommitAnswers{Commit: plumbing.NewHash(c.SHA), Resolutions: conflictResolutions(c.Resolutions)})
	}
	pull, err := h.Services.Pull.Get(ctx, owner, repoName, number, viewerOf(r))
	if err != nil {
		writeError(w, http.StatusNotFound, "pull request not found")
		return
	}

	if !req.Apply {
		preview, err := h.Services.Stack.PreviewResolve(ctx, repo, claims.UserID, pull, &answers)
		if err != nil {
			writeRestackResolveError(w, repo, number, err)
			return
		}
		writeJSON(w, http.StatusOK, resolveStep(preview))
		return
	}

	if answers.Author, err = h.Services.User.CommitAuthor(ctx, claims.UserID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load user")
		return
	}
	answers.Wrote = func(email string) bool {
		owners, err := h.Services.User.EmailOwners(ctx, []string{email})
		if err != nil {
			slog.Warn("resolve restack: author lookup failed; crediting the resolver", "user_id", claims.UserID, "error", err)
		}
		return owners[strings.ToLower(email)] == claims.UserID
	}
	headRef := plumbing.NewBranchReferenceName(pull.HeadBranch)
	answers.Vet = func(path string, content []byte) error {
		if err := service.CheckWorkflowFileEdit(ctx, claims.UserID, path); err != nil {
			return err
		}
		if err := h.Services.PushRule.CheckSize(ctx, repo, claims.UserID, headRef, path, int64(len(content))); err != nil {
			return err
		}
		return h.Services.PushScan.CheckWebContent(ctx, repo, pull.HeadBranch, path, content, claims.UserID)
	}
	answers.VetPath = func(path string) error {
		return h.Services.PushRule.CheckPath(ctx, repo, claims.UserID, headRef, path)
	}
	res, err := h.Services.Stack.ResolveRestack(ctx, repo, webCommitActor(claims), pull, answers)
	if err != nil {
		writeRestackResolveError(w, repo, number, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"head_sha": res.New.String()})
}

func writeRestackResolveError(w http.ResponseWriter, repo *model.Repository, number int, err error) {
	var refused *service.RestackRefusedError
	var secret *service.SecretDetectedError
	switch {
	case errors.Is(err, service.ErrRefMoved):
		writeError(w, http.StatusConflict, branchMovedMsg)
	case errors.Is(err, service.ErrNoRestackNeeded):
		writeError(w, http.StatusConflict, err.Error())
	case errors.As(err, &refused), errors.As(err, &secret), errors.Is(err, service.ErrResolutionMismatch),
		errors.Is(err, service.ErrConflictsUnresolvable), errors.Is(err, service.ErrNothingLeft), errors.Is(err, service.ErrTreeTooLarge),
		service.IsRuleRefusal(err):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	default:
		slog.Error("resolve restack", "repo_id", repo.ID, "number", number, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to restack the pull request")
	}
}
