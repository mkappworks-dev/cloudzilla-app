package handler

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func (h *Handler) PagePullCommits(w http.ResponseWriter, r *http.Request) {
	readAt := time.Now()
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		http.Error(w, "invalid pull number", http.StatusBadRequest)
		return
	}

	repo, err := h.Services.Repo.Get(r.Context(), owner, repoName)
	if err != nil {
		h.NotFound(w, r)
		return
	}

	var viewerID *int64
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		viewerID = &claims.UserID
	}
	if !h.Services.Repo.CanRead(r.Context(), repo, viewerID) {
		h.NotFound(w, r)
		return
	}

	pull, err := h.Services.Pull.Get(r.Context(), owner, repoName, number)
	if err != nil {
		h.NotFound(w, r)
		return
	}
	h.hidePullHead(r, pull)

	var loadErrCommits bool
	var commits []service.CommitSummary
	base, head, rangeKnown := pullDiffRefs(pull)
	if rangeKnown {
		commits, err = h.Services.Code.PullCommits(r.Context(), owner, repoName, base, head)
		if err != nil {
			slog.Warn("pull commits: git walk failed", "owner", owner, "repo", repoName, "pull_number", number, "error", err)
			commits = nil
			loadErrCommits = true
		}
	}

	var authorUsername string
	if author, err := h.Services.User.GetByID(r.Context(), pull.AuthorID); err == nil {
		authorUsername = author.Username
	} else {
		slog.Warn("pull commits: author lookup failed; falling back to name",
			"owner", owner, "repo", repoName, "pull_number", number, "author_id", pull.AuthorID, "error", err)
	}

	canManage := false
	canWrite := false
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		canManage = h.Services.Repo.CanManage(r.Context(), repo, claims.UserID)
		canWrite = h.Services.Repo.CanWrite(r.Context(), repo, claims.UserID)
	}

	chromeCounts := h.pullChromeCounts(r.Context(), repo, owner, repoName, pull, pullViewer{viewerIDOf(r), canWrite, readAt}, commitsBadge)
	st := h.pullStack(r.Context(), pull)
	chromeCounts.Stack = stackChain(owner, repoName, st, pull, "/commits")
	chromeCounts.Blockers = h.pullBlockers(r.Context(), repo, owner, repoName, pull, st, canWrite, canManage)
	chromeCounts.CommitsCount = len(commits)

	h.render(w, r, pages.PullCommits(view.PullCommitsData{
		BasePage:         h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "pull_requests", canManage),
		OwnerName:        owner,
		Repo:             repo,
		Pull:             pull,
		AuthorUsername:   authorUsername,
		Commits:          commits,
		CanWrite:         canWrite,
		PullChromeCounts: chromeCounts,
		LoadError:        loadErrCommits,
		Unavailable:      !rangeKnown,
	}))
}

func (h *Handler) PagePullChecks(w http.ResponseWriter, r *http.Request) {
	readAt := time.Now()
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		http.Error(w, "invalid pull number", http.StatusBadRequest)
		return
	}

	repo, err := h.Services.Repo.Get(r.Context(), owner, repoName)
	if err != nil {
		h.NotFound(w, r)
		return
	}

	var viewerID *int64
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		viewerID = &claims.UserID
	}
	if !h.Services.Repo.CanRead(r.Context(), repo, viewerID) {
		h.NotFound(w, r)
		return
	}

	pull, err := h.Services.Pull.Get(r.Context(), owner, repoName, number)
	if err != nil {
		h.NotFound(w, r)
		return
	}
	h.hidePullHead(r, pull)

	var statuses []model.CommitStatus
	var loadErrChecks bool
	var headSHA string
	headCommit, _, rerr := h.Services.Code.ResolveRef(r.Context(), owner, repoName, pull.HeadRef())
	if rerr != nil {
		slog.Warn("pull checks: ref resolution failed", "owner", owner, "repo", repoName, "pull_number", number, "error", rerr)
		loadErrChecks = true
	} else {
		headSHA = headCommit.Hash.String()
		var serr error
		statuses, serr = h.Services.CommitStatus.List(r.Context(), owner, repoName, headSHA)
		if serr != nil {
			slog.Warn("pull checks: status list failed", "owner", owner, "repo", repoName, "pull_number", number, "error", serr)
			loadErrChecks = true
		}
	}

	var authorUsername string
	if author, err := h.Services.User.GetByID(r.Context(), pull.AuthorID); err == nil {
		authorUsername = author.Username
	} else {
		slog.Warn("pull checks: author lookup failed; falling back to name",
			"owner", owner, "repo", repoName, "pull_number", number, "author_id", pull.AuthorID, "error", err)
	}

	canManage := false
	canWrite := false
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		canManage = h.Services.Repo.CanManage(r.Context(), repo, claims.UserID)
		canWrite = h.Services.Repo.CanWrite(r.Context(), repo, claims.UserID)
	}

	runs, rows := h.checkRuns(r.Context(), repo, statuses, canWrite, viewerOf(r))
	chromeCounts := h.pullChromeCounts(r.Context(), repo, owner, repoName, pull, pullViewer{viewerIDOf(r), canWrite, readAt}, checksBadge)
	st := h.pullStack(r.Context(), pull)
	chromeCounts.Stack = stackChain(owner, repoName, st, pull, "/checks")
	chromeCounts.Blockers = h.pullBlockers(r.Context(), repo, owner, repoName, pull, st, canWrite, canManage)
	chromeCounts.ChecksTotal, chromeCounts.ChecksPassed = checkCounts(statuses)

	h.render(w, r, pages.PullChecks(view.PullChecksData{
		BasePage:         h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "pull_requests", canManage),
		OwnerName:        owner,
		Repo:             repo,
		Pull:             pull,
		AuthorUsername:   authorUsername,
		Runs:             runs,
		Rows:             rows,
		States:           statusStates(statuses),
		HeadSHA:          headSHA,
		CanWrite:         canWrite,
		PullChromeCounts: chromeCounts,
		LoadError:        loadErrChecks,
	}))
}

func (h *Handler) PagePullFiles(w http.ResponseWriter, r *http.Request) {
	readAt := time.Now()
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		http.Error(w, "invalid pull number", http.StatusBadRequest)
		return
	}

	repo, err := h.Services.Repo.Get(r.Context(), owner, repoName)
	if err != nil {
		h.NotFound(w, r)
		return
	}

	var viewerID *int64
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		viewerID = &claims.UserID
	}
	if !h.Services.Repo.CanRead(r.Context(), repo, viewerID) {
		h.NotFound(w, r)
		return
	}

	pull, err := h.Services.Pull.Get(r.Context(), owner, repoName, number)
	if err != nil {
		h.NotFound(w, r)
		return
	}
	h.hidePullHead(r, pull)

	var loadErrFiles bool
	diff := &service.PRDiffResult{}
	base, head, rangeKnown := pullDiffRefs(pull)
	if rangeKnown {
		diff, err = h.Services.Code.GetPullDiff(r.Context(), owner, repoName, base, head)
		if err != nil {
			slog.Warn("pull files: get pull diff failed", "owner", owner, "repo", repoName, "pull_number", number, "error", err)
			diff = &service.PRDiffResult{}
			loadErrFiles = true
		}
	}

	viewer := viewerIDOf(r)
	var threads []model.PullReviewThread
	if rangeKnown && !loadErrFiles {
		threads, err = h.Services.PullLineComment.Reanchor(r.Context(), owner, repoName, pull, diff.Files, viewer)
		if err != nil {
			slog.Warn("pull files: reanchor threads failed", "owner", owner, "repo", repoName, "pull_number", number, "error", err)
		}
	} else {
		threads, _ = h.Services.PullLineComment.ListThreads(r.Context(), pull.ID, viewer)
	}

	var paths []service.DiffPaths
	if !loadErrFiles {
		paths = make([]service.DiffPaths, 0, len(diff.Files))
	}
	for _, f := range diff.Files {
		paths = append(paths, service.DiffPaths{Old: f.OldPath, New: f.DisplayPath()})
	}
	canWrite := viewerID != nil && h.Services.Repo.CanWrite(r.Context(), repo, *viewerID)
	who := pullViewer{viewer, canWrite, readAt}
	whole, sinceReview := diff, h.sinceReview(r.Context(), owner, repoName, pull, who, paths)
	show := sinceReview.Show(r.URL.Query().Get("show"))

	var commits []service.CommitSummary
	var commitRange view.CommitRange
	if rangeKnown {
		commits, err = h.Services.Code.PullCommitsUnverified(r.Context(), owner, repoName, base, head)
		if err != nil {
			slog.Warn("pull files: commit walk failed; no commit ranges", "owner", owner, "repo", repoName, "pull_number", number, "error", err)
		} else if !loadErrFiles {
			commitRange = view.NewCommitRange(commits, r.URL.Query().Get("from"), r.URL.Query().Get("to"))
		}
	}
	var hiddenThreads map[string]int
	switch {
	case commitRange.Active():
		show = view.AllFiles
		diff, err = h.pullRangeDiff(r.Context(), owner, repoName, base, commitRange, whole)
		switch {
		case err != nil:
			slog.Warn("pull files: commit range diff failed", "owner", owner, "repo", repoName, "pull_number", number, "from", commitRange.From, "to", commitRange.To, "error", err)
			diff, loadErrFiles, threads = &service.PRDiffResult{}, true, nil
		case commitRange.Old():
			threads = nil
		default:
			threads, hiddenThreads = view.ThreadsInSince(diff.Files, threads)
		}
	case show == view.NewChanges:
		narrow, err := h.Services.Code.DiffSince(r.Context(), owner, repoName, sinceReview.Reviewed, pull.BaseBranch, pull.HeadSHA, whole.Files, sinceReview.Changes)
		if err != nil {
			slog.Warn("pull files: diff since review failed; showing the whole diff", "owner", owner, "repo", repoName, "pull_number", number, "error", err)
			show = view.AllFiles
		} else {
			diff = narrow
			threads, hiddenThreads = view.ThreadsInSince(diff.Files, threads)
		}
	}
	h.Services.Code.HighlightDiffs(r.Context(), owner, repoName, diff.Files)

	rawLineComments, _ := h.Services.PullLineComment.ListByPull(r.Context(), owner, repoName, number, viewer)
	unresolvedByPath, unresolved := view.CountUnresolved(threads, rawLineComments)
	threadsByPath := map[string]int{}
	for _, t := range threads {
		threadsByPath[t.Path]++
	}

	fileViews := map[string]service.FileViewState{}
	if viewer != 0 && !commitRange.Old() {
		marks, err := h.Services.PullFileView.Marks(r.Context(), pull.ID, viewer)
		if err != nil {
			slog.Warn("pull files: viewed marks failed", "owner", owner, "repo", repoName, "pull_number", number, "error", err)
		}
		for _, f := range diff.Files {
			fileViews[f.DisplayPath()] = service.FileViewStateOf(f, marks)
		}
	}

	canManage := viewerID != nil && h.Services.Repo.CanManage(r.Context(), repo, *viewerID)
	st := h.pullStack(r.Context(), pull)
	var blockers []components.Blocker
	conflicts := map[string]bool{}
	if pull.State == model.PRStateOpen {
		inputs := h.loadMergeInputs(r.Context(), repo, owner, repoName, pull, st, canWrite, canManage)
		blockers = blockerStrip(inputs, owner, repoName, pull)
		if !commitRange.Old() {
			for _, p := range inputs.ConflictPaths {
				conflicts[p] = true
			}
		}
	}

	chromeCounts := h.pullChromeCounts(r.Context(), repo, owner, repoName, pull, who, filesBadge|commitsBadge)
	chromeCounts.CommitsCount = len(commits)
	chromeCounts.SinceReview = sinceReview
	since := map[string]bool{}
	if sinceReview != nil {
		for _, c := range sinceReview.Changes {
			since[c.Path] = true
		}
	}

	// Anchor index must match the pr_files template's section id="diff-N" — both
	// iterate Diff.Files in order, so sidebar links resolve to the right section.
	tree := make([]components.DiffFileTreeItem, 0, len(diff.Files))
	for i, f := range diff.Files {
		tree = append(tree, components.DiffFileTreeItem{
			Path:       f.DisplayPath(),
			Anchor:     fmt.Sprintf("diff-%d", i),
			Added:      f.Added,
			Deleted:    f.Deleted,
			Unresolved: unresolvedByPath[f.DisplayPath()],
			Threads:    threadsByPath[f.DisplayPath()],
			Kind:       fileKind(f),
			View:       viewStateName(fileViews[f.DisplayPath()]),
			Conflict:   conflicts[f.DisplayPath()],
			Since:      since[f.DisplayPath()],
		})
	}

	commentsByThread := map[int64][]RenderedLineComment{}
	renderBody := h.bodyRenderer(r, repo, lineCommentBodies(rawLineComments)...)
	for _, v := range h.lineCommentViews(r, renderBody, owner, repoName, pull.HeadRef(), rawLineComments) {
		commentsByThread[v.ThreadID] = append(commentsByThread[v.ThreadID], v)
	}
	reads := h.conversationReads(r.Context(), pull.ID, viewer)
	rendered := make([]view.RenderedThread, 0, len(threads))
	for _, t := range threads {
		comments := commentsByThread[t.ID]
		rendered = append(rendered, view.RenderedThread{PullReviewThread: t, Comments: comments, New: view.MarkNewLineComments(comments, reads, t.ID)})
	}
	placed := view.PlaceThreads(diff.Files, rendered)

	var authorUsername string
	if author, err := h.Services.User.GetByID(r.Context(), pull.AuthorID); err == nil {
		authorUsername = author.Username
	} else {
		slog.Warn("pull files: author lookup failed; falling back to name",
			"owner", owner, "repo", repoName, "pull_number", number, "author_id", pull.AuthorID, "error", err)
	}

	chromeCounts.Blockers = blockers
	chromeCounts.Stack = stackChain(owner, repoName, st, pull, "/files")
	chromeCounts.FilesCount = len(whole.Files)

	h.render(w, h.withAvatars(r, lineCommentAuthors(rawLineComments)...), pages.PullFiles(view.PullFilesData{
		BasePage:         h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "pull_requests", canManage),
		OwnerName:        owner,
		Repo:             repo,
		Pull:             pull,
		AuthorUsername:   authorUsername,
		Tree:             tree,
		Diff:             diff,
		Show:             show,
		HiddenThreads:    hiddenThreads,
		CanWrite:         canWrite,
		LineThreads:      placed.OnLine,
		FileThreads:      placed.OnFile,
		DetachedThreads:  placed.Detached,
		Unresolved:       unresolved,
		Range:            commitRange,
		FileViews:        fileViews,
		Conflicts:        conflicts,
		PullChromeCounts: chromeCounts,
		LoadError:        loadErrFiles,
		Unavailable:      !rangeKnown,
	}))
}

func (h *Handler) pullRangeDiff(ctx context.Context, owner, repoName, base string, r view.CommitRange, whole *service.PRDiffResult) (*service.PRDiffResult, error) {
	if r.Old() {
		var err error
		if whole, err = h.Services.Code.GetPullDiff(ctx, owner, repoName, base, r.To); err != nil {
			return nil, err
		}
	}
	if r.From == "" {
		return whole, nil
	}
	return h.Services.Code.RangeDiff(ctx, owner, repoName, base, r.From, r.To, whole)
}

// A merged PR reads the tips the merge saw, since afterwards the branches show nothing. known is false for a merged PR with
// no recorded range.
func pullDiffRefs(pull *model.PullRequest) (base, head string, known bool) {
	if pull.State != model.PRStateMerged {
		return pull.BaseBranch, pull.HeadRef(), true
	}
	return pull.MergedBaseSHA, pull.MergedHeadSHA, pull.MergedHeadSHA != ""
}

type pullBadge uint8

const (
	convBadge pullBadge = 1 << iota
	commitsBadge
	checksBadge
	filesBadge
)

// Loads only the badges not in own. A tab counts its own badges from the data its body renders, so the header can't
// contradict the body (or its error banner) and nothing is loaded twice.
func (h *Handler) pullChromeCounts(ctx context.Context, repo *model.Repository, owner, repoName string, pull *model.PullRequest, who pullViewer, own pullBadge) view.PullChromeCounts {
	c := view.PullChromeCounts{ReadAt: who.ReadAt, PendingCount: h.pendingCount(ctx, pull.ID, who.ID)}
	logFail := func(what string, err error) {
		slog.Warn("pull chrome counts: "+what+" failed; tab badge may be wrong",
			"owner", owner, "repo", repoName, "pull_number", pull.Number, "error", err)
	}
	if pull.State == model.PRStateMerged {
		if events, err := h.Services.PullEvent.ListByPull(ctx, pull.ID); err == nil {
			for _, ev := range slices.Backward(events) {
				if ev.Type == model.PullEventMerged {
					c.MergedBy = ev.ActorName
					c.MergedCommits, _ = strconv.Atoi(ev.Detail)
					break
				}
			}
		} else {
			logFail("event list", err)
		}
	}
	base, head, rangeKnown := pullDiffRefs(pull)
	if own&commitsBadge == 0 && rangeKnown {
		if commits, err := h.Services.Code.PullCommitsUnverified(ctx, owner, repoName, base, head); err == nil {
			c.CommitsCount = len(commits)
		} else {
			logFail("commit walk", err)
		}
	}
	headSHA := pull.MergedHeadSHA
	if pull.State != model.PRStateMerged {
		if headCommit, _, err := h.Services.Code.ResolveRef(ctx, owner, repoName, pull.HeadRef()); err == nil {
			headSHA = headCommit.Hash.String()
		} else {
			logFail("ref resolution", err)
		}
	}
	if headSHA != "" {
		c.HeadCI = h.ciBadge(ctx, repo, headSHA)
		if own&checksBadge == 0 {
			if statuses, err := h.Services.CommitStatus.List(ctx, owner, repoName, headSHA); err == nil {
				c.ChecksTotal, c.ChecksPassed = checkCounts(statuses)
			} else {
				logFail("status list", err)
			}
		}
	}
	if own&filesBadge == 0 && rangeKnown {
		if stats, err := h.Services.Code.PullDiffStats(ctx, owner, repoName, base, head); err == nil {
			c.FilesCount = len(stats.Files)
			c.SinceReview = h.sinceReview(ctx, owner, repoName, pull, who, stats.Files)
		} else {
			logFail("pull diff stats", err)
			c.SinceReview = h.sinceReview(ctx, owner, repoName, pull, who, nil)
		}
	}
	if own&convBadge == 0 {
		n, err := h.Services.Comment.CountConversations(ctx, pull.ID, who.ID)
		if err != nil {
			logFail("conversation count", err)
		}
		c.ConversationCounts = n
	}
	return c
}

func (h *Handler) conversationReads(ctx context.Context, pullID, viewerID int64) model.ConversationReads {
	if viewerID == 0 {
		return model.ConversationReads{}
	}
	reads, err := h.Services.PullRead.List(ctx, viewerID, pullID)
	if err != nil {
		slog.Warn("pull conversation reads failed; nothing shows as new", "pull_id", pullID, "error", err)
		return model.ConversationReads{}
	}
	return reads
}

type pullViewer struct {
	ID       int64
	CanWrite bool
	ReadAt   time.Time
}

func (h *Handler) sinceReview(ctx context.Context, owner, repoName string, pull *model.PullRequest, who pullViewer, files []service.DiffPaths) *view.SinceReview {
	if who.ID == 0 || !who.CanWrite || who.ID == pull.AuthorID || pull.State != model.PRStateOpen {
		return nil
	}
	warn := func(err error) {
		slog.Warn("pull since review: failed", "owner", owner, "repo", repoName, "pull_number", pull.Number, "error", err)
	}
	commit, at, reviewed, err := h.Services.PullReview.LastReviewed(ctx, pull.ID, who.ID)
	if err != nil {
		warn(err)
	}
	if !reviewed {
		return nil
	}
	since := &view.SinceReview{Reviewed: commit, ReviewedAt: at}
	if files == nil {
		return since
	}
	if since.Changes, since.Known, err = h.Services.Code.ChangedSince(ctx, owner, repoName, commit, pull.BaseBranch, pull.HeadSHA, files); err != nil {
		warn(err)
	}
	return since
}

func statusStates(statuses []model.CommitStatus) []string {
	out := make([]string, len(statuses))
	for i, s := range statuses {
		out[i] = string(s.State)
	}
	return out
}

func checkCounts(statuses []model.CommitStatus) (total, passed int) {
	for _, s := range statuses {
		if s.State == model.CommitStatusSuccess {
			passed++
		}
	}
	return len(statuses), passed
}

func fileKind(f service.FileDiff) string {
	switch {
	case f.Since != nil && f.Since.Dropped:
		return "dropped"
	case f.IsNew:
		return "added"
	case f.IsDelete:
		return "deleted"
	case f.OldPath != f.NewPath:
		return "renamed"
	}
	return "modified"
}

func viewStateName(s service.FileViewState) string {
	switch s {
	case service.FileViewed:
		return "viewed"
	case service.FileChanged:
		return "changed"
	}
	return ""
}
