package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/cli"
)

// checkout runs git in the working directory.
type checkout struct {
	dir string
	// auth is the credential helper configuration for the commands that reach origin, and env holds its token.
	auth, env []string
}

type gitError struct {
	command, stderr string
	code            int
}

func (e *gitError) Error() string {
	if e.stderr == "" {
		return fmt.Sprintf("git %s failed with exit code %d", e.command, e.code)
	}
	return fmt.Sprintf("git %s: %s", e.command, e.stderr)
}

func (a *app) checkout() (*checkout, error) {
	getwd := a.getwd
	if getwd == nil {
		getwd = os.Getwd
	}
	dir, err := getwd()
	if err != nil {
		return nil, err
	}
	return &checkout{dir: dir}, nil
}

func (g *checkout) exec(ctx context.Context, env, args []string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", g.dir}, args...)...)
	// Hooks and filters can come from the work tree, so git gets a token only through env.
	inherited := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, "CZ_TOKEN=") || strings.HasPrefix(kv, cloneTokenEnv+"=")
	})
	cmd.Env = append(inherited, env...)
	// Killed outright, git would leave its lock files behind.
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 10 * time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return "", errors.New("git is not installed")
	case errors.As(err, &exit):
		return "", &gitError{subcommand(args), strings.TrimSpace(stderr.String()), exit.ExitCode()}
	case err != nil:
		return "", fmt.Errorf("running git: %w", err)
	}
	return strings.TrimSpace(stdout.String()), nil
}

func subcommand(args []string) string {
	for i := 0; i < len(args); i++ {
		if args[i] != "-c" {
			return args[i]
		}
		i++
	}
	return ""
}

func (g *checkout) git(ctx context.Context, args ...string) (string, error) {
	return g.exec(ctx, nil, args)
}

func (g *checkout) remoteGit(ctx context.Context, args ...string) error {
	_, err := g.exec(ctx, g.env, append(slices.Clone(g.auth), args...))
	return err
}

func localRef(branch string) string  { return "refs/heads/" + branch }
func originRef(branch string) string { return "refs/remotes/origin/" + branch }

// tip is the commit ref names, "" when there is none.
func (g *checkout) tip(ctx context.Context, ref string) string {
	sha, err := g.git(ctx, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if err != nil {
		return ""
	}
	return sha
}

// contains reports whether commit is reachable from tip. A commit this clone doesn't have is not.
func (g *checkout) contains(ctx context.Context, tip, commit string) bool {
	_, err := g.git(ctx, "merge-base", "--is-ancestor", commit, tip)
	return err == nil
}

func (g *checkout) count(ctx context.Context, from, to string) (int, error) {
	out, err := g.git(ctx, "rev-list", "--count", from+".."+to)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(out)
}

func (g *checkout) currentBranch(ctx context.Context) (string, error) {
	b, err := g.git(ctx, "branch", "--show-current")
	if err == nil && b == "" {
		err = errors.New("no branch is checked out; switch to one first")
	}
	return b, err
}

// originTips lists every commit origin's branch is known to have pointed at, the current one included.
func (g *checkout) originTips(ctx context.Context, branch string) []string {
	ref := originRef(branch)
	tip := g.tip(ctx, ref)
	if tip == "" {
		return nil
	}
	tips := []string{tip}
	if out, err := g.git(ctx, "log", "--walk-reflogs", "--format=%H", ref, "--"); err == nil {
		tips = append(tips, strings.Fields(out)...)
	}
	return tips
}

// stackLink is what git config remembers of a branch in a stack, under branch.<name>.
type stackLink struct {
	parent string
	// parentSHA is the parent commit the branch was last built on: its own commits start after it.
	parentSHA string
	pull      int
	// rebasing is the commit an unfinished `cz stack sync` was rebasing the branch onto.
	rebasing string
}

const (
	parentKey    = "czParent"
	parentSHAKey = "czParentSha"
	pullKey      = "czPull"
	rebasingKey  = "czRebasing"
)

func (g *checkout) links(ctx context.Context) (map[string]stackLink, error) {
	out, err := g.git(ctx, "config", "--local", "--null", "--get-regexp", `^branch\..*\.cz(parent|parentsha|pull|rebasing)$`)
	var ge *gitError
	if errors.As(err, &ge) && ge.code == 1 {
		return map[string]stackLink{}, nil
	}
	if err != nil {
		return nil, err
	}
	links := map[string]stackLink{}
	for _, entry := range strings.Split(out, "\x00") {
		key, value, ok := strings.Cut(entry, "\n")
		if !ok {
			continue
		}
		key = strings.TrimPrefix(key, "branch.")
		dot := strings.LastIndex(key, ".")
		branch, l := key[:dot], links[key[:dot]]
		switch key[dot+1:] {
		case strings.ToLower(parentKey):
			l.parent = value
		case strings.ToLower(parentSHAKey):
			l.parentSHA = value
		case strings.ToLower(pullKey):
			l.pull, _ = strconv.Atoi(value)
		case strings.ToLower(rebasingKey):
			l.rebasing = value
		}
		links[branch] = l
	}
	for b, l := range links {
		if l.parent == "" {
			delete(links, b)
		}
	}
	return links, nil
}

// saveLink writes the whole link; an empty field removes its key.
func (g *checkout) saveLink(ctx context.Context, branch string, l stackLink) error {
	pull := ""
	if l.pull > 0 {
		pull = strconv.Itoa(l.pull)
	}
	for _, kv := range [][2]string{{parentKey, l.parent}, {parentSHAKey, l.parentSHA}, {pullKey, pull}, {rebasingKey, l.rebasing}} {
		key := "branch." + branch + "." + kv[0]
		if kv[1] != "" {
			if _, err := g.git(ctx, "config", "--local", key, kv[1]); err != nil {
				return err
			}
			continue
		}
		var ge *gitError
		// Exit code 5 is git's answer for a key that isn't there.
		if _, err := g.git(ctx, "config", "--local", "--unset-all", key); err != nil && (!errors.As(err, &ge) || ge.code != 5) {
			return err
		}
	}
	return nil
}

// push sends branch to origin. The first push sets the upstream. A later one may rewrite the branch, but only when the
// local branch has already held what origin has: a bare lease would pass after any fetch and undo a server restack.
// --force-if-includes would check that too, but it refuses a branch that was only just checked out.
func (g *checkout) push(ctx context.Context, branch string, private bool) error {
	refspec := localRef(branch) + ":" + localRef(branch)
	remote := g.tip(ctx, originRef(branch))
	if remote == "" {
		args := []string{"push", "--quiet", "--set-upstream"}
		if private {
			args = append(args, "--push-option=private")
		}
		err := g.remoteGit(ctx, append(args, "origin", refspec)...)
		var ge *gitError
		if private && errors.As(err, &ge) && strings.Contains(ge.stderr, "does not support push options") {
			return cli.ErrNoPrivateBranches
		}
		return err
	}
	held, err := g.git(ctx, "reflog", "show", "--format=%H", localRef(branch), "--")
	if err != nil {
		return err
	}
	args := append([]string{"rev-list", "--count", remote, "--not", localRef(branch)}, unique(strings.Fields(held))...)
	if missing, err := g.git(ctx, args...); err != nil {
		return err
	} else if missing != "0" {
		return fmt.Errorf("origin has commits that %s never had", branch)
	}
	return g.remoteGit(ctx, "push", "--quiet", "--force-with-lease="+branch+":"+remote, "origin", refspec)
}

func (g *checkout) authenticate(creds cli.Credentials) {
	g.auth = gitAuth(creds.Host)
	g.env = []string{cloneTokenEnv + "=" + creds.Token, "GIT_TERMINAL_PROMPT=0"}
}

// stackChain walks links from branch down to the branch the stack lands on, then up to its top.
func stackChain(links map[string]stackLink, branch string) (chain []string, base string, err error) {
	if _, ok := links[branch]; !ok {
		return nil, "", fmt.Errorf("%s is not in a stack; start one with `cz stack create <branch>`", branch)
	}
	base = branch
	for l, ok := links[base]; ok; l, ok = links[base] {
		if slices.Contains(chain, base) {
			return nil, "", fmt.Errorf("the stack loops back to %s; fix branch.%s.%s in .git/config", base, base, parentKey)
		}
		chain = append(chain, base)
		base = l.parent
	}
	slices.Reverse(chain)
	for {
		top := chain[len(chain)-1]
		var children []string
		for b, l := range links {
			if l.parent == top {
				children = append(children, b)
			}
		}
		slices.Sort(children)
		switch {
		case len(children) == 0:
			return chain, base, nil
		case len(children) > 1:
			return nil, "", fmt.Errorf("%s all build on %s; switch to the one you mean", strings.Join(children, " and "), top)
		}
		chain = append(chain, children[0])
	}
}
