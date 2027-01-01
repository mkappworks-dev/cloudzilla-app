package handler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func (h *Handler) PageNewPull(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	repo, ok := h.readableRepo(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}

	if h.refusedForm(w, r, repo, claims.UserID, model.ContributePulls) {
		return
	}

	templateBody, _ := h.Services.Code.GetPRTemplate(r.Context(), refs, repo.DefaultBranch)
	branches, listErr := h.tryListBranches(r.Context(), refs, owner, repoName, repo.DefaultBranch)

	base := firstNonEmpty(r.URL.Query().Get("base"), repo.DefaultBranch)
	head := r.URL.Query().Get("head")

	canManage := h.Services.Repo.CanManage(r.Context(), repo, claims.UserID)
	canWrite := h.Services.Repo.CanWrite(r.Context(), repo, claims.UserID)

	allLabels, err := h.Services.Label.ListByRepo(r.Context(), owner, repoName)
	if err != nil {
		slog.Warn("new PR: label list failed", "owner", owner, "repo", repoName, "error", err)
	}

	hc := h.pickHead(r.Context(), repo, claims.UserID, r.URL.Query().Get("head_repo"), r.URL.Query().Has("head_repo"), canWrite)

	if head == "" {
		head = h.defaultHead(r.Context(), refs, owner, repoName, hc, base)
	}
	var suggested []model.User
	// Reviewers are suggested from the files a head changes in the base repository, which a fork's branch isn't in.
	if head != "" && hc.repo == "" {
		if suggested, err = h.Services.Pull.SuggestReviewers(r.Context(), refs, base, head, 5); err != nil {
			slog.Warn("new PR: suggest reviewers failed", "owner", owner, "repo", repoName, "error", err)
		}
	}
	collaborators, err := h.Services.Repo.ListAssignable(r.Context(), repo)
	if err != nil {
		slog.Warn("new PR: list collaborators failed", "owner", owner, "repo", repoName, "error", err)
	}
	unopened := h.unopenedPull(r.Context(), refs, repo, head, base, hc.repo != "")
	collaborators, suggested = h.whoSee(r.Context(), unopened, collaborators), h.usersWhoSee(r.Context(), unopened, suggested)

	teamOpts := h.reviewerTeamOptions(r.Context(), repo, unopened, nil, h.suggestedTeamSlugs(r.Context(), refs, repo, base, head, hc.repo))
	r, free := holdDiffSlot(r)
	defer free()
	r = h.withAvatars(r, append(usernames(suggested), collaboratorUsernames(collaborators)...)...)
	h.render(w, r, pages.PullNew(view.PullNewData{
		BasePage:       h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "pull_requests", canManage),
		Repo:           *repo,
		Owner:          owner,
		RepoName:       repoName,
		TemplateBody:   templateBody,
		Branches:       branches,
		BranchesFailed: listErr != nil,
		Base:           base,
		Head:           head,
		CanWrite:       canWrite,
		AllLabels:      allLabels,

		HeadRepo:        hc.repo,
		HeadRepoChoices: hc.choices,
		HeadBranches:    hc.branches,
		Preview:         h.newPullPreview(r.Context(), refs, repo, claims, hc, branches, base, head, false),
		Reviewer: components.ReviewerPickerData{
			Suggested: toReviewerOptions(suggested, nil),
			All:       append(collaboratorsToReviewerOptions(collaborators, nil), teamOpts...),
		},
	}))
}

func (h *Handler) defaultHead(ctx context.Context, refs service.RefView, owner, repoName string, hc headChoice, base string) string {
	if hc.repo != "" && len(hc.branches) == 0 {
		return ""
	}
	head, err := h.Services.Code.NewestBranchAhead(ctx, refs, hc.refs, base)
	if err != nil {
		slog.Warn("new PR: no head suggested", "owner", owner, "repo", repoName, "head_repo", hc.repo, "base", base, "error", err)
	}
	return head
}

// errBranchListing means the branches couldn't be listed, so neither a present nor a missing branch can be claimed.
var errBranchListing = errors.New("branch listing unavailable")

func missingBranch(hc headChoice, baseBranches []service.BranchInfo, base, head string) (name, repo string, isBase bool, err error) {
	headBranches := baseBranches
	if hc.repo != "" {
		headBranches = hc.branches
	}
	// An empty list is how a failed ListRefs reaches here; a repository with no branches has nothing to compare either.
	if len(baseBranches) == 0 || len(headBranches) == 0 {
		return "", "", false, errBranchListing
	}
	switch {
	case !hasBranch(baseBranches, base):
		return base, "", true, nil
	case head != "" && !hasBranch(headBranches, head):
		return head, hc.repo, false, nil
	}
	return "", "", false, nil
}

// comparePreview takes hc only from pickHead, which has checked the viewer may use it. baseBranches are the base
// repository's branches, checked first so a stale link is named instead of reported as a failed comparison.
func (h *Handler) comparePreview(ctx context.Context, refs service.RefView, owner, repoName string, hc headChoice, baseBranches []service.BranchInfo, base, head string) *view.PullCompareData {
	if base == "" {
		return nil
	}
	data := &view.PullCompareData{Owner: owner, RepoName: repoName, Base: base, BaseLabel: base, HeadLabel: head, HeadOwner: owner, HeadRepoName: repoName}
	if hc.repo != "" {
		data.HeadOwner, data.HeadRepoName, _ = strings.Cut(hc.repo, "/")
		data.BaseLabel = owner + "/" + repoName + ":" + base
		data.HeadLabel = hc.repo + ":" + head
	}
	missing, in, isBase, err := missingBranch(hc, baseBranches, base, head)
	if err != nil {
		slog.Warn("new PR: branch listing unavailable", "owner", owner, "repo", repoName, "head_repo", hc.repo)
		data.ListFailed = true
		return data
	}
	if missing != "" {
		data.Missing, data.MissingIn, data.MissingBase = missing, in, isBase
		return data
	}
	if head == "" {
		data.NoHead = true
		return data
	}
	cmp, err := h.Services.Code.Compare(ctx, refs, hc.refs, base, head)
	if service.IsTooLarge(err) {
		data.TooLarge = true
		return data
	}
	if err != nil {
		slog.Warn("new PR: compare failed", "owner", owner, "repo", repoName, "base", base, "head", head, "error", err)
		return data
	}
	data.Comparison = cmp
	return data
}

// newPullPreview is comparePreview with the Stack a new pull request would join, left out where none can be opened.
func (h *Handler) newPullPreview(ctx context.Context, refs service.RefView, repo *model.Repository, claims middleware.Claims, hc headChoice, baseBranches []service.BranchInfo, base, head string, allowEdits bool) *view.PullCompareData {
	data := h.comparePreview(ctx, refs, repo.OwnerName, repo.Name, hc, baseBranches, base, head)
	if data != nil && !data.ListFailed && data.Missing == "" {
		data.Edits = h.maintainerEditsOffer(ctx, hc, head, claims, allowEdits)
	}
	if data == nil || data.ListFailed || data.Missing != "" || data.NoHead || (data.Comparison != nil && data.Comparison.TotalCommits == 0) {
		return data
	}
	below, err := h.Services.Pull.StackBelow(ctx, repo, claims.UserID, hc.repo, head, base)
	if err != nil {
		slog.Warn("new PR: stack lookup failed", "repo_id", repo.ID, "base", base, "head", head, "error", err)
		return data
	}
	if len(below) > 0 {
		data.Stack = stackChain(repo.OwnerName, repo.Name, &model.Stack{Members: below}, &model.PullRequest{}, "")
		data.Stack.Members = append(data.Stack.Members, components.StackChainMember{NewHead: head})
	}
	return data
}

// listBranches is nil when listing failed, which missingBranch reports as errBranchListing.
func (h *Handler) listBranches(ctx context.Context, refs service.RefView, owner, repoName, defaultBranch string) []service.BranchInfo {
	branches, _ := h.tryListBranches(ctx, refs, owner, repoName, defaultBranch)
	return branches
}

func (h *Handler) tryListBranches(ctx context.Context, refs service.RefView, owner, repoName, defaultBranch string) ([]service.BranchInfo, error) {
	listed, err := h.Services.Code.ListRefs(ctx, refs, defaultBranch)
	if err != nil {
		slog.Warn("new PR: list branches failed", "owner", owner, "repo", repoName, "error", err)
		return nil, err
	}
	return listed.Branches, nil
}

func hasBranch(branches []service.BranchInfo, name string) bool {
	return slices.ContainsFunc(branches, func(b service.BranchInfo) bool { return b.Name == name })
}

func (h *Handler) PageNewPullCompare(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	repo, ok := h.readableRepo(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	q := r.URL.Query()
	hc := h.pickHead(r.Context(), repo, claims.UserID, q.Get("head_repo"), true, true)
	if hc.unknown {
		writeError(w, http.StatusNotFound, "head repository not available")
		return
	}
	r, free := holdDiffSlot(r)
	defer free()
	data := h.newPullPreview(r.Context(), refs, repo, claims, hc, h.listBranches(r.Context(), refs, owner, repoName, repo.DefaultBranch), q.Get("base_branch"), q.Get("head_branch"), false)
	if data == nil {
		writeError(w, http.StatusBadRequest, "base_branch is required")
		return
	}
	h.render(w, r, pages.PullCompareFragment(data))
}

func (h *Handler) PageNewPullSubmit(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	repo, ok := h.readableRepo(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}

	branches, listErr := h.tryListBranches(r.Context(), refs, owner, repoName, repo.DefaultBranch)

	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid form")
		return
	}
	title := r.FormValue("title")
	body := r.FormValue("body")
	headBranch := r.FormValue("head_branch")
	baseBranch := r.FormValue("base_branch")
	isDraft := r.FormValue("draft") == "1"
	allowEdits := r.FormValue("allow_maintainer_edits") == "true"
	hc := h.pickHead(r.Context(), repo, claims.UserID, r.FormValue("head_repo"), true, true)

	canManage := h.Services.Repo.CanManage(r.Context(), repo, claims.UserID)
	// Opening a PR needs only read access; labels and reviewers are write-only metadata.
	canWrite := h.Services.Repo.CanWrite(r.Context(), repo, claims.UserID)
	allLabels, err := h.Services.Label.ListByRepo(r.Context(), owner, repoName)
	if err != nil {
		slog.Warn("new PR: label list failed", "owner", owner, "repo", repoName, "error", err)
	}

	errCollaborators, err := h.Services.Repo.ListAssignable(r.Context(), repo)
	if err != nil {
		slog.Warn("new PR: list collaborators failed", "owner", owner, "repo", repoName, "error", err)
	}
	var errSuggested []model.User
	if headBranch != "" && hc.repo == "" {
		if errSuggested, err = h.Services.Pull.SuggestReviewers(r.Context(), refs, baseBranch, headBranch, 5); err != nil {
			slog.Warn("new PR: suggest reviewers failed", "owner", owner, "repo", repoName, "error", err)
		}
	}
	unopened := h.unopenedPull(r.Context(), refs, repo, headBranch, baseBranch, hc.repo != "")
	errCollaborators, errSuggested = h.whoSee(r.Context(), unopened, errCollaborators), h.usersWhoSee(r.Context(), unopened, errSuggested)
	selectedReviewers := make(map[string]bool, len(r.Form["reviewers"]))
	var reviewerNames, reviewerTeams []string
	for _, u := range r.Form["reviewers"] {
		selectedReviewers[u] = true
		if _, slug, isTeam := strings.Cut(u, "/"); isTeam {
			reviewerTeams = append(reviewerTeams, slug)
		} else {
			reviewerNames = append(reviewerNames, u)
		}
	}
	errTeamOpts := h.reviewerTeamOptions(r.Context(), repo, unopened, selectedReviewers, nil)

	renderErr := func(msg string) {
		r, free := holdDiffSlot(r)
		defer free()
		r = h.withAvatars(r, append(usernames(errSuggested), collaboratorUsernames(errCollaborators)...)...)
		h.render(w, r, pages.PullNew(view.PullNewData{
			BasePage:       h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "pull_requests", canManage),
			Repo:           *repo,
			Owner:          owner,
			RepoName:       repoName,
			Title:          title,
			TemplateBody:   body,
			Branches:       branches,
			BranchesFailed: listErr != nil,
			Base:           baseBranch,
			Head:           headBranch,
			CanWrite:       canWrite,
			AllLabels:      allLabels,
			Error:          msg,

			HeadRepo:        hc.repo,
			HeadRepoChoices: hc.choices,
			HeadBranches:    hc.branches,
			Preview:         h.newPullPreview(r.Context(), refs, repo, claims, hc, branches, baseBranch, headBranch, allowEdits),
			Reviewer: components.ReviewerPickerData{
				Suggested: toReviewerOptions(errSuggested, selectedReviewers),
				All:       append(collaboratorsToReviewerOptions(errCollaborators, selectedReviewers), errTeamOpts...),
			},
		}))
	}

	if h.refusedSubmit(w, r, repo, claims.UserID, model.ContributePulls, renderErr) {
		return
	}
	if title == "" {
		renderErr("Title is required")
		return
	}
	if hc.unknown {
		// Falling back to the base would open a pull request from a different branch than the one chosen.
		renderErr("The head repository is not available to you.")
		return
	}

	if headBranch == "" && listErr == nil {
		renderErr("Choose a head branch.")
		return
	}

	// Only the existence check: CreateFromHead computes the comparison itself.
	switch missing, _, _, err := missingBranch(hc, branches, baseBranch, headBranch); {
	case errors.Is(err, errBranchListing):
		renderErr(view.BranchListingMessage)
		return
	case missing != "":
		renderErr("Pick a base and head branch that exist.")
		return
	}

	if allowEdits {
		if err := h.mayAllowMaintainerEdits(r.Context(), repo, hc.repo, headBranch, claims); err != nil {
			renderErr(createFailedMessage(err, "pull request", "owner", owner, "repo", repoName))
			return
		}
	}
	pr, err := h.Services.Pull.CreateFromHead(r.Context(), owner, repoName, hc.repo, claims.UserID, title, body, headBranch, baseBranch, isDraft, claims.Targets)
	if errors.Is(err, service.ErrPullNoChanges) {
		renderErr(pullNoChangesMessage(baseBranch))
		return
	}
	if errors.Is(err, service.ErrPullHeadBranchMissing) || errors.Is(err, service.ErrPullBaseBranchMissing) {
		renderErr("Pick a base and head branch that exist.")
		return
	}
	if errors.Is(err, service.ErrPullShowsPrivate) || errors.Is(err, service.ErrPullHeadTooLarge) {
		renderErr(err.Error())
		return
	}
	if err != nil {
		renderErr(createFailedMessage(err, "pull request", "owner", owner, "repo", repoName))
		return
	}

	if allowEdits {
		h.allowOnCreate(r.Context(), repo, pr, claims)
	}
	// Dispatched in line, before the reviewer requests below, so each webhook queues opened ahead of review_requested.
	h.Services.Webhook.DispatchPull(repo.ID, pr.ID, "pull_request", h.Services.Webhook.PullPayload("opened", *repo, *pr))

	if canWrite {
		for _, raw := range r.Form["labels"] {
			if id, err := strconv.ParseInt(raw, 10, 64); err == nil {
				if aerr := h.Services.Label.AddToPull(r.Context(), owner, repoName, pr.Number, id); aerr != nil {
					slog.Warn("new PR: attach label failed", "label_id", id, "error", aerr)
				}
			}
		}

		if len(reviewerTeams) > 0 {
			if rerr := h.Services.PullReview.RequestTeams(r.Context(), owner, repoName, pr.Number, claims.UserID, claims.Username, reviewerTeams); rerr != nil {
				slog.Warn("new PR: request reviewer teams failed", "error", rerr)
			}
		}
		if usernames := reviewerNames; len(usernames) > 0 {
			if reviewers, rerr := h.Services.User.GetManyByUsernames(r.Context(), usernames); rerr != nil {
				slog.Warn("new PR: resolve reviewer usernames failed", "error", rerr)
			} else {
				// A crafted POST must not pull accounts that can't read the repo into the PR.
				eligible := reviewers[:0]
				for _, u := range reviewers {
					if !h.Services.Repo.CanRead(r.Context(), repo, &u.ID) {
						continue
					}
					if sees, verr := h.Services.Pull.VisibleTo(r.Context(), pr, &u.ID); verr == nil && sees {
						eligible = append(eligible, u)
					}
				}
				if len(eligible) > 0 {
					if rerr := h.Services.PullReview.RequestReviewers(r.Context(), owner, repoName, pr.Number, claims.UserID, claims.Username, eligible); rerr != nil {
						slog.Warn("new PR: request reviewers failed", "error", rerr)
					}
				}
			}
		}
	}

	http.Redirect(w, r, fmt.Sprintf("/%s/%s/pulls/%d", owner, repoName, pr.Number), http.StatusSeeOther)
}

// unopenedPull hides the pull request from everybody but managers when its lists can't be read.
func (h *Handler) unopenedPull(ctx context.Context, refs service.RefView, repo *model.Repository, head, base string, crossRepo bool) *model.PullRequest {
	pull, err := h.Services.Pull.Unopened(ctx, refs, repo, head, base, crossRepo)
	if err != nil {
		slog.Warn("new PR: reading invite lists failed; its pickers offer nobody", "repo_id", repo.ID, "error", err)
		nobody := int64(0)
		return &model.PullRequest{RepoID: repo.ID, Lists: &model.PullLists{Head: &nobody}}
	}
	return pull
}

func (h *Handler) usersWhoSee(ctx context.Context, pull *model.PullRequest, users []model.User) []model.User {
	if !pull.Lists.Hidden() {
		return users
	}
	seen := make([]model.User, 0, len(users))
	for _, u := range users {
		if sees, err := h.Services.Pull.VisibleTo(ctx, pull, &u.ID); err == nil && sees {
			seen = append(seen, u)
		}
	}
	return seen
}

func (h *Handler) reviewerTeamOptions(ctx context.Context, repo *model.Repository, pull *model.PullRequest, selected map[string]bool, suggested []string) []components.ReviewerOption {
	grants, err := h.Services.PullReview.RequestableTeams(ctx, repo, pull)
	if err != nil {
		slog.Warn("new PR: list requestable teams failed", "owner", repo.OwnerName, "repo", repo.Name, "error", err)
		return nil
	}
	opts := make([]components.ReviewerOption, 0, len(grants))
	for _, g := range grants {
		name := repo.OwnerName + "/" + g.TeamSlug
		opts = append(opts, components.ReviewerOption{
			Username: name, Team: true,
			Selected: selected[name] || slices.Contains(suggested, g.TeamSlug),
		})
	}
	return opts
}

func (h *Handler) suggestedTeamSlugs(ctx context.Context, refs service.RefView, repo *model.Repository, base, head, headRepo string) []string {
	if head == "" || headRepo != "" {
		return nil
	}
	slugs, err := h.Services.Pull.CodeOwnerTeamSlugs(ctx, refs, base, head)
	if err != nil {
		slog.Warn("new PR: suggest reviewer teams failed", "owner", repo.OwnerName, "repo", repo.Name, "error", err)
	}
	return slugs
}

func toReviewerOptions(users []model.User, selected map[string]bool) []components.ReviewerOption {
	opts := make([]components.ReviewerOption, 0, len(users))
	for _, u := range users {
		opts = append(opts, components.ReviewerOption{Username: u.Username, Selected: selected[u.Username]})
	}
	return opts
}

func collaboratorsToReviewerOptions(perms []model.Permission, selected map[string]bool) []components.ReviewerOption {
	opts := make([]components.ReviewerOption, 0, len(perms))
	for _, p := range perms {
		opts = append(opts, components.ReviewerOption{Username: p.Username, Selected: selected[p.Username]})
	}
	return opts
}

type headChoice struct {
	repo     string // "owner/name" of the selected head, empty for the base itself
	choices  []string
	branches []service.BranchInfo
	refs     service.RefView // the zero value when the head is in the base repository
	fork     *model.Repository
	unknown  bool // a head was requested that the viewer may not use
}

// An unknown or unwritable request falls back to the base; with none requested, a viewer who can't write the base starts on
// their own fork, since a branch there is the only head they can offer.
func (h *Handler) pickHead(ctx context.Context, base *model.Repository, viewerID int64, requested string, explicit, canWrite bool) headChoice {
	var hc headChoice
	repos, err := h.Services.Pull.HeadRepoChoices(ctx, base, viewerID)
	if err != nil {
		slog.Warn("new PR: head repository choices failed", "repo_id", base.ID, "error", err)
		return hc
	}
	for _, r := range repos {
		hc.choices = append(hc.choices, r.OwnerName+"/"+r.Name)
	}
	if requested == "" && !explicit && !canWrite {
		if own, err := h.Services.Repo.ForksOwnedBy(ctx, base.ID, viewerID); err == nil && len(own) > 0 {
			requested = own[0].OwnerName + "/" + own[0].Name
		}
	}
	at := slices.Index(hc.choices, requested)
	if at < 0 {
		hc.unknown = requested != ""
		return hc
	}
	hc.repo, hc.fork = requested, &repos[at]
	hc.refs = h.embeddedRefs(ctx, &repos[at], &viewerID)
	hc.branches = h.listBranches(ctx, hc.refs, repos[at].OwnerName, repos[at].Name, base.DefaultBranch)
	return hc
}
