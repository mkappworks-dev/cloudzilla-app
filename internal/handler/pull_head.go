package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/gittransport"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

// pullHead answers 422 when the head branch is in a fork that doesn't let claims' user commit to it. The caller has checked
// that they write repo.
func (h *Handler) pullHead(w http.ResponseWriter, r *http.Request, claims middleware.Claims, repo *model.Repository, refs service.RefView, pr *model.PullRequest) (service.PullHead, bool) {
	if !pr.CrossRepo {
		return service.PullHead{Repo: repo, Refs: refs}, true
	}
	head, err := h.Services.HeadGrant.ForkHead(r.Context(), pr, claims.UserID, claims.Targets)
	switch {
	case errors.Is(err, service.ErrNoHeadGrant):
		writeError(w, http.StatusUnprocessableEntity, crossRepoUpdateMessage)
		return service.PullHead{}, false
	case err != nil:
		slog.Error("pull request head in a fork", "pull_id", pr.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return service.PullHead{}, false
	}
	if status, msg := h.storageRefusal(r, head.Repo); status != 0 {
		writeError(w, status, msg)
		return service.PullHead{}, false
	}
	return head, true
}

// headCheck is pushCheck for a commit to the head branch of a pull request.
func (h *Handler) headCheck(r *http.Request, head service.PullHead, pr *model.PullRequest, userID int64, secrets *service.RefScan) service.RefCheck {
	granted := head.Maintainer.Check(r.Context())
	push := h.pushCheck(r, head.Repo, pr.HeadBranch, userID, service.ByServer, secrets)
	return func(git *gogit.Repository, old, new plumbing.Hash) error {
		if err := granted(git, old, new); err != nil {
			return err
		}
		return push(git, old, new)
	}
}

// suggestionCheck also refuses a branch that moved past the copy of a fork's head in base, which the lines of the
// suggestions count from.
func (h *Handler) suggestionCheck(r *http.Request, base service.RefView, head service.PullHead, pr *model.PullRequest, userID int64, secrets *service.RefScan) service.RefCheck {
	check := h.headCheck(r, head, pr, userID, secrets)
	if !pr.CrossRepo {
		return check
	}
	seen := h.Services.Code.RefHash(r.Context(), base, plumbing.ReferenceName(pr.HeadRef()))
	return func(git *gogit.Repository, old, new plumbing.Hash) error {
		if old.String() != seen {
			return service.ErrRefMoved
		}
		return check(git, old, new)
	}
}

// baseCommitsRefused answers a request that would copy commits of a private base into a fork, whose readers may not see
// them.
func (h *Handler) baseCommitsRefused(w http.ResponseWriter, r *http.Request, repo *model.Repository, head service.PullHead, pr *model.PullRequest) bool {
	if !pr.CrossRepo {
		return false
	}
	err := h.Services.HeadGrant.CheckBaseCommits(r.Context(), repo, pr, head.Repo)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	}
	return err != nil
}

// forkHeadRefusal is why the base's commits can't be merged into the head branch of a pull request from a fork, or nil when
// they can.
func (h *Handler) forkHeadRefusal(ctx context.Context, repo *model.Repository, pr *model.PullRequest, userID int64) error {
	head, err := h.Services.HeadGrant.ForkHead(ctx, pr, userID, nil)
	if err != nil {
		return err
	}
	return h.Services.HeadGrant.CheckBaseCommits(ctx, repo, pr, head.Repo)
}

// afterHeadCommit runs what follows a commit to the head branch of pr.
func (h *Handler) afterHeadCommit(r *http.Request, claims middleware.Claims, head service.PullHead, pr *model.PullRequest, upd service.RefUpdate, secrets *service.RefScan) {
	h.Services.Push.AfterScannedCommit(r.Context(), head.Repo, head.Maintainer.Actor(webCommitActor(claims)), upd, secrets)
	if !pr.CrossRepo {
		return
	}
	if err := h.Services.Pull.FollowForkHead(r.Context(), pr, head.Repo, claims.UserID, upd); err != nil {
		slog.Warn("commit to a fork: the pull request follows later", "pull_id", pr.ID, "error", err)
	}
}

// headCopyRefusal is "" unless err says that the base's commits didn't fit into the fork.
func headCopyRefusal(err error) string {
	var tooMuch *gittransport.PackLimitError
	if errors.As(err, &tooMuch) {
		return "the base branch has more new objects than this server copies at once; merge it into the branch with git and push"
	}
	return ""
}
