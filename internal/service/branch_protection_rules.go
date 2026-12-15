package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var (
	// ErrUnknownAllowee is an allowlist entry that names no user, or no team of the repository's organization.
	ErrUnknownAllowee = errors.New("unknown user or team")
	errRulesUnwired   = errors.New("branch protection rules need WithRules")
)

// MergeBlockKind names a merge-box blocker that a protection rule adds.
type MergeBlockKind string

const (
	MergeBlockThreads    MergeBlockKind = "resolved_threads"
	MergeBlockSigned     MergeBlockKind = "signed_commits"
	MergeBlockCodeOwners MergeBlockKind = "code_owner_review"
	MergeBlockNotListed  MergeBlockKind = "merge_list"
)

// MergeBlock is one rule holding a merge back: Label is for the merge box, Err for the refusal.
type MergeBlock struct {
	Kind  MergeBlockKind
	Label string
	Err   error
}

type repoManagers interface {
	CanManage(ctx context.Context, repo *model.Repository, userID int64) bool
	WouldManage(ctx context.Context, repo *model.Repository, userID int64) bool
}

type ruleDeps struct {
	repos    *store.RepoStore
	users    *store.UserStore
	teams    *store.TeamStore
	threads  *store.PullReviewThreadStore
	code     *CodeService
	instance *InstanceSigner
	access   repoManagers
	audit    *AuditService
}

// WithRules gives the service what the rules beyond reviews and checks need: the pull request's threads, commits and
// CODEOWNERS, team membership for allowlists and owners, and who counts as a repository admin for the bypass.
func (s *BranchProtectionService) WithRules(
	repos *store.RepoStore, users *store.UserStore, teams *store.TeamStore, threads *store.PullReviewThreadStore,
	code *CodeService, instance *InstanceSigner, access repoManagers, audit *AuditService,
) *BranchProtectionService {
	s.rules = &ruleDeps{repos: repos, users: users, teams: teams, threads: threads, code: code, instance: instance, access: access, audit: audit}
	return s
}

// allowed reports whether userID may take the action kind restricts: always while the rule doesn't restrict it. A
// restriction whose list deletions emptied admits nobody.
func (s *BranchProtectionService) allowed(ctx context.Context, rule *model.BranchProtection, kind model.AllowanceKind, userID int64) (bool, error) {
	restricted := rule.RestrictPushes
	if kind == model.AllowanceMerge {
		restricted = rule.RestrictMerges
	}
	if !restricted {
		return true, nil
	}
	if userID == 0 {
		return false, nil
	}
	return s.protections.IsAllowed(ctx, rule.ID, kind, userID)
}

// bypassed turns refusal into nil when the rule lets repository admins skip it and userID is one, recording the use.
// It asks about admin only after the rule has refused, so adminmode counts the access as an override only then.
func (s *BranchProtectionService) bypassed(ctx context.Context, repoID int64, rule *model.BranchProtection, userID int64, action, ref string, refusal error) error {
	if refusal == nil || !rule.AllowAdminBypass || userID == 0 || s.rules == nil {
		return refusal
	}
	repo, err := s.rules.repos.GetByID(ctx, repoID)
	if err != nil {
		return fmt.Errorf("branch protection bypass: load repository: %w", err)
	}
	if !s.rules.access.CanManage(ctx, repo, userID) {
		return refusal
	}
	if s.rules.audit == nil {
		return nil
	}
	name := strconv.FormatInt(userID, 10)
	if names, err := s.rules.users.UsernamesByIDs(ctx, []int64{userID}); err == nil && names[userID] != "" {
		name = names[userID]
	}
	meta := map[string]any{"action": action, "branch": ref, "rule": rule.Pattern, "refused": refusal.Error()}
	if err := s.rules.audit.RecordAs(ctx, userID, name, model.AuditActionBranchProtectionBypass, model.AuditTargetRepo,
		repo.ID, repo.OwnerName+"/"+repo.Name, meta); err != nil {
		slog.Error("branch protection bypass not audited", "repo_id", repo.ID, "user_id", userID, "error", err)
	}
	return nil
}

// MergeBlocks lists the rules beyond reviews and checks that hold pr back under strategy, for the merge box shown to
// userID. A viewer off the merge list gets a block of their own, unless admin bypass would let them merge anyway.
func (s *BranchProtectionService) MergeBlocks(ctx context.Context, repoID int64, pr *model.PullRequest, headSHA, strategy string, userID int64) ([]MergeBlock, error) {
	rule, err := s.protections.MatchForBranch(ctx, repoID, pr.BaseBranch)
	if err != nil || rule == nil {
		return nil, err
	}
	var blocks []MergeBlock
	listed, err := s.allowed(ctx, rule, model.AllowanceMerge, userID)
	if err != nil {
		return nil, err
	}
	if !listed && !s.canBypass(ctx, repoID, rule, userID) {
		blocks = append(blocks, MergeBlock{
			Kind:  MergeBlockNotListed,
			Label: "You're not on this branch's merge list",
			Err:   fmt.Errorf("%w: rule %q", ErrMergeNotAllowed, rule.Pattern),
		})
	}
	more, err := s.mergeBlocks(ctx, repoID, rule, pr, headSHA, strategy)
	return append(blocks, more...), err
}

// canBypass is whether userID may skip rule, without recording a use.
func (s *BranchProtectionService) canBypass(ctx context.Context, repoID int64, rule *model.BranchProtection, userID int64) bool {
	if !rule.AllowAdminBypass || userID == 0 || s.rules == nil {
		return false
	}
	repo, err := s.rules.repos.GetByID(ctx, repoID)
	return err == nil && s.rules.access.WouldManage(ctx, repo, userID)
}

func (s *BranchProtectionService) mergeBlocks(ctx context.Context, repoID int64, rule *model.BranchProtection, pr *model.PullRequest, headSHA, strategy string) ([]MergeBlock, error) {
	if !rule.RequireResolvedThreads && !rule.RequireSignedCommits && !rule.RequireCodeOwnerReview {
		return nil, nil
	}
	if s.rules == nil {
		return nil, errRulesUnwired
	}
	repo, err := s.rules.repos.GetByID(ctx, repoID)
	if err != nil {
		return nil, fmt.Errorf("merge rules: load repository: %w", err)
	}
	var blocks []MergeBlock
	if rule.RequireResolvedThreads {
		b, err := s.threadBlocks(ctx, pr)
		if err != nil {
			return nil, err
		}
		blocks = append(blocks, b...)
	}
	if rule.RequireSignedCommits {
		b, err := s.signedBlocks(ctx, repo, pr, headSHA, strategy)
		if err != nil {
			return nil, err
		}
		blocks = append(blocks, b...)
	}
	if rule.RequireCodeOwnerReview {
		b, err := s.codeOwnerBlocks(ctx, repo, rule, pr, headSHA)
		if err != nil {
			return nil, err
		}
		blocks = append(blocks, b...)
	}
	return blocks, nil
}

func (s *BranchProtectionService) threadBlocks(ctx context.Context, pr *model.PullRequest) ([]MergeBlock, error) {
	n, err := s.rules.threads.CountUnresolved(ctx, pr.ID)
	if err != nil || n == 0 {
		return nil, err
	}
	noun := "conversations"
	if n == 1 {
		noun = "conversation"
	}
	return []MergeBlock{{
		Kind:  MergeBlockThreads,
		Label: fmt.Sprintf("%d unresolved %s", n, noun),
		Err:   fmt.Errorf("%w: %d unresolved", ErrUnresolvedThreads, n),
	}}, nil
}

// signedBlocks holds a merge back for a pull request commit that isn't verified, and for a merge or squash made while
// the server has no key to sign its own commit with.
func (s *BranchProtectionService) signedBlocks(ctx context.Context, repo *model.Repository, pr *model.PullRequest, headSHA, strategy string) ([]MergeBlock, error) {
	var blocks []MergeBlock
	if strategy == "merge" || strategy == "squash" || strategy == "rebase" {
		ok, err := s.instanceCanSign(ctx)
		if err != nil {
			return nil, err
		}
		if !ok {
			blocks = append(blocks, MergeBlock{
				Kind:  MergeBlockSigned,
				Label: "No instance signing key: only a fast-forward merge passes",
				Err:   fmt.Errorf("%w: a %s commit is signed by the server, which has no instance signing key; fast-forward instead", ErrUnsignedCommit, strategy),
			})
		}
	}
	if headSHA == "" {
		return append(blocks, unknownHead(MergeBlockSigned)), nil
	}
	// The pinned commit, not the live ref: a push after this check must not bring commits that were never checked.
	commits, err := s.rules.code.pullCommitObjects(ctx, repo.OwnerName, repo.Name, pr.BaseBranch, headSHA)
	if err != nil {
		return nil, fmt.Errorf("merge rules: read pull request commits: %w", err)
	}
	unsigned := s.unverified(ctx, commits)
	switch len(unsigned) {
	case 0:
	case 1:
		blocks = append(blocks, MergeBlock{
			Kind:  MergeBlockSigned,
			Label: "Commit " + unsigned[0].Hash.String()[:7] + " is not verified",
			Err:   fmt.Errorf("%w: commit %s is not verified", ErrUnsignedCommit, unsigned[0].Hash),
		})
	default:
		blocks = append(blocks, MergeBlock{
			Kind:  MergeBlockSigned,
			Label: fmt.Sprintf("%d commits are not verified", len(unsigned)),
			Err:   fmt.Errorf("%w: commit %s is not verified", ErrUnsignedCommit, unsigned[0].Hash),
		})
	}
	return blocks, nil
}

// unverified keeps commits whose signature isn't verified, oldest first: the order a push applies them in. Without a
// signature service nothing is verified.
func (s *BranchProtectionService) unverified(ctx context.Context, commits []*object.Commit) []*object.Commit {
	results := s.rules.code.verifySignatures(ctx, commits)
	var out []*object.Commit
	for _, c := range slices.Backward(commits) {
		if results[c.Hash].Status != SignatureVerified {
			out = append(out, c)
		}
	}
	return out
}

func (s *BranchProtectionService) instanceCanSign(ctx context.Context) (bool, error) {
	if s.rules == nil || s.rules.instance == nil {
		return false, nil
	}
	st, err := s.rules.instance.State(ctx)
	if err != nil {
		return false, err
	}
	// A sealable setup with no key yet still signs: the first signature generates one.
	return st.Sealable && !st.Unreadable, nil
}

// serverSigns is the signed-commits check for a commit the server makes itself: it passes while the server can sign.
func (s *BranchProtectionService) serverSigns(what string) func(context.Context) error {
	return func(ctx context.Context) error {
		ok, err := s.instanceCanSign(ctx)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%w: %s are signed by the server, which has no instance signing key", ErrUnsignedCommit, what)
		}
		return nil
	}
}

// unsignedInPush returns ErrUnsignedCommit naming the first commit cmd brings that isn't verified.
func (s *BranchProtectionService) unsignedInPush(ctx context.Context, gitRepo *gogit.Repository, cmd *packp.Command) error {
	if cmd.Action() == packp.Delete {
		return nil
	}
	if s.rules == nil {
		return errRulesUnwired
	}
	commits, err := pushedCommits(gitRepo, cmd)
	if err != nil {
		return fmt.Errorf("read pushed commits: %w", err)
	}
	if bad := s.unverified(ctx, commits); len(bad) > 0 {
		return fmt.Errorf("%w: commit %s is not verified", ErrUnsignedCommit, bad[0].Hash)
	}
	return nil
}

// pushedCommits are the commits cmd adds to its branch, newest first. A new branch is measured against HEAD's branch:
// a commit only another branch holds counts as new, which fails closed.
func pushedCommits(gitRepo *gogit.Repository, cmd *packp.Command) ([]*object.Commit, error) {
	tip, err := gitRepo.CommitObject(cmd.New)
	if err != nil {
		return nil, err
	}
	old := cmd.Old
	if cmd.Action() == packp.Create {
		old = plumbing.ZeroHash
		if head, err := gitRepo.Head(); err == nil {
			old = head.Hash()
		}
	}
	if !old.IsZero() {
		if _, err := gitRepo.CommitObject(old); err == nil {
			return commitRange(gitRepo, old, tip.Hash)
		}
	}
	var all []*object.Commit
	err = object.NewCommitPreorderIter(tip, nil, nil).ForEach(func(c *object.Commit) error {
		all = append(all, c)
		return nil
	})
	return all, err
}

func (s *BranchProtectionService) codeOwnerBlocks(ctx context.Context, repo *model.Repository, rule *model.BranchProtection, pr *model.PullRequest, headSHA string) ([]MergeBlock, error) {
	owners, err := s.rules.code.GetCodeOwners(ctx, repo.OwnerName, repo.Name, pr.BaseBranch)
	if err != nil || len(owners) == 0 {
		return nil, err
	}
	if headSHA == "" {
		return []MergeBlock{unknownHead(MergeBlockCodeOwners)}, nil
	}
	diff, err := s.rules.code.GetPullDiff(ctx, repo.OwnerName, repo.Name, pr.BaseBranch, headSHA)
	if err != nil {
		return nil, fmt.Errorf("merge rules: diff pull request: %w", err)
	}
	// A rename touches both paths: each owner must see what left their tree too.
	var paths []string
	for _, f := range diff.Files {
		if !f.IsNew {
			paths = append(paths, f.OldPath)
		}
		if !f.IsDelete {
			paths = append(paths, f.NewPath)
		}
	}
	sets := ownerSets(owners, paths)
	if len(sets) == 0 {
		return nil, nil
	}
	approvers, err := s.pullReviews.ApproverIDs(ctx, pr.ID, approvalCommit(rule, headSHA))
	if err != nil {
		return nil, err
	}
	var missing []string
	for _, set := range sets {
		ids, err := s.ownerIDs(ctx, repo, set)
		if err != nil {
			return nil, err
		}
		// A set naming nobody who exists can't approve; blocking on it would lock the branch for a typo.
		if len(ids) == 0 || slices.ContainsFunc(approvers, func(id int64) bool { return ids[id] }) {
			continue
		}
		for _, o := range set {
			if !slices.Contains(missing, o) {
				missing = append(missing, o)
			}
		}
	}
	if len(missing) == 0 {
		return nil, nil
	}
	label := "Needs code owner approval: " + joinOwners(missing, 3)
	return []MergeBlock{{
		Kind:  MergeBlockCodeOwners,
		Label: label,
		Err:   fmt.Errorf("%w: %s", ErrCodeOwnerReview, joinOwners(missing, len(missing))),
	}}, nil
}

// unknownHead fails a rule that reads the pull request's content closed when the head commit couldn't be resolved.
func unknownHead(kind MergeBlockKind) MergeBlock {
	return MergeBlock{
		Kind:  kind,
		Label: "The head commit couldn't be read",
		Err:   fmt.Errorf("%w: the head commit couldn't be read", map[MergeBlockKind]error{MergeBlockSigned: ErrUnsignedCommit, MergeBlockCodeOwners: ErrCodeOwnerReview}[kind]),
	}
}

// CheckCreate is CheckPushCommand for creating branch at fromRef outside receive-pack, so a branch made from a commit
// no rule would let be pushed can't be made either. It returns the commit it judged, which the caller must create the
// branch at: re-resolving fromRef could land on a commit pushed after the check. A fromRef that doesn't resolve passes
// with a zero hash, and the create itself fails.
func (s *BranchProtectionService) CheckCreate(ctx context.Context, repo *model.Repository, userID int64, branch, fromRef string) (plumbing.Hash, error) {
	if s.rules == nil {
		return plumbing.ZeroHash, s.CheckWebCommit(ctx, repo.ID, userID, branch)
	}
	gitRepo, err := s.rules.code.openRepo(ctx, repo.OwnerName, repo.Name)
	if err != nil {
		return plumbing.ZeroHash, nil
	}
	commit, _, err := resolveRef(gitRepo, fromRef)
	if err != nil {
		return plumbing.ZeroHash, nil
	}
	cmd := &packp.Command{Name: plumbing.NewBranchReferenceName(branch), New: commit.Hash}
	return commit.Hash, s.CheckPushCommand(ctx, repo.ID, userID, gitRepo, cmd)
}

func joinOwners(owners []string, limit int) string {
	shown := owners
	if len(shown) > limit {
		shown = shown[:limit]
	}
	out := "@" + strings.Join(shown, ", @")
	if rest := len(owners) - len(shown); rest > 0 {
		out += " and " + strconv.Itoa(rest) + " more"
	}
	return out
}

// ownerSets is, per distinct set of owners, a changed path's: the last CODEOWNERS rule that matches a path owns it.
func ownerSets(rules []model.CodeOwnerRule, paths []string) [][]string {
	var sets [][]string
	seen := map[string]bool{}
	for _, p := range paths {
		for i := len(rules) - 1; i >= 0; i-- {
			if !codeOwnerMatches(rules[i].Pattern, p) {
				continue
			}
			key := strings.Join(rules[i].Owners, " ")
			if !seen[key] {
				seen[key] = true
				sets = append(sets, rules[i].Owners)
			}
			break
		}
	}
	return sets
}

// ownerIDs resolves CODEOWNERS entries to user IDs: "name" is a user, "org/slug" a team of the repository's
// organization. Entries that name nobody are dropped.
func (s *BranchProtectionService) ownerIDs(ctx context.Context, repo *model.Repository, owners []string) (map[int64]bool, error) {
	ids := map[int64]bool{}
	var usernames []string
	for _, o := range owners {
		org, slug, isTeam := strings.Cut(o, "/")
		if !isTeam {
			usernames = append(usernames, o)
			continue
		}
		if repo.OrgID == 0 || !strings.EqualFold(org, repo.OwnerName) {
			continue
		}
		team, err := s.rules.teams.GetBySlug(ctx, repo.OrgID, slug)
		if isNoRows(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		members, err := s.rules.teams.ListMembers(ctx, team.ID)
		if err != nil {
			return nil, err
		}
		for _, m := range members {
			ids[m.UserID] = true
		}
	}
	if len(usernames) > 0 {
		users, err := s.rules.users.GetManyByUsernames(ctx, usernames)
		if err != nil {
			return nil, err
		}
		for _, u := range users {
			ids[u.ID] = true
		}
	}
	return ids, nil
}

func isNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }

// ResolveAllowances turns the names typed into a rule's allowlist into entries: a username, or "org/team" for a team
// of the repository's organization.
func (s *BranchProtectionService) ResolveAllowances(ctx context.Context, repo *model.Repository, names []string) ([]model.BranchAllowance, error) {
	if len(names) > 0 && s.rules == nil {
		return nil, errRulesUnwired
	}
	var out []model.BranchAllowance
	seen := map[string]bool{}
	for _, name := range names {
		name = strings.TrimPrefix(strings.TrimSpace(name), "@")
		if name == "" || seen[strings.ToLower(name)] {
			continue
		}
		seen[strings.ToLower(name)] = true
		org, slug, isTeam := strings.Cut(name, "/")
		if !isTeam {
			u, err := s.rules.users.GetByUsername(ctx, name)
			if isNoRows(err) {
				return nil, fmt.Errorf("%w: %q", ErrUnknownAllowee, name)
			}
			if err != nil {
				return nil, err
			}
			out = append(out, model.BranchAllowance{UserID: &u.ID, Name: u.Username})
			continue
		}
		if repo.OrgID == 0 || !strings.EqualFold(org, repo.OwnerName) {
			return nil, fmt.Errorf("%w: %q is not a team of %s", ErrUnknownAllowee, name, repo.OwnerName)
		}
		t, err := s.rules.teams.GetBySlug(ctx, repo.OrgID, slug)
		if isNoRows(err) {
			return nil, fmt.Errorf("%w: %q", ErrUnknownAllowee, name)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, model.BranchAllowance{TeamID: &t.ID, Team: true, Name: repo.OwnerName + "/" + t.Slug})
	}
	return out, nil
}
