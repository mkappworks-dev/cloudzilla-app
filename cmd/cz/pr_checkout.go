package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/cli"
	"github.com/spf13/cobra"
)

// pullHeadKey remembers the commit cz left a pull request's branch at. A branch that is still there has no work of its
// own, so it may follow a rewritten pull request.
const pullHeadKey = "czPrHead"

func prCheckoutCmd(a *app) *cobra.Command {
	var flag, branch string
	cmd := &cobra.Command{
		Use:   "checkout <number>",
		Short: "Check out a pull request, one from a fork too",
		Long: "Fetch the branch of a pull request and switch to it. A second run brings it up to date. Nothing local is\n" +
			"overwritten: cz refuses when the branch has commits of yours that the pull request doesn't have, and git\n" +
			"refuses when uncommitted changes are in the way.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			n, err := prNumber(args[0])
			if err != nil {
				return err
			}
			creds, c, target, err := a.repoClient(flag)
			if err != nil {
				return err
			}
			pull, err := c.GetPull(cmd.Context(), target, n)
			if err != nil {
				return err
			}
			g, err := a.checkout()
			if err != nil {
				return err
			}
			co := &pullCheckout{checkout: g, pull: pull, host: creds.Host, web: prWebURL(creds.Host, target, n), branch: branch}
			if err := co.locate(cmd.Context(), c, target); err != nil {
				return err
			}
			g.authenticate(creds, co.head)
			// A hooks path inside the work tree can hold a fork's hooks, which must not run with the token around.
			g.auth = append(g.auth, "-c", "core.hooksPath="+os.DevNull)
			res, err := co.run(cmd.Context())
			if err != nil {
				return err
			}
			for _, note := range res.notes {
				_, _ = fmt.Fprintln(a.stderr, "note:", note)
			}
			if a.jsonOut() {
				return a.printJSON(res)
			}
			_, err = fmt.Fprintf(a.stdout, "%s %s (#%d %s)\n", res.verb(), res.Branch, n, pull.Title)
			return err
		},
	}
	addRepoFlag(cmd, &flag)
	cmd.Flags().StringVarP(&branch, "branch", "b", "", "name of the local branch (default: the pull request's, or owner/branch for a fork)")
	return cmd
}

type checkoutResult struct {
	Number int    `json:"number"`
	Branch string `json:"branch"`
	SHA    string `json:"sha"`
	// Action is created, updated, rewritten or unchanged.
	Action string `json:"action"`

	notes []string
}

func (r checkoutResult) verb() string {
	switch r.Action {
	case "created":
		return "Switched to the new branch"
	case "updated":
		return "Switched to and updated"
	case "rewritten":
		return "The pull request was rewritten; switched to and reset"
	}
	return "Switched to"
}

type pullCheckout struct {
	*checkout
	pull   cli.Pull
	host   string
	web    string
	branch string

	head cli.Repo
	// remote is what the branch tracks: origin, or the head repository's URL.
	remote string
}

// locate finds the repository that holds the head branch. The pull request's own repository has the commits of a fork
// as well, but keeps them out of what git can ask for.
func (co *pullCheckout) locate(ctx context.Context, c *cli.Client, target cli.Repo) error {
	n := co.pull.Number
	co.head = target
	switch {
	case co.pull.HeadRepoHidden:
		return fmt.Errorf("#%d comes from a fork that you can't read or that was deleted lately, and only the fork has the branch; ask its author, or read the changes at %s", n, co.web)
	case co.pull.HeadRepo != "":
		var err error
		if co.head, err = cli.ParseRepo(co.pull.HeadRepo, co.host); err != nil {
			return err
		}
		_, err = c.GetRepo(ctx, co.head)
		var e *cli.Error
		if errors.As(err, &e) && e.Status == http.StatusNotFound {
			return fmt.Errorf("the fork %s of #%d no longer exists, and only it had the branch; the changes are still at %s", co.head, n, co.web)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (co *pullCheckout) run(ctx context.Context) (checkoutResult, error) {
	res := checkoutResult{Number: co.pull.Number, Action: "unchanged"}
	if in, err := co.git(ctx, "rev-parse", "--is-inside-work-tree"); err != nil || in != "true" {
		return res, errors.New("not inside a git checkout; clone the repository first with `cz repo clone`")
	}
	if err := co.requireNoneInProgress(ctx); err != nil {
		return res, err
	}
	co.remote = co.host + "/" + co.head.String() + ".git"
	if co.isHead(ctx, "origin") {
		co.remote = "origin"
	}
	if err := co.nameBranch(ctx); err != nil {
		return res, err
	}
	old := co.tip(ctx, localRef(co.branch))
	if old != "" {
		if err := co.requireSameUpstream(ctx); err != nil {
			return res, err
		}
	}
	tip, err := co.fetch(ctx)
	if err != nil {
		return res, err
	}

	to := tip
	switch {
	case old == "":
		res.Action = "created"
	case old == tip:
	case co.contains(ctx, tip, old):
		res.Action = "updated"
	case co.contains(ctx, old, tip):
		to = old
		res.notes = append(res.notes, co.branch+" has commits of yours that aren't in the pull request")
	case co.config(ctx, pullHeadKey) == old:
		res.Action = "rewritten"
	default:
		return res, fmt.Errorf("%s has commits that aren't in #%d, and the pull request has others; rebase or merge them yourself, or check it out under another name with --branch", co.branch, co.pull.Number)
	}
	if err := co.fetchLargeFiles(ctx, to); err != nil {
		return res, err
	}
	if left := co.leftBehind(ctx, to); left != "" {
		res.notes = append(res.notes, left)
	}
	if err := co.switchTo(ctx, to); err != nil {
		return res, err
	}
	res.Branch, res.SHA = co.branch, to
	if co.remote == "origin" {
		if _, err := co.git(ctx, "update-ref", originRef(co.pull.HeadBranch), tip); err != nil {
			return res, err
		}
	}
	settings := [][2]string{{"remote", co.remote}, {"merge", localRef(co.pull.HeadBranch)}}
	if to == tip {
		settings = append(settings, [2]string{pullHeadKey, tip})
	}
	for _, kv := range settings {
		if _, err := co.git(ctx, "config", "--local", "branch."+co.branch+"."+kv[0], kv[1]); err != nil {
			return res, err
		}
	}
	if co.pull.HeadSHA != "" && tip != co.pull.HeadSHA {
		res.notes = append(res.notes, fmt.Sprintf("the branch is at %s, but #%d (%s) is at %s", shortSHA(tip), co.pull.Number, prState(co.pull), shortSHA(co.pull.HeadSHA)))
	}
	return res, nil
}

func (co *pullCheckout) requireNoneInProgress(ctx context.Context) error {
	for _, op := range []struct{ file, name string }{
		{"rebase-merge", "rebase"}, {"rebase-apply", "rebase"}, {"MERGE_HEAD", "merge"},
		{"CHERRY_PICK_HEAD", "cherry-pick"}, {"REVERT_HEAD", "revert"}, {"BISECT_LOG", "bisect"},
	} {
		busy, err := co.hasGitFile(ctx, op.file)
		if err != nil {
			return err
		}
		if busy {
			return fmt.Errorf("a %s is in progress; finish or abort it first", op.name)
		}
	}
	return nil
}

func (co *pullCheckout) isHead(ctx context.Context, remote string) bool {
	address, err := co.git(ctx, "remote", "get-url", remote)
	if err != nil {
		// The branch of a fork tracks its URL.
		address = remote
	}
	r, err := cli.ParseRemote(address, co.host)
	return err == nil && strings.EqualFold(r.String(), co.head.String())
}

// nameBranch settles the local name and refuses one git would fail on in the middle of the switch.
func (co *pullCheckout) nameBranch(ctx context.Context) error {
	if !co.validBranch(ctx, co.pull.HeadBranch) {
		return fmt.Errorf("refusing the branch name %q", co.pull.HeadBranch)
	}
	if co.branch == "" {
		if co.branch = co.pull.HeadBranch; co.pull.HeadRepo != "" {
			co.branch = co.head.Owner + "/" + co.pull.HeadBranch
		}
	}
	if !co.validBranch(ctx, co.branch) {
		return fmt.Errorf("%q is not a valid branch name; pass another with --branch", co.branch)
	}
	for i, c := range co.branch {
		if c == '/' && co.tip(ctx, localRef(co.branch[:i])) != "" {
			return fmt.Errorf("the branch %s is in the way of %s; pass another name with --branch", co.branch[:i], co.branch)
		}
	}
	below, err := co.git(ctx, "for-each-ref", "--count=1", "--format=%(refname:short)", localRef(co.branch)+"/")
	if err != nil {
		return err
	}
	if below != "" {
		return fmt.Errorf("the branch %s is in the way of %s; pass another name with --branch", below, co.branch)
	}

	now, _ := co.git(ctx, "symbolic-ref", "--quiet", "HEAD")
	trees, err := co.git(ctx, "worktree", "list", "--porcelain")
	if err != nil {
		return err
	}
	var path string
	for line := range strings.Lines(trees) {
		key, value, _ := strings.Cut(strings.TrimSpace(line), " ")
		switch {
		case key == "worktree":
			path = value
		case key == "branch" && value == localRef(co.branch) && value != now:
			return fmt.Errorf("%s is checked out in the worktree %s; pass another name with --branch", co.branch, path)
		}
	}
	return nil
}

// validBranch also refuses the likes of @{-1}, which git expands to another branch.
func (co *pullCheckout) validBranch(ctx context.Context, name string) bool {
	out, err := co.git(ctx, "check-ref-format", "--branch", name)
	return err == nil && out == name
}

func (co *pullCheckout) config(ctx context.Context, key string) string {
	v, _ := co.git(ctx, "config", "--local", "--get", "branch."+co.branch+"."+key)
	return v
}

// requireSameUpstream keeps cz off a branch that belongs to something else, like the user's own main.
func (co *pullCheckout) requireSameUpstream(ctx context.Context) error {
	remote, merge := co.config(ctx, "remote"), co.config(ctx, "merge")
	if remote == "" && merge == "" {
		return nil
	}
	if merge == localRef(co.pull.HeadBranch) && co.isHead(ctx, remote) {
		return nil
	}
	return fmt.Errorf("the branch %s exists and tracks %s of %s; pass another name with --branch", co.branch, strings.TrimPrefix(merge, "refs/heads/"), remote)
}

// fetch leaves origin/<branch> alone: were it moved before a refusal, a later --force-with-lease would trust it.
func (co *pullCheckout) fetch(ctx context.Context) (string, error) {
	ref := localRef(co.pull.HeadBranch)
	// The message below is recognized by its text.
	env := append(slices.Clone(co.env), "LC_ALL=C")
	_, err := co.exec(ctx, env, append(slices.Clone(co.auth), "fetch", "--quiet", "--no-tags", "--no-recurse-submodules", "--refmap=", co.remote, ref))
	var ge *gitError
	if errors.As(err, &ge) && strings.Contains(ge.stderr, "couldn't find remote ref") {
		return "", fmt.Errorf("the branch %s of #%d (%s) is gone from %s", co.pull.HeadBranch, co.pull.Number, prState(co.pull), co.head)
	}
	if err != nil {
		return "", err
	}
	return co.git(ctx, "rev-parse", "--verify", "FETCH_HEAD^{commit}")
}

// leftBehind tells how to get back to commits on a detached HEAD, which git itself would warn about.
func (co *pullCheckout) leftBehind(ctx context.Context, to string) string {
	if _, err := co.git(ctx, "symbolic-ref", "--quiet", "HEAD"); err == nil {
		return ""
	}
	sha := co.tip(ctx, "HEAD")
	n, err := co.git(ctx, "rev-list", "--count", "HEAD", "--not", to, "--branches", "--tags", "--remotes")
	if sha == "" || err != nil || n == "0" {
		return ""
	}
	return fmt.Sprintf("you leave %s commit(s) that are on no branch; keep them with `git branch <name> %s`", n, shortSHA(sha))
}

// fetchLargeFiles downloads what Git LFS would otherwise ask for during the switch, which runs without the token.
func (co *pullCheckout) fetchLargeFiles(ctx context.Context, sha string) error {
	if skip, _ := strconv.ParseBool(os.Getenv("GIT_LFS_SKIP_SMUDGE")); skip {
		return nil
	}
	if _, err := co.git(ctx, "config", "--get-regexp", `^filter\.lfs\.(process|smudge)$`); err != nil {
		return nil
	}
	if _, err := co.git(ctx, "grep", "--quiet", "--fixed-strings", "filter=lfs", sha, "--", ":(glob)**/.gitattributes"); err != nil {
		return nil
	}
	args := slices.Clone(co.auth)
	if !co.hasLFSServer(ctx) {
		// Git LFS asks the remote of the branch being left, which need not have the large files of this one.
		args = append(args, "-c", "lfs.url="+co.host+"/"+co.head.String()+".git/info/lfs")
	}
	if _, err := co.exec(ctx, co.env, append(args, "lfs", "fetch", co.remote, sha)); err != nil {
		return fmt.Errorf("downloading the large files of #%d: %w\nset GIT_LFS_SKIP_SMUDGE=1 to check it out without them", co.pull.Number, err)
	}
	return nil
}

// Git LFS reads .lfsconfig before the switch, so one that only the pull request has doesn't count.
func (co *pullCheckout) hasLFSServer(ctx context.Context) bool {
	if _, err := co.git(ctx, "config", "--get", "lfs.url"); err == nil {
		return true
	}
	_, err := co.git(ctx, "config", "--blob", "HEAD:.lfsconfig", "--get", "lfs.url")
	return err == nil
}

func (co *pullCheckout) switchTo(ctx context.Context, sha string) error {
	// Ignored files are the user's too, and git overwrites them unless told not to.
	_, err := co.git(ctx, "switch", "--quiet", "--no-track", "--no-overwrite-ignore", "-C", co.branch, sha)
	return err
}
