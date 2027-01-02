package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/codeurl"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func headGranter(c middleware.Claims) service.HeadGranter {
	return service.HeadGranter{UserID: c.UserID, Username: c.Username, MayWrite: middleware.AllowsRepoWrite(c), Targets: c.Targets}
}

// writeMaintainerEditsError answers nothing when err is nil.
func writeMaintainerEditsError(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, service.ErrMaintainerEditsForbidden):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, service.ErrMaintainerEditsNotFork), errors.Is(err, service.ErrMaintainerEditsDefault):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	default:
		slog.Error("maintainer edits", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
	return true
}

// setMaintainerEdits is for the author of a pull request too, who often doesn't write the base.
func (h *Handler) setMaintainerEdits(w http.ResponseWriter, r *http.Request, claims middleware.Claims, repo *model.Repository, number int, on bool) {
	pr, err := h.Services.Pull.Get(r.Context(), repo.OwnerName, repo.Name, number, &claims.UserID)
	if err != nil {
		writeError(w, http.StatusNotFound, "pull request not found")
		return
	}
	if on {
		err = h.Services.HeadGrant.Allow(r.Context(), repo, pr, headGranter(claims))
	} else {
		err = h.Services.HeadGrant.Stop(r.Context(), repo, pr, headGranter(claims))
	}
	if writeMaintainerEditsError(w, err) {
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	h.hidePullHead(r, pr)
	writeJSON(w, http.StatusOK, pr)
}

// mayAllowMaintainerEdits is asked before the pull request is opened, so a refusal opens none. headRepo is "owner/name".
func (h *Handler) mayAllowMaintainerEdits(ctx context.Context, base *model.Repository, headRepo, branch string, claims middleware.Claims) error {
	owner, name, ok := strings.Cut(headRepo, "/")
	if !ok {
		return service.ErrMaintainerEditsNotFork
	}
	fork, err := h.Services.Repo.Get(ctx, owner, name)
	if err != nil || !h.Services.Repo.CanRead(ctx, fork, &claims.UserID) {
		return service.ErrMaintainerEditsForbidden
	}
	if fork.ID == base.ID {
		return service.ErrMaintainerEditsNotFork
	}
	return h.Services.HeadGrant.MayAllow(ctx, fork, branch, headGranter(claims))
}

// allowOnCreate leaves the switch off when it fails: the pull request is open already, and its page has the switch.
func (h *Handler) allowOnCreate(ctx context.Context, repo *model.Repository, pr *model.PullRequest, claims middleware.Claims) {
	if err := h.Services.HeadGrant.Allow(ctx, repo, pr, headGranter(claims)); err != nil {
		slog.Warn("new PR: maintainer edits stay off", "pull_id", pr.ID, "error", err)
	}
}

func maintainerEditsView(e *service.MaintainerEdits, pr *model.PullRequest) *view.MaintainerEdits {
	if e == nil || pr.State != model.PRStateOpen || !e.MayChange && !e.Maintainer {
		return nil
	}
	v := &view.MaintainerEdits{On: e.On, MayChange: e.MayChange, MayPush: e.MayPush, PrivateFork: e.Fork.Private,
		Head: e.Fork.OwnerName + "/" + e.Fork.Name + ":" + pr.HeadBranch}
	if e.ForkReadable {
		v.HeadURL = codeurl.Path(e.Fork.OwnerName, e.Fork.Name, "tree", pr.HeadBranch, "")
	}
	return v
}

// eventsFor leaves out who turned the switch for a viewer who may not know about it.
func eventsFor(e *service.MaintainerEdits, events []model.PullEvent) []model.PullEvent {
	if e != nil {
		return events
	}
	return slices.DeleteFunc(events, func(ev model.PullEvent) bool {
		return ev.Type == model.PullEventMaintainerEditsOn || ev.Type == model.PullEventMaintainerEditsOff
	})
}

// maintainerEditsOffer is nil when the head isn't a branch of a fork that the viewer manages.
func (h *Handler) maintainerEditsOffer(ctx context.Context, hc headChoice, branch string, claims middleware.Claims, checked bool) *view.MaintainerEditsOffer {
	if hc.fork == nil || branch == "" {
		return nil
	}
	// hc.fork comes from a list that leaves out the default branch.
	fork, err := h.Services.Repo.Get(ctx, hc.fork.OwnerName, hc.fork.Name)
	if err != nil {
		return nil
	}
	err = h.Services.HeadGrant.MayAllow(ctx, fork, branch, headGranter(claims))
	if err != nil && !errors.Is(err, service.ErrMaintainerEditsDefault) {
		return nil
	}
	return &view.MaintainerEditsOffer{Branch: branch, PrivateFork: fork.Private, DefaultBranch: err != nil, Checked: checked}
}
