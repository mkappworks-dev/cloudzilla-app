package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/cli"
	"github.com/spf13/cobra"
)

func stackSyncCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "sync",
		Short: "Drop merged branches and bring the rest up to date (needs a token with repo:write)",
		Long: "Fetch, delete the branches whose pull request merged, take over what the server restacked, rebase the\n" +
			"rest onto the branch below and push them. It stops at a conflict: resolve it, run\n" +
			"`git rebase --continue`, then `cz stack sync` again.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			g, err := a.checkout()
			if err != nil {
				return err
			}
			// Before the session: a rebase detaches HEAD, and that message would say less.
			if err := g.requireIdle(ctx); err != nil {
				return err
			}
			s, err := a.stackSession(ctx)
			if err != nil {
				return err
			}
			if err := s.sync(ctx); err != nil {
				return err
			}
			return s.finish("Everything is up to date")
		},
	}
}

func (g *checkout) rebasing(ctx context.Context) (bool, error) {
	for _, name := range []string{"rebase-merge", "rebase-apply"} {
		if found, err := g.hasGitFile(ctx, name); found || err != nil {
			return found, err
		}
	}
	return false, nil
}

// hasGitFile looks for a file in .git, which is where git keeps the state of an unfinished rebase, merge and so on.
func (g *checkout) hasGitFile(ctx context.Context, name string) (bool, error) {
	path, err := g.git(ctx, "rev-parse", "--git-path", name)
	if err != nil {
		return false, err
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(g.dir, path)
	}
	_, err = os.Stat(path)
	return err == nil, nil
}

func (g *checkout) requireIdle(ctx context.Context) error {
	busy, err := g.rebasing(ctx)
	if err != nil {
		return err
	}
	if busy {
		return errors.New("a rebase is in progress; finish it with `git rebase --continue`, then run `cz stack sync` again")
	}
	dirty, err := g.git(ctx, "status", "--porcelain", "--untracked-files=no")
	if err != nil {
		return err
	}
	if dirty != "" {
		return errors.New("the working tree has uncommitted changes; commit them or stash them first")
	}
	return nil
}

// stackSync is the state of one sync, all of it read before any branch moves.
type stackSync struct {
	*stackSession
	// members are the stack's branches that are still open or not submitted; gone are the merged and closed ones.
	members []string
	gone    map[string]cli.Pull
	// pushed lists every commit known to have been on origin's branch, so a local tip among them is not new work.
	pushed map[string][]string
	// parents adds the local tips, which are places a child may have been built on.
	parents map[string][]string
	// resumed are the branches whose rebase the last run left to the user and that are now rebased, but not pushed.
	resumed map[string]bool
}

func (s *stackSession) sync(ctx context.Context) error {
	y := &stackSync{stackSession: s, gone: map[string]cli.Pull{}, pushed: map[string][]string{}, parents: map[string][]string{}, resumed: map[string]bool{}}
	branches, err := s.stackBranches()
	if err != nil {
		return err
	}
	remember := func() {
		for _, b := range branches {
			y.pushed[b] = append(y.pushed[b], s.originTips(ctx, b)...)
		}
	}
	remember()
	// Pruning would drop the reflog that tells a restacked branch from one with new commits.
	if err := s.remoteGit(ctx, "fetch", "--quiet", "--no-prune", "origin"); err != nil {
		return err
	}
	remember()
	for _, b := range branches {
		if err := y.classify(ctx, b); err != nil {
			return err
		}
		y.pushed[b] = unique(y.pushed[b])
		y.parents[b] = unique(append(slices.Clone(y.pushed[b]), s.tip(ctx, localRef(b))))
	}
	y.dropGoneParents()
	if err := y.settleResumed(ctx); err != nil {
		return err
	}
	if err := y.refuseUnpushed(ctx); err != nil {
		return err
	}
	if err := y.removeGone(ctx); err != nil {
		return err
	}
	start, err := s.currentBranch(ctx)
	if err != nil {
		return err
	}
	for _, b := range y.members {
		if err := y.update(ctx, b); err != nil {
			return err
		}
	}
	if now, err := s.currentBranch(ctx); err != nil || now == start {
		return err
	}
	_, err = s.git(ctx, "switch", "--quiet", start)
	return err
}

func unique(shas []string) []string {
	slices.Sort(shas)
	return slices.DeleteFunc(slices.Compact(shas), func(s string) bool { return s == "" })
}

// stackBranches joins the chain git config has to the server's: a merged pull request is only in the first, one stacked
// from another clone only in the second.
func (s *stackSession) stackBranches() ([]string, error) {
	now, _, err := stackChain(s.links, s.current)
	if err != nil {
		return nil, err
	}
	if _, ok := s.saved[s.current]; !ok {
		return now, nil
	}
	before, _, err := stackChain(s.saved, s.current)
	if err != nil {
		return nil, err
	}
	for _, b := range now {
		if !slices.Contains(before, b) {
			before = append(before, b)
		}
	}
	return before, nil
}

func (y *stackSync) classify(ctx context.Context, branch string) error {
	if _, ok := y.open[branch]; ok {
		y.members = append(y.members, branch)
		return nil
	}
	pull, err := y.finishedPull(ctx, branch)
	if err != nil {
		return err
	}
	if pull.Number == 0 || pull.State == "open" {
		y.members = append(y.members, branch)
		return nil
	}
	y.gone[branch] = pull
	if y.tip(ctx, pull.HeadSHA) != "" {
		y.pushed[branch] = append(y.pushed[branch], pull.HeadSHA)
	}
	return nil
}

// finishedPull finds the merged or closed pull request of branch, the zero Pull when it never had one. A branch submitted
// without `cz stack` has no number saved, so the head commit must match: an old pull request may share the branch name.
func (y *stackSync) finishedPull(ctx context.Context, branch string) (cli.Pull, error) {
	if n := y.links[branch].pull; n > 0 {
		return y.client.GetPull(ctx, y.repo, n)
	}
	if len(y.pushed[branch]) == 0 {
		return cli.Pull{}, nil
	}
	merged, err := y.client.ListPulls(ctx, y.repo, "merged")
	if err != nil {
		return cli.Pull{}, err
	}
	for _, p := range merged {
		if p.HeadBranch == branch && p.HeadRepo == "" && !p.HeadRepoHidden && slices.Contains(y.pushed[branch], p.HeadSHA) {
			return p, nil
		}
	}
	return cli.Pull{}, nil
}

// dropGoneParents moves each branch on a merged or closed one down to that one's base, then orders members bottom-up.
func (y *stackSync) dropGoneParents() {
	left := y.members
	for _, b := range left {
		l := y.links[b]
		for range y.gone {
			if p, ok := y.gone[l.parent]; ok {
				l.parent = p.BaseBranch
			}
		}
		y.links[b] = l
	}
	y.members = nil
	for len(left) > 0 {
		i := slices.IndexFunc(left, func(b string) bool { return !slices.Contains(left, y.links[b].parent) })
		i = max(i, 0)
		y.members = append(y.members, left[i])
		left = slices.Delete(left, i, i+1)
	}
}

func (y *stackSync) settleResumed(ctx context.Context) error {
	for _, b := range y.members {
		l := y.links[b]
		if l.rebasing == "" {
			continue
		}
		if y.contains(ctx, localRef(b), l.rebasing) {
			y.resumed[b] = true
			l.parentSHA = l.rebasing
		} else {
			l.rebasing = ""
		}
		y.links[b] = l
		if err := y.saveLink(ctx, b, l); err != nil {
			return err
		}
	}
	return nil
}

func (y *stackSync) refuseUnpushed(ctx context.Context) error {
	var names []string
	for _, b := range y.members {
		if y.resumed[b] {
			continue
		}
		unpushed, err := y.unpushed(ctx, b)
		if err != nil {
			return err
		}
		if unpushed {
			names = append(names, b)
		}
	}
	if len(names) > 0 {
		return fmt.Errorf("commits that aren't on origin yet: %s; run `cz stack submit` first", strings.Join(names, ", "))
	}
	return nil
}

// unpushed reports whether the local branch has work origin never had. A plain comparison with origin's branch can't
// tell: after a server restack every local commit differs from its copy there.
func (y *stackSync) unpushed(ctx context.Context, branch string) (bool, error) {
	tip := y.tip(ctx, localRef(branch))
	if tip == "" {
		return false, nil
	}
	for _, sha := range y.pushed[branch] {
		if y.contains(ctx, sha, tip) {
			return false, nil
		}
	}
	from, err := y.ownBase(ctx, branch, tip)
	if err != nil {
		return false, err
	}
	if n, err := y.count(ctx, from, tip); err != nil || n == 0 {
		return false, err
	}
	remote := y.tip(ctx, originRef(branch))
	if remote == "" {
		return true, nil
	}
	out, err := y.git(ctx, "cherry", remote, tip, from)
	if err != nil {
		return false, err
	}
	return strings.HasPrefix(out, "+") || strings.Contains(out, "\n+"), nil
}

// ownBase is the commit after which branch's own commits start: of every commit its parent, now or before, is known to
// have been at, the nearest one below tip. The saved one alone is stale once the server or another clone restacked.
func (y *stackSync) ownBase(ctx context.Context, branch, tip string) (string, error) {
	saved, link := y.saved[branch], y.links[branch]
	onto, err := y.onto(ctx, link.parent)
	if err != nil {
		return "", err
	}
	candidates := append([]string{link.parentSHA, onto}, y.parents[link.parent]...)
	candidates = append(candidates, y.parents[saved.parent]...)
	if fork, err := y.git(ctx, "merge-base", onto, tip); err == nil {
		candidates = append(candidates, fork)
	}
	best, fewest := "", 0
	for _, c := range unique(candidates) {
		if !y.contains(ctx, tip, c) {
			continue
		}
		n, err := y.count(ctx, c, tip)
		if err != nil {
			return "", err
		}
		if best == "" || n < fewest {
			best, fewest = c, n
		}
	}
	if best == "" {
		return "", fmt.Errorf("%s shares no history with %s", branch, link.parent)
	}
	return best, nil
}

func (y *stackSync) onto(ctx context.Context, parent string) (string, error) {
	return y.built(ctx, parent, slices.Contains(y.members, parent))
}

func (y *stackSync) removeGone(ctx context.Context) error {
	for _, branch := range slices.Sorted(maps.Keys(y.gone)) {
		if !y.isLocal(ctx, branch) {
			continue
		}
		if err := y.removeOne(ctx, branch, y.gone[branch]); err != nil {
			return err
		}
	}
	return nil
}

func (y *stackSync) removeOne(ctx context.Context, branch string, pull cli.Pull) error {
	event := stackEvent{Branch: branch, Number: pull.Number}
	unpushed, err := y.unpushed(ctx, branch)
	if err != nil {
		return err
	}
	if pull.State != "merged" || unpushed {
		event.Action = "kept"
		why := "is closed"
		if pull.State == "merged" {
			why = "merged, but the branch has commits it didn't include"
		}
		y.report(event, "Took %s out of the stack and kept it: #%d %s", branch, pull.Number, why)
		return y.saveLink(ctx, branch, stackLink{})
	}
	if now, err := y.currentBranch(ctx); err != nil {
		return err
	} else if now == branch {
		next := y.links[branch].parent
		for _, b := range y.members {
			if y.isLocal(ctx, b) {
				next = b
				break
			}
		}
		if _, gone := y.gone[next]; gone {
			next = pull.BaseBranch
		}
		if _, err := y.git(ctx, "switch", "--quiet", next); err != nil {
			return err
		}
	}
	if _, err := y.git(ctx, "branch", "--quiet", "-D", branch); err != nil {
		return err
	}
	event.Action = "deleted"
	y.report(event, "Deleted %s: #%d is merged", branch, pull.Number)
	return nil
}

// update brings one branch onto its parent, which is already up to date. A pull request whose branch isn't here is left
// to the server.
func (y *stackSync) update(ctx context.Context, branch string) error {
	tip := y.tip(ctx, localRef(branch))
	if tip == "" {
		return nil
	}
	link := y.links[branch]
	onto, err := y.onto(ctx, link.parent)
	if err != nil {
		return err
	}
	remote := y.tip(ctx, originRef(branch))
	if remote != "" && remote != tip && !y.resumed[branch] {
		if err := y.move(ctx, branch, remote); err != nil {
			return err
		}
		tip = remote
		y.report(stackEvent{Action: "reset", Branch: branch, Number: link.pull}, "Reset %s to origin", branch)
	}
	if !y.contains(ctx, tip, onto) {
		from, err := y.ownBase(ctx, branch, tip)
		if err != nil {
			return err
		}
		if err := y.rebase(ctx, branch, link, from, onto); err != nil {
			return err
		}
	}
	// Until the push succeeds the mark stays, or the next run would take the rebased commits for unpushed work.
	if tip = y.tip(ctx, localRef(branch)); remote != "" && tip != remote {
		if err := y.push(ctx, branch, false); err != nil {
			return err
		}
		y.report(stackEvent{Action: "pushed", Branch: branch, Number: link.pull}, "Pushed %s", branch)
	}
	link.parentSHA, link.rebasing = onto, ""
	return y.saveLink(ctx, branch, link)
}

// move points branch at sha. Both ways refuse rather than leave a worktree that has it checked out behind.
func (y *stackSync) move(ctx context.Context, branch, sha string) error {
	now, err := y.currentBranch(ctx)
	if err != nil {
		return err
	}
	if now == branch {
		_, err = y.git(ctx, "reset", "--quiet", "--keep", sha)
	} else {
		_, err = y.git(ctx, "branch", "--quiet", "--force", "--no-track", branch, sha)
	}
	return err
}

func (y *stackSync) rebase(ctx context.Context, branch string, link stackLink, from, onto string) error {
	link.rebasing = onto
	if err := y.saveLink(ctx, branch, link); err != nil {
		return err
	}
	// With rebase.updateRefs on, git would also move the other branches of the stack.
	_, err := y.git(ctx, "-c", "rebase.updateRefs=false", "-c", "rebase.autoSquash=false", "rebase", "--quiet", "--onto", onto, from, branch)
	if err == nil {
		y.report(stackEvent{Action: "rebased", Branch: branch, Number: link.pull}, "Rebased %s onto %s", branch, link.parent)
		return nil
	}
	if stopped, stateErr := y.rebasing(ctx); stateErr != nil || !stopped {
		return err
	}
	where := ""
	if files, filesErr := y.git(ctx, "diff", "--name-only", "--diff-filter=U"); filesErr == nil && files != "" {
		where = " in " + strings.Join(strings.Split(files, "\n"), ", ")
	}
	return fmt.Errorf("conflict%s while rebasing %s onto %s: resolve it, run `git rebase --continue`, then `cz stack sync` again", where, branch, link.parent)
}
