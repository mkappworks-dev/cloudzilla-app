package handler

import (
	"cmp"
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

	"github.com/mkappworks-dev/cloudzilla-app/internal/gitref"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

type changeRequest struct {
	BaseBranch string  `json:"base_branch"`
	Branch     string  `json:"branch"`
	Title      string  `json:"title"`
	Body       *string `json:"body"`
	IsDraft    bool    `json:"is_draft"`
}

func readChangeRequest(r *http.Request) (changeRequest, error) {
	var req changeRequest
	if !isFormEncoded(r) {
		err := json.NewDecoder(r.Body).Decode(&req)
		return req, err
	}
	if err := r.ParseForm(); err != nil {
		return req, err
	}
	req = changeRequest{
		BaseBranch: r.PostForm.Get("base_branch"), Branch: r.PostForm.Get("branch"),
		Title: r.PostForm.Get("title"), IsDraft: r.PostForm.Get("is_draft") == "true",
	}
	if r.PostForm.Has("body") {
		req.Body = new(r.PostForm.Get("body"))
	}
	return req, nil
}

// changeSource works out the change a request asks for.
type changeSource struct {
	// branch is the name of the new branch when the request gives none.
	branch string
	change func(ctx context.Context, refs service.RefView, req changeRequest) (*service.Change, error)
	// Set for the revert of a pull request.
	pull *model.PullRequest
}

func (h *Handler) pullRevert(pr *model.PullRequest, revertList int64) changeSource {
	named, branch := seenByList(pr, revertList), fmt.Sprintf("revert-pull-%d", pr.Number)
	if !named {
		branch = "revert-" + shortSHA(pr.MergedCommitSHA)
	}
	return changeSource{
		branch: branch,
		pull:   pr,
		change: func(ctx context.Context, refs service.RefView, _ changeRequest) (*service.Change, error) {
			return h.Services.Code.RevertOfPull(ctx, refs, pr, named)
		},
	}
}

// revertList is the Invite list that a revert on the branch pr was merged into belongs to, or 0 when everybody will see
// it. pr.Lists can't tell: a merged pull request stays on its lists after its base branch is made visible. Nor can the
// branch's own list: once its commits are public, a new branch from it is public.
func (h *Handler) revertList(ctx context.Context, repo *model.Repository, refs service.RefView, pr *model.PullRequest) (int64, error) {
	lists, err := h.Services.RefAccess.ListsByBranch(ctx, refs)
	list := lists[pr.BaseBranch]
	if err != nil || list == 0 {
		return 0, err
	}
	public, err := h.Services.RefAccess.PublicView(ctx, repo)
	if err != nil {
		return 0, err
	}
	tip := h.Services.Code.RefHash(ctx, refs, plumbing.NewBranchReferenceName(pr.BaseBranch))
	if seen, err := public.SeesCommit(ctx, plumbing.NewHash(tip)); err != nil || seen {
		return 0, err
	}
	return list, nil
}

// seenByList reports whether everybody who will see the revert may see the pull request.
func seenByList(pr *model.PullRequest, revertList int64) bool {
	if pr.Lists == nil {
		return false
	}
	for _, list := range []*int64{pr.Lists.Head, pr.Lists.Base} {
		if list != nil && *list != revertList {
			return false
		}
	}
	return true
}

func (h *Handler) commitRevert(repo *model.Repository, sha string) changeSource {
	return changeSource{
		branch: "revert-" + shortSHA(sha),
		change: func(ctx context.Context, refs service.RefView, req changeRequest) (*service.Change, error) {
			return h.Services.Code.RevertOfCommit(ctx, refs, sha, cmp.Or(req.BaseBranch, repo.DefaultBranch))
		},
	}
}

func (h *Handler) commitPick(sha string) changeSource {
	return changeSource{
		branch: "cherry-pick-" + shortSHA(sha),
		change: func(ctx context.Context, refs service.RefView, req changeRequest) (*service.Change, error) {
			if req.BaseBranch == "" {
				return nil, &mergeRefusal{http.StatusUnprocessableEntity, "base_branch is required"}
			}
			return h.Services.Code.PickOf(ctx, refs, sha, req.BaseBranch)
		},
	}
}

// changeConflict is a conflict with what somebody needs to solve it in a clone.
type changeConflict struct {
	*service.ConflictError
	change *service.Change
	branch string
}

func (e *changeConflict) Unwrap() error { return e.ConflictError }

func (h *Handler) RevertPull(w http.ResponseWriter, r *http.Request) {
	h.openChange(w, r, func(repo *model.Repository, refs service.RefView) (changeSource, error) {
		number, err := strconv.Atoi(chi.URLParam(r, "number"))
		if err != nil {
			return changeSource{}, &mergeRefusal{http.StatusBadRequest, "invalid pull request number"}
		}
		pr, err := h.Services.Pull.Get(r.Context(), repo.OwnerName, repo.Name, number, viewerOf(r))
		if err != nil {
			return changeSource{}, &mergeRefusal{http.StatusNotFound, "pull request not found"}
		}
		list, err := h.revertList(r.Context(), repo, refs, pr)
		if err != nil {
			return changeSource{}, err
		}
		return h.pullRevert(pr, list), nil
	})
}

func (h *Handler) RevertCommit(w http.ResponseWriter, r *http.Request) {
	h.openChange(w, r, func(repo *model.Repository, refs service.RefView) (changeSource, error) {
		return h.commitRevert(repo, chi.URLParam(r, "sha")), nil
	})
}

func (h *Handler) CherryPickCommit(w http.ResponseWriter, r *http.Request) {
	h.openChange(w, r, func(*model.Repository, service.RefView) (changeSource, error) {
		return h.commitPick(chi.URLParam(r, "sha")), nil
	})
}

// openChange commits a change to a new branch and opens a pull request with it. A refusal leaves neither.
func (h *Handler) openChange(w http.ResponseWriter, r *http.Request, source func(*model.Repository, service.RefView) (changeSource, error)) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	repo, ok := h.contentWritableRepoJSON(w, r, chi.URLParam(r, "owner"), chi.URLParam(r, "repo"), claims.UserID)
	if !ok {
		return
	}
	// Before any branch or commit is looked up, so a refused person learns nothing of them.
	if err := h.Services.Contribution.Check(r.Context(), repo, claims.UserID, model.ContributePulls); err != nil {
		if !refusedContribution(w, err) {
			writeError(w, http.StatusInternalServerError, "internal server error")
		}
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	src, err := source(repo, refs)
	if err != nil {
		h.refuseChange(w, r, repo, err)
		return
	}
	req, err := readChangeRequest(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	pr, err := h.applyChange(r, repo, refs, claims, src, req)
	if err != nil {
		h.refuseChange(w, r, repo, err)
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		redirectAfterSave(w, r, fmt.Sprintf("/%s/%s/pulls/%d", repo.OwnerName, repo.Name, pr.Number))
		return
	}
	writeJSON(w, http.StatusCreated, pr)
}

func (h *Handler) applyChange(r *http.Request, repo *model.Repository, refs service.RefView, claims middleware.Claims, src changeSource, req changeRequest) (*model.PullRequest, error) {
	ctx := r.Context()
	title := strings.TrimSpace(req.Title)
	if len(title) > service.MaxTitleLen {
		return nil, &mergeRefusal{http.StatusUnprocessableEntity, titleTooLongMessage()}
	}
	change, err := src.change(ctx, refs, req)
	if err != nil {
		return nil, err
	}
	if status, msg := h.storageRefusal(r, repo); status != 0 {
		return nil, &mergeRefusal{status, msg}
	}
	branch := strings.TrimSpace(req.Branch)
	if branch == "" {
		if branch, err = h.Services.Code.UnusedBranchName(ctx, refs, src.branch); err != nil {
			return nil, err
		}
	} else if err := h.checkNewBranch(ctx, refs, branch); err != nil {
		return nil, err
	}
	author, err := h.Services.User.CommitAuthor(ctx, claims.UserID)
	if err != nil {
		return nil, fmt.Errorf("load user: %w", err)
	}
	wording := service.ByServer
	if change.Pick() {
		wording = service.ByPerson
	}
	secrets := h.branchSecretScan(ctx, repo, branch, claims.UserID)
	upd, err := h.Services.Code.ApplyChange(ctx, refs, change, branch, author,
		h.Services.PushVet.LFSCheck(ctx, repo), h.pushCheck(r, repo, branch, claims.UserID, wording, secrets))
	var conflict *service.ConflictError
	if errors.As(err, &conflict) {
		return nil, &changeConflict{conflict, change, branch}
	}
	if err != nil {
		return nil, err
	}

	body := change.Body
	if req.Body != nil {
		body = *req.Body
	}
	pr, err := h.Services.Pull.Create(ctx, repo.OwnerName, repo.Name, claims.UserID, cmp.Or(title, change.Title), body, branch, change.Target, req.IsDraft, claims.Targets)
	if err != nil {
		// Nothing was told of the branch yet, so it can go without a trace.
		if _, derr := h.Services.Code.DeleteBranchAt(context.WithoutCancel(ctx), service.FullView(repo), branch, upd.New); derr != nil {
			slog.Error("revert or cherry-pick: the branch of a pull request that wasn't opened stays", "repo_id", repo.ID, "branch", branch, "error", derr)
		}
		return nil, err
	}
	h.Services.Push.AfterOpenedCommit(ctx, repo, webCommitActor(claims), upd, secrets, pr.ID)
	h.pullOpened(ctx, refs, repo, pr, claims)
	if src.pull != nil {
		h.recordPullEvent(ctx, repo.OwnerName, repo.Name, src.pull, claims.UserID, claims.Username, model.PullEventReverted, strconv.Itoa(pr.Number))
	}
	return pr, nil
}

func (h *Handler) checkNewBranch(ctx context.Context, refs service.RefView, name string) error {
	if err := gitref.ValidateBranchName(name); err != nil {
		return err
	}
	taken, err := h.Services.Code.BranchInTheWay(ctx, refs, name)
	switch {
	case err != nil:
		return err
	case taken == name:
		return service.ErrBranchExists
	case taken != "":
		return &mergeRefusal{http.StatusConflict, "the branch " + taken + " already exists, so this name can't be used"}
	}
	return nil
}

// changeRefusal answers 0 for an error that is the server's.
func changeRefusal(err error) (status int, msg string) {
	var refusal *mergeRefusal
	var lfs *service.MissingLFSObjectError
	var conflict *changeConflict
	is := func(targets ...error) bool {
		for _, t := range targets {
			if errors.Is(err, t) {
				return true
			}
		}
		return false
	}
	switch {
	case errors.As(err, &refusal):
		return refusal.status, refusal.msg
	case errors.As(err, &conflict):
		return http.StatusUnprocessableEntity, conflictCount(len(conflict.Paths)) + " with newer changes on " + conflict.change.Target
	case errors.As(err, &lfs):
		return http.StatusUnprocessableEntity, "the Git LFS object of " + lfs.Path + " isn't in this repository"
	case is(plumbing.ErrObjectNotFound):
		return http.StatusNotFound, "commit not found"
	case is(service.ErrBranchExists):
		return http.StatusConflict, "a branch with this name already exists"
	case is(service.ErrViewChanged):
		return http.StatusConflict, err.Error()
	case is(service.ErrRefNotFound):
		return http.StatusUnprocessableEntity, "the target branch doesn't exist"
	case service.IsRuleRefusal(err), is(service.ErrMergeNotRecorded, service.ErrPullNotMerged, service.ErrRootCommit, service.ErrNotOnBranch,
		service.ErrOnBranch, service.ErrNothingToApply, service.ErrNothingToRevert, service.ErrTreeTooLarge, service.ErrRefNameUnavailable,
		service.ErrOtherInviteList, service.ErrWouldPublish, gitref.ErrInvalidName):
		return http.StatusUnprocessableEntity, err.Error()
	}
	return pullCreateRefusal(err, "")
}

func conflictCount(n int) string {
	if n == 1 {
		return "1 file conflicts"
	}
	return strconv.Itoa(n) + " files conflict"
}

func (h *Handler) refuseChange(w http.ResponseWriter, r *http.Request, repo *model.Repository, err error) {
	status, msg := changeRefusal(err)
	if status == 0 {
		slog.Error("revert or cherry-pick failed", "repo_id", repo.ID, "path", r.URL.Path, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	var conflict *changeConflict
	conflicted := errors.As(err, &conflict)
	if r.Header.Get("HX-Request") == "true" {
		data := view.ApplyChangeError{Message: msg}
		if conflicted {
			data = view.ApplyChangeError{
				Message: msg, Conflicts: conflict.Paths,
				Target: conflict.change.Target, Branch: conflict.branch, Command: conflict.change.GitCommand(),
			}
		}
		renderFormErrorComponent(w, r, fragments.ApplyChangeErrorSlot, fragments.ApplyChangeRefusal(data))
		return
	}
	if conflicted {
		writeJSON(w, status, map[string]any{"error": msg, "conflicts": conflict.Paths})
		return
	}
	writeError(w, status, msg)
}

// changeDialog loads what both kinds of dialog need. It refuses for the reasons the form would.
func (h *Handler) changeDialog(w http.ResponseWriter, r *http.Request) (repo *model.Repository, refs service.RefView, ok bool) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return nil, refs, false
	}
	if repo, ok = h.contentWritableRepoJSON(w, r, chi.URLParam(r, "owner"), chi.URLParam(r, "repo"), claims.UserID); !ok {
		return nil, refs, false
	}
	refs, ok = h.refView(w, r, repo)
	return repo, refs, ok
}

func (h *Handler) refuseChangeDialog(w http.ResponseWriter, r *http.Request, repo *model.Repository, err error) {
	status, msg := changeRefusal(err)
	if status == 0 {
		slog.Error("revert or cherry-pick: dialog failed", "repo_id", repo.ID, "path", r.URL.Path, "error", err)
		status, msg = http.StatusInternalServerError, "internal server error"
	}
	writeError(w, status, msg)
}

func (h *Handler) RevertPullDialog(w http.ResponseWriter, r *http.Request) {
	repo, refs, ok := h.changeDialog(w, r)
	if !ok {
		return
	}
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	pr, err := h.Services.Pull.Get(r.Context(), repo.OwnerName, repo.Name, number, viewerOf(r))
	if err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	list, err := h.revertList(r.Context(), repo, refs, pr)
	if err != nil {
		h.refuseChangeDialog(w, r, repo, err)
		return
	}
	src := h.pullRevert(pr, list)
	change, err := src.change(r.Context(), refs, changeRequest{})
	if err != nil {
		h.refuseChangeDialog(w, r, repo, err)
		return
	}
	branch, err := h.Services.Code.UnusedBranchName(r.Context(), refs, src.branch)
	if err != nil {
		h.refuseChangeDialog(w, r, repo, err)
		return
	}
	h.render(w, r, fragments.ApplyChangeDialog(view.ApplyChangeDialog{
		URL:  fmt.Sprintf("/api/v1/repos/%s/%s/pulls/%d/revert", repo.OwnerName, repo.Name, number),
		Pull: number, Target: change.Target, Title: change.Title, Body: change.Body, Branch: branch,
		Private: list != 0,
	}))
}

func (h *Handler) RevertCommitDialog(w http.ResponseWriter, r *http.Request) {
	h.commitDialog(w, r, "revert")
}

func (h *Handler) CherryPickCommitDialog(w http.ResponseWriter, r *http.Request) {
	h.commitDialog(w, r, "cherry-pick")
}

func (h *Handler) commitDialog(w http.ResponseWriter, r *http.Request, action string) {
	repo, refs, ok := h.changeDialog(w, r)
	if !ok {
		return
	}
	ctx, pick := r.Context(), action == "cherry-pick"
	change, err := h.Services.Code.DescribeChange(ctx, refs, chi.URLParam(r, "sha"), pick)
	if err != nil {
		h.refuseChangeDialog(w, r, repo, err)
		return
	}
	commit := change.Commit()
	sha := commit.Hash.String()
	branch, err := h.Services.Code.UnusedBranchName(ctx, refs, action+"-"+shortSHA(sha))
	if err != nil {
		h.refuseChangeDialog(w, r, repo, err)
		return
	}
	public, err := h.Services.RefAccess.PublicView(ctx, repo)
	if err != nil {
		h.refuseChangeDialog(w, r, repo, err)
		return
	}
	shown, err := public.SeesCommit(ctx, commit.Hash)
	if err != nil {
		h.refuseChangeDialog(w, r, repo, err)
		return
	}
	data := view.ApplyChangeDialog{
		URL:    fmt.Sprintf("/api/v1/repos/%s/%s/commits/%s/%s", repo.OwnerName, repo.Name, sha, action),
		Commit: sha, Pick: pick, Author: commit.Author.Name,
		Title: change.Title, Body: change.Body, Branch: branch, Private: !shown,
	}
	if change.Merge {
		data.MergeParent = change.Parent().Hash.String()
	}
	if !pick {
		data.Target = repo.DefaultBranch
	}
	data.Branches, _ = h.pickerRefs(ctx, refs, repo.OwnerName, repo.Name, repo.DefaultBranch)
	h.render(w, r, fragments.ApplyChangeDialog(data))
}
