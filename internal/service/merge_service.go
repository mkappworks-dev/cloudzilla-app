package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// MergeRefusal says why a merge may not happen, in words for the person who asked for it.
type MergeRefusal struct {
	Kind MergeRefusalKind
	Msg  string
}

func (e *MergeRefusal) Error() string { return e.Msg }

type MergeRefusalKind int

const (
	MergeBlocked MergeRefusalKind = iota
	// MergeRaced is for a merge that the person can try again.
	MergeRaced
	MergeNoPull
	MergeNeedsQueue
)

const (
	MergeRacedMessage  = "branch was updated while saving; reload and try again"
	StackedBaseMessage = "a stacked pull request is based on this branch"
)

// SeenHeads are the commits that whoever merges has looked at. An empty Head and a nil Below name none.
type SeenHeads struct {
	Head string
	// Below are the heads of those below it in its Stack, lowest first.
	Below []string
}

// refusal compares them with what would merge, lowest first.
func (h SeenHeads) refusal(members []stackMember) error {
	top := len(members) - 1
	if h.Below != nil && len(h.Below) != top {
		return &MergeRefusal{MergeRaced, "the pull requests that would merge aren't the ones you looked at: reload the page and look at them first"}
	}
	for i, sha := range h.Below {
		if members[i].head.String() != sha {
			return &MergeRefusal{MergeRaced, belowMovedMessage(&members[i].pr)}
		}
	}
	if h.Head != "" && members[top].head.String() != h.Head {
		return &MergeRefusal{MergeRaced, ErrHeadMoved.Error()}
	}
	return nil
}

var autoMergeAuthor = GitAuthor{Name: "auto-merge", Email: "auto-merge@localhost"}

// MergeService merges pull requests. It needs so many of the other services that it takes them all.
type MergeService struct {
	svc *Services
}

func NewMergeService(svc *Services) *MergeService { return &MergeService{svc: svc} }

// Does everything a merge entails, so no merge path can skip a step. author, when nil, is actor's commit identity.
func (s *MergeService) Pull(ctx context.Context, repo *model.Repository, pr *model.PullRequest, strategy, message string, seen SeenHeads, publish PublishConsent, actor CloseActor, author *GitAuthor) (*model.PullRequest, error) {
	owner, repoName := repo.OwnerName, repo.Name
	if sees, err := s.svc.Pull.VisibleTo(ctx, pr, &actor.UserID); err != nil {
		return nil, err
	} else if !sees {
		return nil, &MergeRefusal{MergeNoPull, "pull request not found"}
	}
	if pr.State != model.PRStateOpen {
		return nil, &MergeRefusal{MergeBlocked, "only an open pull request can be merged"}
	}
	if pr.StackID != nil {
		return s.mergeStack(ctx, repo, pr, publish, mergeAsk{
			strategy: strategy, message: message, seen: seen, actor: actor, auto: author != nil,
			by: MergeBy{UserID: actor.UserID, Strategy: strategy, Auto: author != nil},
		})
	}
	auto := author != nil
	if pr.NeedsRestack {
		return nil, &MergeRefusal{MergeBlocked, needsRestackMessage(pr)}
	}
	if pr.IsDraft {
		return nil, &MergeRefusal{MergeBlocked, "cannot merge a draft pull request"}
	}
	settings, err := s.svc.Repo.PullSettings(ctx, repo.ID)
	if err != nil {
		return nil, fmt.Errorf("load pull settings: %w", err)
	}
	if !settings.AllowsStrategy(strategy) {
		return nil, &MergeRefusal{MergeBlocked, "this repository does not allow " + StrategyDescription(strategy)}
	}
	if ok, reason, _ := s.svc.PullReview.CanMerge(ctx, pr.ID); !ok {
		return nil, &MergeRefusal{MergeBlocked, "merge blocked: " + reason}
	}
	var headHash plumbing.Hash
	var headSHA string
	if headCommit, _, err := s.svc.Code.ResolveRef(ctx, FullView(repo), pr.HeadRef()); err == nil {
		headHash = headCommit.Hash
		headSHA = headHash.String()
	}
	if auto && pr.CrossRepo && headSHA != pr.AutoMergeHeadSHA {
		return nil, &MergeRefusal{MergeRaced, ErrHeadMoved.Error()}
	}
	if headHash.IsZero() {
		return nil, &MergeRefusal{MergeBlocked, "merge blocked: the head branch can't be read"}
	}
	if err := seen.refusal([]stackMember{{pr: *pr, head: headHash}}); err != nil {
		return nil, err
	}
	// Both below write an administrator's bypass to the audit log, so they come after the head is known to be the right one.
	if err := s.checkDirect(ctx, repo, pr.BaseBranch, actor, auto); err != nil {
		return nil, err
	}
	if err := s.svc.BranchProtection.CheckMerge(ctx, repo.ID, pr, headSHA, MergeBy{UserID: actor.UserID, Strategy: strategy, Auto: auto}); err != nil {
		return nil, &MergeRefusal{MergeBlocked, "merge blocked: " + err.Error()}
	}
	if author == nil {
		a, err := s.svc.User.CommitAuthor(ctx, actor.UserID)
		if err != nil {
			return nil, fmt.Errorf("load commit author: %w", err)
		}
		author = &a
	}
	var commitRefs []ClosingRef
	if pr.BaseBranch == repo.DefaultBranch {
		refs, err := s.svc.Code.ClosingRefsInMerge(ctx, FullView(repo), pr.BaseBranch, headHash)
		if err != nil {
			slog.Warn("merge pull: reading closing references failed; commit messages won't close issues",
				"owner", owner, "repo", repoName, "pull_number", pr.Number, "error", err)
		}
		commitRefs = refs
	}

	var baseSHA string
	if baseCommit, _, err := s.svc.Code.ResolveRef(ctx, FullView(repo), pr.BaseBranch); err == nil {
		baseSHA = baseCommit.Hash.String()
	}

	// Counted before the merge: afterwards a fast-forward or merge commit leaves nothing between base and head.
	mergedCommits := ""
	commits, err := s.svc.Code.PullCommitsUnverified(ctx, FullView(repo), pr.BaseBranch, pr.HeadRef())
	if err == nil {
		mergedCommits = strconv.Itoa(len(commits))
	}
	if (strategy == "merge" || strategy == "squash") && pr.BaseBranch == repo.DefaultBranch {
		for _, ref := range ParseClosingRefs(message) {
			if !slices.Contains(commitRefs, ref) {
				commitRefs = append(commitRefs, ref)
			}
		}
	}

	switch {
	case message != "":
	case strategy == "squash":
		message = DefaultSquashMessage(pr.Title, pr.Number, commits)
	case strategy == "merge" && pr.CrossRepo:
		// The service would name the head ref, which is internal; the fork's branch is what a reader knows.
		message = DefaultMergeMessage(pr.HeadRepo+":"+pr.HeadBranch, pr.BaseBranch)
	}

	if err := s.mergeRuleRefusal(ctx, repo, actor.UserID, Merge{Pull: pr, Head: headHash, Strategy: strategy, Message: message, Auto: auto}); err != nil {
		return nil, err
	}

	lfsOIDs, err := s.mergedLFS(ctx, repo, pr, plumbing.NewHash(baseSHA), headHash)
	if err != nil {
		return nil, err
	}

	secrets, err := s.svc.PushScan.ForMerge(ctx, repo, actor.UserID, pr.BaseBranch, headHash)
	if err != nil {
		return nil, fmt.Errorf("scan for secrets: %w", err)
	}
	if err := mergeSecretRefusal(secrets.Check(ctx, Merge{Pull: pr, Head: headHash, Strategy: strategy})); err != nil {
		return nil, err
	}

	merging := FullView(repo).Merging(actor.UserID, publish)
	var mergedHash plumbing.Hash
	switch strategy {
	case "merge":
		mergedHash, err = s.svc.Code.ThreeWayMergePullRequest(ctx, merging, pr.BaseBranch, pr.HeadRef(), headHash, *author, message)
	case "squash":
		mergedHash, err = s.svc.Code.SquashMergePullRequest(ctx, merging, pr.BaseBranch, pr.HeadRef(), headHash, *author, message)
	case "rebase":
		mergedHash, err = s.svc.Code.RebaseMergePullRequest(ctx, merging, pr.BaseBranch, pr.HeadRef(), headHash)
	default:
		mergedHash, err = s.svc.Code.MergePullRequest(ctx, merging, pr.BaseBranch, pr.HeadRef(), headHash)
	}
	if errors.Is(err, errHeadLeft) {
		return nil, &MergeRefusal{MergeRaced, ErrHeadMoved.Error()}
	}
	if errors.Is(err, ErrRefMoved) {
		return nil, &MergeRefusal{MergeRaced, MergeRacedMessage}
	}
	if errors.Is(err, ErrPublishUnconfirmed) {
		return nil, &MergeRefusal{MergeRaced, err.Error()}
	}
	if err != nil {
		return nil, &MergeRefusal{MergeBlocked, err.Error()}
	}
	secrets.Landed(plumbing.NewHash(baseSHA), mergedHash)
	// Linked only now, so a refused merge leaves nothing of the fork's in the base.
	if err := s.svc.LFS.Link(context.WithoutCancel(ctx), repo.ID, lfsOIDs); err != nil {
		slog.Error("merge pull: linking lfs objects failed; the branch names objects the repository can't serve",
			"owner", owner, "repo", repoName, "pull_number", pr.Number, "error", err)
	}

	bg := context.WithoutCancel(ctx)
	merged, err := s.finishMerge(ctx, repo, actor, landing{
		number: pr.Number, base: baseSHA, head: headSHA, result: mergedHash.String(), commits: mergedCommits, refs: commitRefs,
	})
	if err != nil {
		return nil, err
	}
	s.runPushWorkflows(bg, repo, actor.UserID, pr.BaseBranch, plumbing.NewHash(baseSHA), mergedHash)
	if merged.Private() {
		s.svc.Push.DispatchPrivateMerge(bg, repo, actor.Username, pr.BaseBranch, plumbing.NewHash(baseSHA), mergedHash)
	}
	s.svc.PushMirror.OnRefsChangedAsync(repo.ID)
	if settings.DeleteBranchOnMerge && !pr.CrossRepo {
		if err := s.DeleteHead(bg, repo, pr, actor, headHash); err != nil {
			slog.Info("merge pull: head branch kept",
				"owner", owner, "repo", repoName, "pull_number", pr.Number, "branch", pr.HeadBranch, "reason", err)
		}
	}
	return merged, nil
}

func (s *MergeService) checkDirect(ctx context.Context, repo *model.Repository, base string, actor CloseActor, auto bool) error {
	by := actor.UserID
	if auto {
		by = 0
	}
	err := s.svc.BranchProtection.CheckDirectMerge(ctx, repo.ID, by, base)
	if errors.Is(err, ErrMergeQueue) {
		return &MergeRefusal{MergeNeedsQueue, "merge blocked: " + err.Error()}
	}
	return err
}

// landsOn is the branch that merging pr moves, which for a Stack member is the base of the Bottom.
func (s *MergeService) landsOn(ctx context.Context, pr *model.PullRequest) (string, error) {
	if pr.StackID == nil {
		return pr.BaseBranch, nil
	}
	st, err := s.svc.Stack.ForPull(ctx, pr.RepoID, pr.Number)
	if err != nil {
		return "", fmt.Errorf("load stack: %w", err)
	}
	return st.Members[0].BaseBranch, nil
}

// ShowsTo returns the invite list that the merge shows private commits to, 0 for everybody, or nil when it shows
// none. It asks for the pull request and those below it in its Stack, which merge with it.
func (s *MergeService) ShowsTo(ctx context.Context, repo *model.Repository, number int, viewer *int64) (*int64, error) {
	pr, err := s.svc.Pull.Get(ctx, repo.OwnerName, repo.Name, number, viewer)
	if err != nil {
		return nil, err
	}
	base, heads := pr.BaseBranch, []string{pr.HeadRef()}
	if pr.StackID != nil {
		st, err := s.svc.Stack.ForPull(ctx, repo.ID, pr.Number)
		if err != nil {
			return nil, err
		}
		base = st.Members[0].BaseBranch
		for _, m := range st.Members[:max(st.Index(pr.ID), 0)] {
			heads = append(heads, m.HeadBranch)
		}
	}
	to, err := s.svc.Code.MergeShowsTo(ctx, repo, base, heads)
	if errors.Is(err, ErrRefNotFound) {
		return nil, nil
	}
	return to, err
}

func (s *MergeService) mergeRuleRefusal(ctx context.Context, repo *model.Repository, userID int64, m Merge) error {
	err := s.svc.PushRule.CheckMerge(ctx, repo, userID, m)
	switch {
	case err == nil:
		return nil
	case IsRuleRefusal(err):
		return &MergeRefusal{MergeBlocked, "merge blocked: " + err.Error()}
	}
	return fmt.Errorf("check push rules: %w", err)
}

func mergeSecretRefusal(err error) error {
	var secret *SecretDetectedError
	if errors.As(err, &secret) {
		return &MergeRefusal{MergeBlocked, "merge blocked: " + err.Error()}
	}
	return err
}

func (s *MergeService) AutoRefusal(ctx context.Context, repo *model.Repository, userID int64, number int, strategy string) (refusal, err error) {
	pr, err := s.svc.Pull.Get(ctx, repo.OwnerName, repo.Name, number, &userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if rule, _, err := s.svc.MergeQueue.RuleFor(ctx, pr); err != nil {
		return nil, err
	} else if rule != nil {
		if strategy == "ff" {
			return errQueueFastForward, nil
		}
		if e, _, err := s.svc.MergeQueue.queue.EntryOf(ctx, pr.ID); err != nil {
			return nil, err
		} else if e != nil {
			return &MergeRefusal{MergeBlocked, store.ErrAlreadyQueued.Error()}, nil
		}
	}
	head, _, err := s.svc.Code.ResolveRef(ctx, FullView(repo), pr.HeadRef())
	if err != nil {
		return nil, nil
	}
	m := Merge{Pull: pr, Head: head.Hash, Strategy: strategy, Auto: true}
	if refusal, err := s.svc.PushRule.MergeRefusal(ctx, repo, 0, m, []string{strategy}); refusal != nil || err != nil {
		return refusal, err
	}
	secrets, err := s.svc.PushScan.ForMerge(ctx, repo, userID, pr.BaseBranch, head.Hash)
	if err != nil {
		return nil, err
	}
	err = secrets.Check(ctx, m)
	var secret *SecretDetectedError
	if errors.As(err, &secret) {
		return err, nil
	}
	return nil, err
}

// landing is a pull request whose commits a merge has put on the base branch: its own are base..head, and result is
// the base's commit after it.
type landing struct {
	number             int
	base, head, result string
	commits            string
	refs               []ClosingRef
}

// finishMerge does everything a merge entails for one pull request once the base branch holds its commits.
func (s *MergeService) finishMerge(ctx context.Context, repo *model.Repository, actor CloseActor, l landing) (*model.PullRequest, error) {
	owner, repoName := repo.OwnerName, repo.Name
	merged, err := s.svc.Pull.SetState(ctx, owner, repoName, l.number, model.PRStateMerged, actor.UserID)
	if err != nil {
		return nil, fmt.Errorf("set merged state: %w", err)
	}
	if l.base != "" && l.head != "" {
		if err := s.svc.Pull.RecordMergedRange(ctx, merged.ID, l.base, l.head); err != nil {
			slog.Warn("merge pull: recording the merged range failed; its commits and diff will be unavailable",
				"owner", owner, "repo", repoName, "pull_number", merged.Number, "error", err)
		}
	}
	if err := s.svc.Pull.RecordMergedCommit(ctx, merged.ID, l.result); err != nil {
		slog.Warn("merge pull: recording the merge commit failed; the state card won't link it",
			"owner", owner, "repo", repoName, "pull_number", merged.Number, "error", err)
	}
	s.svc.PullEvent.RecordBestEffort(ctx, merged, actor.UserID, actor.Username, model.PullEventMerged, l.commits)
	s.svc.Webhook.DispatchPullAsync(repo.ID, merged.ID, "pull_request", s.svc.Webhook.PullPayload("merged", *repo, *merged))
	bg := context.WithoutCancel(ctx)
	inRepo, pr := *repo, *merged
	concurrency.Go("notify.pr_merged", func() {
		s.svc.Notification.NotifyPRStateChange(bg, inRepo, pr, actor.UserID, actor.Username)
	})
	repoID := repo.ID
	s.svc.Event.RecordAsync(bg, actor.UserID, actor.Username, &repoID, repoName, owner, model.EventPRMerged, map[string]any{"number": merged.Number, "title": merged.Title})
	s.svc.IssueCloser.CloseForPull(bg, actor, repo, merged, l.refs)
	return merged, nil
}

func StrategyDescription(strategy string) string {
	switch strategy {
	case "merge":
		return "merge commits"
	case "squash":
		return "squash merges"
	case "rebase":
		return "rebase merges"
	default:
		return "fast-forward merges"
	}
}

// Runs before the merge moves the branch, and with LFS disabled too: the branch keeps the pointers, and the fork may be
// gone when LFS is back on.
func (s *MergeService) mergedLFS(ctx context.Context, repo *model.Repository, pr *model.PullRequest, base, head plumbing.Hash) ([]string, error) {
	if !pr.CrossRepo || pr.HeadRepoID == nil {
		return nil, nil
	}
	pointers, err := s.svc.Code.LFSPointers(ctx, FullView(repo), base, head)
	if err != nil {
		return nil, fmt.Errorf("find lfs pointers: %w", err)
	}
	oids, err := s.svc.LFS.MergeObjects(ctx, repo, *pr.HeadRepoID, pointers)
	if errors.Is(err, ErrQuotaReached) {
		return nil, &MergeRefusal{MergeBlocked, err.Error()}
	}
	return oids, err
}

// A merge moves the branch without a git push, so its `on: push` Runs are created here; the other AfterPush side effects
// stay out because the merge path already runs its own webhooks and events.
func (s *MergeService) runPushWorkflows(ctx context.Context, repo *model.Repository, userID int64, branch string, from, to plumbing.Hash) {
	cmd := &packp.Command{Name: plumbing.NewBranchReferenceName(branch), Old: from, New: to}
	concurrency.Go("workflow_run.on_merge", func() { s.svc.WorkflowRun.OnPush(ctx, repo, userID, []*packp.Command{cmd}) })
}

func (s *MergeService) tryAutoMerge(owner, repoName string, pullID int64) {
	ctx := context.Background()

	pr, err := s.svc.Pull.GetByID(ctx, pullID)
	if err != nil {
		return
	}
	if !pr.AutoMergeEnabled || pr.State != model.PRStateOpen || pr.IsDraft {
		return
	}
	repo, err := s.svc.Repo.Get(ctx, owner, repoName)
	if err != nil || CheckContentWritable(repo) != nil {
		return
	}

	follows := autoMergeFollows(pr)
	if pr.StackID != nil {
		st, err := s.svc.Stack.ForPull(ctx, repo.ID, pr.Number)
		if err != nil {
			slog.Error("auto-merge: load stack failed", "owner", owner, "repo", repoName, "pull_number", pr.Number, "error", err)
			return
		}
		follows = !slices.ContainsFunc(st.Members[:st.Index(pr.ID)+1], func(m model.PullRequest) bool { return !autoMergeFollows(&m) })
	}

	var user *model.User
	if pr.AutoMergeBy != nil {
		u, err := s.svc.User.GetByID(ctx, *pr.AutoMergeBy)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			slog.Error("auto-merge: load arming user failed", "owner", owner, "repo", repoName, "pull_number", pr.Number, "error", err)
			return
		}
		if err == nil && s.svc.Repo.CanWrite(ctx, repo, u.ID) {
			sees, err := s.svc.Pull.VisibleTo(ctx, pr, &u.ID)
			if err != nil {
				slog.Error("auto-merge: reading the invite list failed", "owner", owner, "repo", repoName, "pull_number", pr.Number, "error", err)
				return
			}
			if sees {
				user = u
			}
		}
	}
	if user == nil || !follows {
		if err := s.svc.Pull.DisableAutoMerge(ctx, owner, repoName, pr.Number, 0, ""); err != nil {
			slog.Warn("auto-merge: disarm failed", "owner", owner, "repo", repoName, "pull_number", pr.Number, "error", err)
		}
		return
	}

	if pr.CrossRepo {
		if head := s.svc.Code.RefHash(ctx, FullView(repo), PullHeadRef(pr.Number)); head != pr.AutoMergeHeadSHA {
			// Until the push that moved the ref is recorded, it isn't known whether auto-merge follows it.
			if head == pr.HeadSHA {
				s.svc.Pull.disarmOutrun(ctx, repo, pr.ID, 0)
			}
			return
		}
	}

	actor := CloseActor{UserID: user.ID, Username: user.Username}
	author, consent := autoMergeAuthor, s.svc.Pull.AutoMergeConsent(pr.ID)
	rule, _, err := s.svc.MergeQueue.RuleFor(ctx, pr)
	if err == nil && rule != nil && pr.AutoMergeStrategy == "ff" {
		// Armed before the branch had a queue, and refused at every try from now on.
		var off bool
		if off, err = s.svc.Pull.disarm(ctx, pr, actor.UserID, actor.Username); off {
			s.svc.Pull.notifyDisarmed(ctx, *repo, pr, actor.UserID, actor.Username)
		}
	} else if err == nil && rule != nil {
		_, err = s.svc.MergeQueue.Add(ctx, repo, pr, QueueAsk{Strategy: pr.AutoMergeStrategy, Actor: actor, Publish: consent, Auto: true, Seen: SeenHeads{Head: pr.AutoMergeHeadSHA}})
	} else if err == nil {
		_, err = s.Pull(ctx, repo, pr, pr.AutoMergeStrategy, "", SeenHeads{}, consent, actor, &author)
	}
	if err != nil {
		var refusal *MergeRefusal
		if !errors.As(err, &refusal) {
			slog.Error("auto-merge failed", "owner", owner, "repo", repoName, "pull_number", pr.Number, "error", err)
		}
	}
}
