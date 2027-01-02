package handler

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

// The Conversation tab renders the box from these inputs and every tab derives its blocker strip from them, so the two
// can't disagree. st is pull's Stack, or nil.
func (h *Handler) loadMergeInputs(ctx context.Context, refs service.RefView, repo *model.Repository, owner, repoName string, pull *model.PullRequest, st *model.Stack, canWrite, canManage bool) components.MergeabilityBoxData {
	if st == nil {
		return h.memberMergeInputs(ctx, refs, repo, owner, repoName, pull, nil, false, canWrite, canManage)
	}
	repoPath := "/" + owner + "/" + repoName
	n := st.Index(pull.ID)
	stack := components.MergeStack{RepoPath: repoPath}
	baseConflicts, fastForward := false, true
	for i := range st.Members[:n] {
		m := &st.Members[i]
		below := h.memberMergeInputs(ctx, refs, repo, owner, repoName, m, st, baseConflicts, false, false)
		row := mergeStackRow(below, repoPath, m)
		if row.Blocker != nil && stack.BlockedBelow == 0 {
			stack.BlockedBelow = m.Number
		}
		stack.Rows = append(stack.Rows, row)
		baseConflicts = baseConflicts || below.HasConflicts && below.ConflictsWith == ""
		fastForward = fastForward && below.CanFastForward
	}
	box := h.memberMergeInputs(ctx, refs, repo, owner, repoName, pull, st, baseConflicts, canWrite, canManage)
	box.CanFastForward = box.CanFastForward && fastForward
	stack.Behind = box.Stack.Behind
	stack.Rows = append(stack.Rows, mergeStackRow(box, repoPath, pull))
	for _, m := range st.Members[n+1:] {
		stack.Above = append(stack.Above, m.Number)
	}
	box.Stack = stack
	return box
}

func mergeStackRow(box components.MergeabilityBoxData, repoPath string, pull *model.PullRequest) components.MergeStackRow {
	row := components.MergeStackRow{Number: pull.Number, Title: pull.Title}
	url := fmt.Sprintf("%s/pulls/%d", repoPath, pull.Number)
	switch blockers := components.MergeBlockers(box, url); {
	case len(blockers) > 0:
		row.Blocker = &blockers[0]
	case box.Unavailable:
		row.Blocker = &components.Blocker{Label: "Merge status unavailable", Href: url}
	case box.UpToDate:
		row.Blocker = &components.Blocker{Label: "Nothing to merge", Href: url}
	}
	var notes []string
	if box.RequiredReviews > 0 {
		notes = append(notes, components.Count(box.ApprovedReviews, "approval", "approvals"))
	}
	if box.RequiredChecks > 0 {
		notes = append(notes, fmt.Sprintf("%d/%d checks", box.PassingChecks, box.RequiredChecks))
	}
	row.Note = strings.Join(notes, " · ")
	return row
}

// pullStack is the Stack pull is in, as the viewer of refs knows it, or nil. A lookup that fails renders the page as if there were none.
func (h *Handler) pullStack(ctx context.Context, refs service.RefView, pull *model.PullRequest) *model.Stack {
	if pull.StackID == nil {
		return nil
	}
	st, err := h.Services.Stack.ForPull(ctx, pull.RepoID, pull.Number)
	if err != nil || st.Index(pull.ID) < 0 {
		slog.Warn("pull stack lookup failed; rendering without it", "pull_id", pull.ID, "error", err)
		return nil
	}
	if st = service.SeenStack(st, refs); st == nil || st.Index(pull.ID) < 0 {
		return nil
	}
	return st
}

func stackChain(owner, repoName string, st *model.Stack, pull *model.PullRequest, tab string) *components.StackChain {
	if st == nil {
		return nil
	}
	c := &components.StackChain{RepoPath: "/" + owner + "/" + repoName, Base: st.Members[0].BaseBranch, Current: pull.Number, Tab: tab}
	for _, m := range st.Members {
		c.Members = append(c.Members, components.StackChainMember{Number: m.Number, Title: m.Title, Draft: m.IsDraft})
	}
	return c
}

func (h *Handler) stackPlaces(ctx context.Context, ids []int64, viewer *int64) map[int64]components.StackPlace {
	places, err := h.Services.Stack.Places(ctx, ids, viewer)
	if err != nil {
		slog.Warn("stack places lookup failed; the list won't mark stacked pull requests", "error", err)
	}
	out := make(map[int64]components.StackPlace, len(places))
	for id, p := range places {
		out[id] = components.StackPlace{Position: p.Position, Numbers: p.Numbers}
	}
	return out
}

// ownBase is where the changes of st's member pull start: its base branch, or for one stacked on another the commit
// its own commits follow.
func (h *Handler) ownBase(ctx context.Context, refs service.RefView, st *model.Stack, pull *model.PullRequest) (string, error) {
	if st == nil || st.Index(pull.ID) == 0 {
		return pull.BaseBranch, nil
	}
	parent := st.Members[st.Index(pull.ID)-1]
	from, err := h.Services.Code.StackBoundary(ctx, refs, pull.StackBaseSHA, parent.HeadBranch, pull.HeadBranch)
	return from.String(), err
}

// addParentInputs fills in what the box of a pull request stacked on parent takes from the two branches, and returns
// where its own changes start.
func (h *Handler) addParentInputs(ctx context.Context, refs service.RefView, box *components.MergeabilityBoxData, owner, repoName string, st *model.Stack, pull, parent *model.PullRequest) (string, error) {
	mg, err := h.Services.Code.Mergeability(ctx, refs, parent.HeadBranch, pull.HeadBranch)
	if err != nil {
		return "", err
	}
	from, err := h.ownBase(ctx, refs, st, pull)
	if err != nil {
		return "", err
	}
	kept, err := h.Services.Code.Contains(ctx, refs, parent.HeadBranch, from)
	if err != nil {
		return "", err
	}
	box.Ahead, box.Behind = mg.Ahead, mg.Behind
	if mg.Behind > 0 || !kept {
		commits, err := h.Services.Code.PullCommitsUnverified(ctx, refs, from, pull.HeadBranch)
		if err != nil {
			return "", err
		}
		box.Stack.Behind = &components.StackBehind{
			Parent: parent.Number, ParentBranch: parent.HeadBranch,
			NewCommits: mg.Behind, OwnCommits: len(commits), Rewritten: !kept,
		}
	}
	if mg.HasConflicts && !box.HasConflicts {
		box.HasConflicts, box.ConflictPaths, box.ConflictsWith = true, mg.ConflictPaths, parent.HeadBranch
	}
	return from, nil
}

// memberMergeInputs is loadMergeInputs for one pull request, as the merge of its Stack st, or nil, checks it: under the
// rules of the branch the Stack lands on. baseConflicts means one below it already conflicts with that branch, so a
// conflict with it isn't this one's own.
func (h *Handler) memberMergeInputs(ctx context.Context, refs service.RefView, repo *model.Repository, owner, repoName string, pull *model.PullRequest, st *model.Stack, baseConflicts, canWrite, canManage bool) components.MergeabilityBoxData {
	warn := func(msg string, err error) {
		slog.Warn("merge inputs: "+msg, "owner", owner, "repo", repoName, "pull_number", pull.Number, "error", err)
	}
	position := 0
	landing := *pull
	if st != nil {
		position = st.Index(pull.ID)
		landing.BaseBranch = st.Members[0].BaseBranch
	}
	box := components.MergeabilityBoxData{
		PatchURL:   fmt.Sprintf("/api/v1/repos/%s/%s/pulls/%d", owner, repoName, pull.Number),
		BaseBranch: landing.BaseBranch,
		HeadBranch: pull.HeadBranch,
		HeadLabel:  view.PullHeadLabel(pull),
		ChecksURL:  fmt.Sprintf("/%s/%s/pulls/%d/checks", owner, repoName, pull.Number),
		FilesURL:   fmt.Sprintf("/%s/%s/pulls/%d/files", owner, repoName, pull.Number),
		CanWrite:   canWrite,
		CanManage:  canManage,
		Draft:      pull.IsDraft,

		AutoMergeEnabled:  pull.AutoMergeEnabled,
		AutoMergeStrategy: pull.AutoMergeStrategy,

		NeedsRestack:  pull.NeedsRestack,
		RestackReason: pull.RestackReason,
		RestackOnto:   pull.BaseBranch,
		CanRestack:    canWrite && !repo.ContentReadOnly(),
	}

	canMerge, _, _ := h.Services.PullReview.CanMerge(ctx, pull.ID)
	box.ChangesRequested = !canMerge
	if box.ChangesRequested {
		blockers, err := h.Services.PullReview.ChangesRequestedBy(ctx, pull.ID)
		if err != nil {
			warn("listing requests for changes failed; the merge box won't name them", err)
		}
		for _, b := range blockers {
			box.Blockers = append(box.Blockers, components.BlockingReview{ID: b.ID, Reviewer: b.AuthorName})
		}
	}

	mg, err := h.Services.Code.Mergeability(ctx, refs, landing.BaseBranch, pull.HeadRef())
	if err == nil {
		box.Ahead = mg.Ahead
		box.Behind = mg.Behind
		if !baseConflicts {
			box.HasConflicts = mg.HasConflicts
			box.ConflictPaths = mg.ConflictPaths
		}
		if position > 0 {
			landing.OwnBase, err = h.addParentInputs(ctx, refs, &box, owner, repoName, st, pull, &st.Members[position-1])
		}
	}
	if err != nil {
		warn("mergeability failed; rendering as unavailable", err)
		box.Unavailable, box.TooLarge = true, errors.Is(err, service.ErrTreeTooLarge)
	} else {
		box.UpToDate = !box.HasConflicts && box.Ahead == 0
		box.Mergeable = !box.HasConflicts && box.Ahead > 0
		box.CanFastForward = box.Mergeable && mg.Behind == 0 && box.Behind == 0
		box.CanThreeWayMerge = box.Mergeable
		box.CanSquash = box.Mergeable
		box.CanRebase = box.Mergeable
	}
	if position == 0 && !pull.NeedsRestack {
		h.resolveConflictsOffer(ctx, refs, &box, repo, owner, repoName, pull, canWrite, warn)
	}
	var forkRefusal error
	if pull.CrossRepo && canWrite {
		forkRefusal = h.forkHeadRefusal(ctx, repo, pull, ctxUserID(ctx))
	}
	box.CanUpdateBranch = position == 0 && !pull.NeedsRestack && canWrite && !repo.ContentReadOnly() && !pull.IsDraft && !box.Unavailable &&
		!box.HasConflicts && box.Ahead > 0 && box.Behind > 0 && forkRefusal == nil
	box.UpdateFromFork = pull.CrossRepo && (!canWrite || forkRefusal != nil) && !box.Unavailable && box.Behind > 0
	if repo.ContentReadOnly() {
		box.CanFastForward, box.CanThreeWayMerge, box.CanSquash, box.CanRebase = false, false, false, false
	}
	if rule, err := h.Services.BranchProtection.QueueRule(ctx, repo.ID, landing.BaseBranch); err != nil {
		warn("merge queue rule failed; offering a direct merge", err)
	} else if rule != nil {
		box.Queue = &components.MergeQueueBox{URL: components.MergeQueueURL("/"+owner+"/"+repoName, landing.BaseBranch)}
		box.CanFastForward = false
	}
	if settings, err := h.Services.Repo.PullSettings(ctx, repo.ID); err != nil {
		warn("pull settings failed; offering every merge method", err)
	} else {
		fits := box.CanFastForward || box.CanThreeWayMerge || box.CanSquash || box.CanRebase
		box.CanFastForward = box.CanFastForward && settings.AllowFastForward
		box.CanThreeWayMerge = box.CanThreeWayMerge && settings.AllowMergeCommit
		box.CanSquash = box.CanSquash && settings.AllowSquashMerge
		box.CanRebase = box.CanRebase && settings.AllowRebaseMerge
		box.NoMethodFits = fits && !box.CanFastForward && !box.CanThreeWayMerge && !box.CanSquash && !box.CanRebase
	}

	if required, passing, failing, err := h.Services.CommitStatus.RequiredCheckCounts(ctx, pull.ID, landing.BaseBranch); err != nil {
		warn("commit status counts failed; hiding checks signal", err)
	} else {
		box.RequiredChecks, box.PassingChecks, box.FailingChecks = required, passing, failing
	}
	if required, approved, stale, err := h.Services.PullReview.Counts(ctx, pull.ID, landing.BaseBranch); err != nil {
		warn("review counts failed; hiding reviews signal", err)
	} else {
		box.RequiredReviews, box.ApprovedReviews, box.StaleApprovals = required, approved, stale
	}
	box.RuleBlocks = append(h.ruleBlocks(ctx, refs, repo, &landing, box, warn), h.pushRuleBlocks(ctx, refs, repo, &landing, box, warn)...)
	if pull.State == model.PRStateOpen {
		if n, err := h.Services.PullLineComment.CountUnresolved(ctx, pull.ID); err != nil {
			warn("unresolved thread count failed; the merge box won't note them", err)
		} else {
			box.UnresolvedThreads = n
			if n > 0 {
				if id, err := h.Services.PullLineComment.FirstUnresolvedThread(ctx, pull.ID); err != nil {
					warn("first unresolved thread lookup failed; the note links to the Files tab", err)
				} else {
					box.FirstUnresolvedThreadID = id
				}
			}
		}
	}
	return box
}

// shownHeads returns the head commits of pull and of those below it in st, lowest first. Read them before anything else of
// the page, so that a push meanwhile can't put a commit under the merge button that the rest of the page doesn't show.
func (h *Handler) shownHeads(ctx context.Context, refs service.RefView, pull *model.PullRequest, st *model.Stack) []string {
	pulls := []model.PullRequest{*pull}
	if st != nil {
		pulls = st.Members[:st.Index(pull.ID)+1]
	}
	out := make([]string, len(pulls))
	for i := range pulls {
		head, _, err := h.Services.Code.ResolveRef(ctx, refs, pulls[i].HeadRef())
		if err != nil {
			slog.Warn("merge box: the head lookup failed; a merge from the page will be refused", "pull_id", pulls[i].ID, "error", err)
			continue
		}
		out[i] = head.Hash.String()
	}
	return out
}

// mergeBox is the Conversation tab's merge box: the merge inputs and what only the box itself shows.
func (h *Handler) mergeBox(ctx context.Context, refs service.RefView, repo *model.Repository, pull *model.PullRequest, st *model.Stack, heads []string, headStatuses []model.CommitStatus, userID int64, canWrite, canManage bool) components.MergeabilityBoxData {
	owner, repoName := repo.OwnerName, repo.Name
	warn := func(msg string, err error) {
		slog.Warn("merge box: "+msg, "owner", owner, "repo", repoName, "pull_number", pull.Number, "error", err)
	}
	box := h.loadMergeInputs(ctx, refs, repo, owner, repoName, pull, st, canWrite, canManage)
	box.HeadSHA, box.StackHeadSHAs = heads[len(heads)-1], heads[:len(heads)-1]
	if pull.NeedsRestack {
		retry, err := h.Services.Stack.RetryRestack(ctx, repo, pull)
		if err != nil {
			warn("trying the restack failed; offering it anyway", err)
		}
		box.RestackFrom, box.RestackHead, box.RestackWouldFail = retry.From, retry.Head, retry.Fails
		if retry.Fails && canWrite {
			h.resolveRestackOffer(ctx, &box, repo, pull, userID, warn)
		}
	}
	box.NoChecks = len(headStatuses) == 0 && box.RequiredChecks == 0
	if required, err := h.Services.CommitStatus.RequiredContexts(ctx, repo.ID, box.BaseBranch); err != nil {
		warn("required checks lookup failed; it won't state the other checks", err)
	} else {
		box.OtherChecks = otherChecks(headStatuses, required)
		box.HeldChecks = heldChecks(headStatuses, required)
	}
	if pull.AutoMergeEnabled && pull.AutoMergeBy != nil {
		if armer, err := h.Services.User.GetByID(ctx, *pull.AutoMergeBy); err == nil {
			box.AutoMergeByName = armer.Username
		}
	}
	if box.Queue != nil && pull.State == model.PRStateOpen {
		h.fillQueue(ctx, refs, &box, repo, pull, st, warn)
	}
	if pull.CrossRepo {
		box.ForkHead = h.Services.Code.RefHash(ctx, refs, service.PullHeadRef(pull.Number))
	}
	if canWrite && pull.State == model.PRStateOpen {
		var commits []service.CommitSummary
		from, err := h.ownBase(ctx, refs, st, pull)
		if err == nil {
			commits, err = h.Services.Code.PullCommitsUnverified(ctx, refs, from, pull.HeadRef())
		}
		if err != nil {
			warn("commit list failed; the squash message won't list them", err)
		}
		box.SquashMessage = service.DefaultSquashMessage(pull.Title, pull.Number, commits)
		// A lookup that fails asks nothing: the merge itself checks again and refuses.
		showsTo, err := h.Services.Merge.ShowsTo(ctx, repo, pull.Number, &userID)
		if err != nil {
			warn("looking for private commits failed; the merge will ask", err)
		}
		if showsTo != nil {
			box.Publish = h.mergePublish(ctx, refs, pull, box.BaseBranch, *showsTo, warn)
			agreed := pull.AutoMergePublishTo
			box.AutoMergeUnconfirmed = pull.AutoMergeEnabled && (agreed == nil || *agreed != *showsTo)
		}
	}
	return box
}

// mergePublish is what a merge that shows private commits to audience asks somebody to agree to.
func (h *Handler) mergePublish(ctx context.Context, refs service.RefView, pull *model.PullRequest, base string, audience int64, warn func(string, error)) *components.MergePublish {
	out := &components.MergePublish{ToList: audience != 0}
	commits, err := h.Services.Code.PullCommitsUnverified(ctx, refs, base, pull.HeadRef())
	if err != nil {
		warn("commit list failed; the merge dialog won't list them", err)
	}
	const most = 10
	for _, c := range commits[:min(len(commits), most)] {
		subject, _, _ := strings.Cut(strings.TrimSpace(c.Message), "\n")
		out.Commits = append(out.Commits, components.PublishedCommit{Hash: c.Hash, Subject: subject})
	}
	out.More = len(commits) - len(out.Commits)
	return out
}

func (h *Handler) headStatuses(ctx context.Context, refs service.RefView, pull *model.PullRequest) []model.CommitStatus {
	head, _, err := h.Services.Code.ResolveRef(ctx, refs, pull.HeadRef())
	if err != nil {
		return nil
	}
	statuses, _ := h.Services.CommitStatus.List(ctx, refs, head.Hash.String())
	return statuses
}

func otherChecks(statuses []model.CommitStatus, required []string) components.CheckTally {
	var t components.CheckTally
	for _, s := range statuses {
		if slices.Contains(required, s.Context) {
			continue
		}
		t.Total++
		switch s.State {
		case model.CommitStatusSuccess:
			t.Passed++
		case model.CommitStatusFailure, model.CommitStatusError:
			t.Failed++
		}
	}
	return t
}

func heldChecks(statuses []model.CommitStatus, required []string) []components.HeldCheck {
	var failing, waiting []components.HeldCheck
	for _, name := range required {
		c := components.HeldCheck{Name: name}
		if i := slices.IndexFunc(statuses, func(s model.CommitStatus) bool { return s.Context == name }); i >= 0 {
			s := statuses[i]
			c.State, c.Description, c.URL = string(s.State), s.Description, s.TargetURL
		}
		switch model.CommitStatusState(c.State) {
		case model.CommitStatusSuccess:
		case model.CommitStatusFailure, model.CommitStatusError:
			failing = append(failing, c)
		default:
			waiting = append(waiting, c)
		}
	}
	return append(failing, waiting...)
}

// A lookup that fails shows no rule: the merge itself checks again and refuses.
func (h *Handler) ruleBlocks(ctx context.Context, refs service.RefView, repo *model.Repository, pull *model.PullRequest, box components.MergeabilityBoxData, warn func(string, error)) []components.RuleBlock {
	if pull.State != model.PRStateOpen || box.Unavailable {
		return nil
	}
	var headSHA string
	if head, _, err := h.Services.Code.ResolveRef(ctx, refs, pull.HeadRef()); err == nil {
		headSHA = head.Hash.String()
	}
	strategy := "merge"
	if pull.AutoMergeEnabled {
		strategy = pull.AutoMergeStrategy
	} else if box.CanFastForward {
		strategy = "ff"
	}
	blocks, err := h.Services.BranchProtection.MergeBlocks(ctx, repo.ID, pull, headSHA, strategy, ctxUserID(ctx))
	if err != nil {
		warn("branch protection rules failed; the merge box won't name them", err)
		return nil
	}
	repoPath := "/" + repo.OwnerName + "/" + repo.Name
	out := make([]components.RuleBlock, len(blocks))
	for i, b := range blocks {
		out[i] = components.RuleBlock{Kind: components.BlockerKind(b.Kind), Label: b.Label, LinkText: b.UnverifiedText}
		switch n := len(b.Unverified); {
		case n == 1:
			out[i].Href, out[i].LinksHash = repoPath+"/commit/"+b.Unverified[0], true
		case n > 1:
			out[i].Href = fmt.Sprintf("%s/pulls/%d/commits", repoPath, pull.Number)
		}
	}
	return out
}

// pushRuleBlocks is why the push rules would refuse the merge by every method on offer. Armed auto-merge is judged as its
// own method.
func (h *Handler) pushRuleBlocks(ctx context.Context, refs service.RefView, repo *model.Repository, pull *model.PullRequest, box components.MergeabilityBoxData, warn func(string, error)) []components.RuleBlock {
	if pull.State != model.PRStateOpen || box.Unavailable {
		return nil
	}
	m, userID := service.Merge{Pull: pull}, ctxUserID(ctx)
	var strategies []string
	switch {
	case pull.AutoMergeEnabled && pull.AutoMergeBy != nil:
		m.Auto, strategies = true, []string{pull.AutoMergeStrategy}
		if pull.AutoMergeStrategy == "squash" && h.messagePattern(ctx, repo) != "" {
			commits, err := h.Services.Code.PullCommitsUnverified(ctx, refs, cmp.Or(pull.OwnBase, pull.BaseBranch), pull.HeadRef())
			if err != nil {
				warn("commit list failed; the merge box won't judge the squash message", err)
			} else {
				m.Message = service.DefaultSquashMessage(pull.Title, pull.Number, commits)
			}
		}
	case pull.CrossRepo:
		for strategy, offered := range map[string]bool{
			"ff": box.CanFastForward, "merge": box.CanThreeWayMerge, "squash": box.CanSquash, "rebase": box.CanRebase,
		} {
			if offered {
				strategies = append(strategies, strategy)
			}
		}
		// A squash is judged last: the other methods name the commit at fault.
		slices.Sort(strategies)
	}
	if len(strategies) == 0 {
		return nil
	}
	head, _, err := h.Services.Code.ResolveRef(ctx, refs, pull.HeadRef())
	if err != nil {
		return nil
	}
	m.Head = head.Hash
	refusal, err := h.Services.PushRule.MergeRefusal(ctx, repo, userID, m, strategies)
	if err != nil {
		warn("push rules failed; the merge box won't name them", err)
	}
	if refusal == nil {
		return nil
	}
	return []components.RuleBlock{{Kind: components.BlockerPushRules, Label: refusal.Error()}}
}

func blockerStrip(box components.MergeabilityBoxData, owner, repoName string, pull *model.PullRequest) []components.Blocker {
	if pull.State != model.PRStateOpen {
		return nil
	}
	return components.MergeBlockers(box, fmt.Sprintf("/%s/%s/pulls/%d", owner, repoName, pull.Number))
}

func (h *Handler) pullBlockers(ctx context.Context, refs service.RefView, repo *model.Repository, owner, repoName string, pull *model.PullRequest, st *model.Stack, canWrite, canManage bool) []components.Blocker {
	if pull.State != model.PRStateOpen {
		return nil
	}
	return blockerStrip(h.loadMergeInputs(ctx, refs, repo, owner, repoName, pull, st, canWrite, canManage), owner, repoName, pull)
}

// Says why not when the browser can't resolve the restack, unless the box already gives that as the reason.
func (h *Handler) resolveRestackOffer(ctx context.Context, box *components.MergeabilityBoxData, repo *model.Repository, pull *model.PullRequest, userID int64, warn func(string, error)) {
	preview, err := h.Services.Stack.PreviewResolve(ctx, repo, userID, pull, nil)
	var refused *service.RestackRefusedError
	switch {
	case errors.As(err, &refused):
		if refused.Reason != pull.RestackReason {
			box.ResolveNote = "This conflict can't be resolved here: " + refused.Reason + "."
		}
	case errors.Is(err, service.ErrNoRestackNeeded), errors.Is(err, service.ErrNothingLeft):
	case err != nil:
		warn("reading the restack's conflicts failed; the merge box won't offer the resolver", err)
	case preview.Conflicts.Unresolvable.Cause != "":
		box.ResolveNote = unresolvableNote(preview.Conflicts.Unresolvable)
	default:
		box.CanResolveConflicts = true
		box.ResolveURL = fmt.Sprintf("/%s/%s/pulls/%d/resolve-conflicts", repo.OwnerName, repo.Name, pull.Number)
	}
}

func unresolvableNote(u service.Unresolvable) string {
	note := "These conflicts can't be resolved here: " + u.Cause
	if u.Path != "" {
		note += " (" + u.Path + ")"
	}
	return note + "."
}

// forkResolveNote is for a refusal of forkHeadRefusal.
func forkResolveNote(refusal error, pull *model.PullRequest) string {
	switch {
	case errors.Is(refusal, service.ErrBaseCommitsPrivateBranch), errors.Is(refusal, service.ErrBaseCommitsPrivate):
		return "These conflicts can't be resolved here: " + refusal.Error() + "."
	case !errors.Is(refusal, service.ErrNoHeadGrant):
		slog.Error("merge box: fork head", "pull_id", pull.ID, "error", refusal)
		return "These conflicts can't be resolved here right now. Reload the page to try again."
	case pull.AllowMaintainerEdits != nil && *pull.AllowMaintainerEdits:
		return "The head branch is in a fork that you can't push to now, so the conflicts can't be resolved here."
	}
	return "The head branch is in a fork that doesn't allow edits by maintainers, so the conflicts can't be resolved here."
}

// Reads the conflicts only when a writer could use them, so the other tabs' blocker strips cost nothing extra.
func (h *Handler) resolveConflictsOffer(ctx context.Context, refs service.RefView, box *components.MergeabilityBoxData, repo *model.Repository, owner, repoName string, pull *model.PullRequest, canWrite bool, warn func(string, error)) {
	if !box.HasConflicts || box.Unavailable || !canWrite || pull.State != model.PRStateOpen || repo.ContentReadOnly() {
		return
	}
	if pull.CrossRepo {
		if refusal := h.forkHeadRefusal(ctx, repo, pull, ctxUserID(ctx)); refusal != nil {
			box.ResolveNote = forkResolveNote(refusal, pull)
			return
		}
	}
	conflicts, err := h.Services.Code.PullConflicts(ctx, refs, pull.BaseBranch, pull.HeadRef())
	if err != nil {
		warn("reading the conflicts failed; the merge box won't offer the resolver", err)
		return
	}
	if u := conflicts.Unresolvable; u.Cause != "" {
		box.ResolveNote = unresolvableNote(u)
		return
	}
	if len(conflicts.Files) > 0 {
		box.CanResolveConflicts = true
		box.ResolveURL = fmt.Sprintf("/%s/%s/pulls/%d/resolve-conflicts", owner, repoName, pull.Number)
	}
}
