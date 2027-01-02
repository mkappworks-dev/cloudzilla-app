package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func (h *Handler) PageMergeQueue(w http.ResponseWriter, r *http.Request) {
	repo, ok := h.readableRepoPage(w, r, chi.URLParam(r, "owner"), chi.URLParam(r, "repo"))
	if !ok {
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	ctx := r.Context()
	fail := func(err error) {
		slog.Error("PageMergeQueue", "repo_id", repo.ID, "error", err)
		h.ServerError(w, r)
	}
	branches, err := h.Services.MergeQueue.Branches(ctx, refs, repo)
	if err != nil {
		fail(err)
		return
	}
	branch := r.URL.Query().Get("branch")
	if branch == "" {
		branch = repo.DefaultBranch
		if len(branches) > 0 {
			branch = branches[0]
		}
	}
	line, err := h.Services.MergeQueue.Line(ctx, refs, repo, branch)
	if errors.Is(err, service.ErrRefNotFound) {
		h.NotFound(w, r)
		return
	}
	if err != nil {
		fail(err)
		return
	}
	viewer := viewerOf(r)
	d := view.MergeQueueData{Owner: repo.OwnerName, RepoName: repo.Name, Branch: branch, Branches: branches, HasQueue: line.Rule != nil}
	if viewer != nil {
		d.CanWrite, d.CanManage = h.Services.Repo.CanWrite(ctx, repo, *viewer), h.Services.Repo.CanManage(ctx, repo, *viewer)
	}
	d.BasePage = h.withRepoSubnav(ctx, basePage(r, h.Services), repo, "pull_requests", d.CanManage)
	if line.Rule != nil {
		d.AtOnce, d.TimeoutMinutes = line.Rule.MergeQueueBuilds, line.Rule.MergeQueueTimeoutMinutes
		d.Untested = h.queueUntested(ctx, repo, branch)
	}
	for i, p := range line.Places {
		if p.Entry == nil {
			d.Rows = append(d.Rows, view.MergeQueueRow{})
			continue
		}
		row := view.MergeQueueRow{Title: p.Pulls[len(p.Pulls)-1].Title, Spot: queueSpot(repo, branch, line, i)}
		for _, m := range p.Pulls {
			row.Numbers = append(row.Numbers, m.Number)
			row.Fork = row.Fork || m.CrossRepo
		}
		d.Rows = append(d.Rows, row)
	}
	h.render(w, r, pages.MergeQueue(d))
}

func (h *Handler) queueUntested(ctx context.Context, repo *model.Repository, branch string) bool {
	untested, err := h.Services.MergeQueue.Untested(ctx, repo, branch)
	if err != nil {
		slog.Warn("looking for a workflow that tests the merge queue failed; the page won't warn", "repo_id", repo.ID, "branch", branch, "error", err)
	}
	return untested
}

// queueSpot tells of the entry at index i of line, which the viewer can see.
func queueSpot(repo *model.Repository, branch string, line *service.QueueLine, i int) components.QueueSpot {
	p := line.Places[i]
	e := p.Entry
	out := components.QueueSpot{
		RepoPath: "/" + repo.OwnerName + "/" + repo.Name, Branch: branch, Place: i + 1, State: e.State, AtOnce: line.Rule.MergeQueueBuilds,
		Strategy: e.Strategy, AddedBy: e.AddedByName, AddedAt: e.CreatedAt,
	}
	if i > 0 && line.Places[i-1].Entry != nil {
		out.Ahead = line.Places[i-1].Entry.Top().Number
	}
	if e.CommitSHA == "" {
		note, number, _ := strings.Cut(e.Note, " ")
		out.Note = note
		out.NoteNumber, _ = strconv.Atoi(number)
		return out
	}
	out.Commit = e.CommitSHA
	if e.TestedSHA != e.CommitSHA {
		out.OwnCommit = e.TestedSHA
	}
	out.Checks = components.CheckTally{Total: p.Checks.Total, Passed: p.Checks.Passed, Failed: len(p.Checks.Failed)}
	out.HeldChecks = heldChecks(p.Statuses, line.Rule.RequireStatusChecks)
	if out.Failed() {
		out.HeldChecks = out.HeldChecks[:min(len(out.HeldChecks), len(p.Checks.Failed))]
	}
	if at := slices.IndexFunc(out.HeldChecks, func(c components.HeldCheck) bool { return c.URL != "" }); at >= 0 {
		out.ChecksURL = out.HeldChecks[at].URL
	} else if at := slices.IndexFunc(p.Statuses, func(s model.CommitStatus) bool { return s.TargetURL != "" }); at >= 0 {
		out.ChecksURL = p.Statuses[at].TargetURL
	}
	return out
}

// fillQueue adds to box what the merge box says of the queue that pull merges through.
func (h *Handler) fillQueue(ctx context.Context, refs service.RefView, box *components.MergeabilityBoxData, repo *model.Repository, pull *model.PullRequest, st *model.Stack, warn func(string, error)) {
	at, err := h.Services.MergeQueue.StandingOf(ctx, refs, repo, pull)
	if err != nil {
		warn("the merge queue lookup failed; the merge box won't show its place", err)
	}
	if at == nil || at.Line.Rule == nil {
		return
	}
	q := box.Queue
	q.Waiting = len(at.Line.Places)
	q.CanSkip = box.CanManage && at.Line.Rule.AllowAdminBypass
	switch {
	case at.In && at.Place > 0:
		spot := queueSpot(repo, at.Branch, at.Line, at.Place-1)
		q.Spot = &spot
		return
	case at.In:
		q.Spot = &components.QueueSpot{}
		return
	case at.Left != nil:
		q.Left = &components.LeftQueue{Reason: at.Left.Detail, At: at.Left.CreatedAt}
	}
	if box.CanWrite {
		head, _, err := h.Services.Code.ResolveRef(ctx, refs, pull.HeadRef())
		if err != nil {
			warn("the head lookup failed; adding to the merge queue won't name a commit", err)
		} else {
			q.HeadSHA = head.Hash.String()
		}
		joining := []model.PullRequest{*pull}
		if st != nil {
			joining = st.Members[:st.Index(pull.ID)+1]
		}
		if q.ForkCommit, err = h.Services.MergeQueue.ApprovesRun(ctx, repo, at.Branch, joining); err != nil {
			warn("looking for commits from a fork failed; the merge box won't say that adding approves a Run", err)
		}
	}
}

// queueButton is the link to the merge queues of a repository and how many wait there, or "" when none of its branches has one.
func (h *Handler) queueButton(ctx context.Context, refs service.RefView, repo *model.Repository) (url string, waiting int) {
	branches, err := h.Services.MergeQueue.Branches(ctx, refs, repo)
	if err == nil && len(branches) > 0 {
		url = "/" + repo.OwnerName + "/" + repo.Name + "/queue"
		waiting, err = h.Services.MergeQueue.Count(ctx, repo.ID, branches)
	}
	if err != nil {
		slog.Warn("pulls: merge queue lookup failed", "repo_id", repo.ID, "error", err)
	}
	return url, waiting
}

func (h *Handler) queuePlaces(ctx context.Context, pullIDs []int64, viewer *int64) map[int64]components.QueuedAt {
	places, err := h.Services.MergeQueue.Places(ctx, pullIDs, viewer)
	if err != nil {
		slog.Warn("merge queue places lookup failed; the list won't mark queued pull requests", "error", err)
	}
	out := make(map[int64]components.QueuedAt, len(places))
	for id, p := range places {
		out[id] = components.QueuedAt{Branch: p.Branch, Place: p.Place}
	}
	return out
}
