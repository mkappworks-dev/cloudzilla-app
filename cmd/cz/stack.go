package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/cli"
	"github.com/spf13/cobra"
)

func stackCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{Use: "stack", Short: "Work with stacked pull requests"}
	cmd.AddCommand(stackCreateCmd(a), stackSubmitCmd(a), stackSyncCmd(a), stackViewCmd(a))
	return cmd
}

func stackCreateCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "create <branch>",
		Short: "Start a branch on top of the current one",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, branch := cmd.Context(), args[0]
			g, err := a.checkout()
			if err != nil {
				return err
			}
			parent, err := g.currentBranch(ctx)
			if err != nil {
				return err
			}
			sha := g.tip(ctx, localRef(parent))
			if sha == "" {
				return fmt.Errorf("%s has no commits yet", parent)
			}
			if _, err := g.git(ctx, "switch", "--quiet", "-c", branch); err != nil {
				return err
			}
			if err := g.saveLink(ctx, branch, stackLink{parent: parent, parentSHA: sha}); err != nil {
				return err
			}
			if a.jsonOut() {
				return a.printJSON(map[string]string{"branch": branch, "parent": parent})
			}
			_, err = fmt.Fprintf(a.stdout, "Created %s on top of %s\n", branch, parent)
			return err
		},
	}
}

// stackSession is a checkout and the server's view of its pull requests.
type stackSession struct {
	*checkout
	app     *app
	client  *cli.Client
	host    string
	repo    cli.Repo
	current string
	// saved is the links as git config has them; links has the server's bases laid over them.
	saved, links map[string]stackLink
	// open maps a head branch in this repository to its open pull request.
	open   map[string]cli.Pull
	stack  cli.Stack
	events []stackEvent
}

// stackEvent is one thing a command did, a line on a terminal and an object in JSON.
type stackEvent struct {
	Action string `json:"action"`
	Branch string `json:"branch"`
	Number int    `json:"number,omitempty"`
	URL    string `json:"url,omitempty"`
	text   string
}

func (s *stackSession) report(e stackEvent, format string, args ...any) {
	e.text = fmt.Sprintf(format, args...)
	s.events = append(s.events, e)
	if !s.app.jsonOut() {
		_, _ = fmt.Fprintln(s.app.stdout, e.text)
	}
}

func (s *stackSession) finish(nothing string) error {
	if s.app.jsonOut() {
		return s.app.printJSON(append([]stackEvent{}, s.events...))
	}
	if len(s.events) == 0 {
		_, err := fmt.Fprintln(s.app.stdout, nothing)
		return err
	}
	return nil
}

func (a *app) stackSession(ctx context.Context) (*stackSession, error) {
	creds, c, err := a.login()
	if err != nil {
		return nil, err
	}
	repo, err := a.targetRepo(creds.Host, "", nil)
	if err != nil {
		return nil, err
	}
	g, err := a.checkout()
	if err != nil {
		return nil, err
	}
	g.authenticate(creds)
	s := &stackSession{checkout: g, app: a, client: c, host: creds.Host, repo: repo}
	if s.current, err = g.currentBranch(ctx); err != nil {
		return nil, err
	}
	if s.saved, err = g.links(ctx); err != nil {
		return nil, err
	}
	return s, s.readServer(ctx)
}

// readServer lays the bases the server has over the saved links: a merge or a close there moves them.
func (s *stackSession) readServer(ctx context.Context) error {
	pulls, err := s.client.ListPulls(ctx, s.repo, "open")
	if err != nil {
		return err
	}
	s.open, s.links, s.stack = map[string]cli.Pull{}, maps.Clone(s.saved), cli.Stack{}
	for _, p := range pulls {
		if p.HeadRepo == "" && !p.HeadRepoHidden {
			s.open[p.HeadBranch] = p
		}
	}
	follow := func(branch, base string, number int) {
		l := s.links[branch]
		l.parent, l.pull = base, number
		s.links[branch] = l
	}
	for branch := range s.saved {
		if p, ok := s.open[branch]; ok {
			follow(branch, p.BaseBranch, p.Number)
		}
	}
	if _, ok := s.links[s.current]; !ok {
		p, ok := s.open[s.current]
		if !ok {
			return nil
		}
		info, err := s.client.GetRepo(ctx, s.repo)
		if err != nil {
			return err
		}
		// An open main-to-production pull request doesn't make main part of a stack.
		if s.current == info.DefaultBranch {
			return nil
		}
		follow(s.current, p.BaseBranch, p.Number)
	}
	chain, _, err := stackChain(s.links, s.current)
	if err != nil {
		return err
	}
	for _, branch := range chain {
		p, ok := s.open[branch]
		if !ok {
			continue
		}
		if s.stack, err = s.client.PullStack(ctx, s.repo, p.Number); err != nil {
			return err
		}
		for _, m := range s.stack.Members {
			follow(m.Head, m.Base, m.Number)
		}
		break
	}
	return nil
}

func (s *stackSession) isLocal(ctx context.Context, branch string) bool {
	return s.tip(ctx, localRef(branch)) != ""
}

// built is where parent is now: the local branch when the stack has one, else origin's.
func (s *stackSession) built(ctx context.Context, parent string, inStack bool) (string, error) {
	refs := []string{originRef(parent), localRef(parent)}
	if inStack {
		slices.Reverse(refs)
	}
	for _, ref := range refs {
		if sha := s.tip(ctx, ref); sha != "" {
			return sha, nil
		}
	}
	return "", fmt.Errorf("branch %s is neither here nor on origin", parent)
}

func stackSubmitCmd(a *app) *cobra.Command {
	var draft, private bool
	cmd := &cobra.Command{
		Use:   "submit",
		Short: "Push the stack and open its missing pull requests (needs a token with repo:write)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			s, err := a.stackSession(ctx)
			if err != nil {
				return err
			}
			if err := s.submit(ctx, draft, private); err != nil {
				return err
			}
			return s.finish("Everything is already submitted")
		},
	}
	cmd.Flags().BoolVarP(&draft, "draft", "d", false, "open new pull requests as drafts")
	cmd.Flags().BoolVar(&private, "private", false, "make the branches that aren't on origin yet private, so only people you invite see them and their pull requests")
	return cmd
}

func (s *stackSession) submit(ctx context.Context, draft, private bool) error {
	chain, _, err := stackChain(s.links, s.current)
	if err != nil {
		return err
	}
	titles := map[string]string{}
	for _, branch := range chain {
		l := s.links[branch]
		_, isOpen := s.open[branch]
		switch {
		case l.rebasing != "":
			return fmt.Errorf("`cz stack sync` stopped while rebasing %s; finish the rebase and run it again first", branch)
		case isOpen:
			continue
		case !s.isLocal(ctx, branch):
			return fmt.Errorf("%s has no local branch and no open pull request", branch)
		case l.pull > 0:
			return fmt.Errorf("#%d (%s) is no longer open; run `cz stack sync` first", l.pull, branch)
		}
		if titles[branch], err = s.firstSubject(ctx, branch, l, slices.Contains(chain, l.parent)); err != nil {
			return err
		}
	}

	isNew := func(b string) bool { return s.tip(ctx, originRef(b)) == "" }
	if private && !slices.ContainsFunc(chain, isNew) {
		return errors.New("every branch of the stack is on origin already; use More → Make private on the Branches page for the lowest one")
	}

	numbers := make([]int, 0, len(chain))
	for _, branch := range chain {
		if tip := s.tip(ctx, localRef(branch)); tip != "" && tip != s.tip(ctx, originRef(branch)) {
			if err := s.push(ctx, branch, private); errors.Is(err, cli.ErrNoPrivateBranches) {
				return err
			} else if err != nil {
				return fmt.Errorf("%w\nif origin has commits this branch doesn't, run `cz stack sync`", err)
			}
			s.report(stackEvent{Action: "pushed", Branch: branch}, "Pushed %s", branch)
		}
		pull, ok := s.open[branch]
		if !ok {
			pull, err = s.client.CreatePull(ctx, s.repo, cli.CreatePull{Title: titles[branch], Head: branch, Base: s.links[branch].parent, Draft: draft})
			if err != nil {
				return fmt.Errorf("open a pull request for %s: %w", branch, err)
			}
			url := prWebURL(s.host, s.repo, pull.Number)
			s.report(stackEvent{Action: "created", Branch: branch, Number: pull.Number, URL: url}, "Created #%d %s\n%s", pull.Number, pull.Title, url)
		}
		numbers = append(numbers, pull.Number)
		if l := s.links[branch]; s.isLocal(ctx, branch) {
			l.pull = pull.Number
			if err := s.saveLink(ctx, branch, l); err != nil {
				return err
			}
		}
	}
	if private {
		if err := s.keepProactiveAuth(ctx); err != nil {
			return err
		}
	}
	return s.linkPulls(ctx, numbers)
}

// keepProactiveAuth lets a plain git fetch over HTTPS get the private branches of a public repository.
func (s *stackSession) keepProactiveAuth(ctx context.Context) error {
	origin, err := s.git(ctx, "remote", "get-url", "origin")
	if err != nil || !strings.HasPrefix(origin, s.host+"/") {
		return err
	}
	key, value, _ := strings.Cut(proactiveAuth(s.host), "=")
	_, err = s.git(ctx, "config", "--local", key, value)
	return err
}

// firstSubject titles a new pull request after the first commit of branch's own.
func (s *stackSession) firstSubject(ctx context.Context, branch string, l stackLink, parentInStack bool) (string, error) {
	tip := s.tip(ctx, localRef(branch))
	from := l.parentSHA
	if from == "" || !s.contains(ctx, tip, from) {
		var err error
		if from, err = s.built(ctx, l.parent, parentInStack); err != nil {
			return "", err
		}
	}
	subjects, err := s.git(ctx, "log", "--reverse", "--topo-order", "--format=%s", from+".."+tip, "--")
	if err != nil {
		return "", err
	}
	if subjects == "" {
		return "", fmt.Errorf("%s has no commits of its own yet", branch)
	}
	first, _, _ := strings.Cut(subjects, "\n")
	return first, nil
}

// linkPulls stacks numbers, lowest first. Creating a pull request on another's branch usually has already.
func (s *stackSession) linkPulls(ctx context.Context, numbers []int) error {
	if len(numbers) < 2 {
		return nil
	}
	st, err := s.client.PullStack(ctx, s.repo, numbers[0])
	if err != nil {
		return err
	}
	var linked []int
	for _, m := range st.Members {
		linked = append(linked, m.Number)
	}
	if at := slices.Index(linked, numbers[0]); at >= 0 {
		if rest := linked[at:]; len(rest) >= len(numbers) && slices.Equal(rest[:len(numbers)], numbers) {
			return nil
		}
		numbers = append(slices.Clone(linked[:at]), numbers...)
	}
	if _, err := s.client.SubmitStack(ctx, s.repo, numbers); err != nil {
		return fmt.Errorf("link the pull requests: %w", err)
	}
	return nil
}

func stackViewCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "view",
		Short: "Show the stack with each pull request's state, reviews and checks",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			s, err := a.stackSession(ctx)
			if err != nil {
				return err
			}
			rows, base, err := s.rows(ctx)
			if err != nil {
				return err
			}
			if a.jsonOut() {
				return a.printJSON(map[string]any{"base": base, "branches": rows})
			}
			return printStack(a.stdout, base, rows)
		},
	}
}

type stackRow struct {
	Branch string `json:"branch"`
	// Number is 0 for a branch with no open pull request.
	Number        int    `json:"number,omitempty"`
	Title         string `json:"title,omitempty"`
	State         string `json:"state"`
	Reviews       string `json:"reviews,omitempty"`
	Checks        string `json:"checks,omitempty"`
	RestackReason string `json:"restack_reason,omitempty"`
	Current       bool   `json:"current"`
	Private       bool   `json:"private,omitempty"`
}

func (s *stackSession) rows(ctx context.Context) ([]stackRow, string, error) {
	chain, base, err := stackChain(s.links, s.current)
	if err != nil {
		return nil, "", err
	}
	rows := make([]stackRow, 0, len(chain))
	for _, branch := range chain {
		row := stackRow{Branch: branch, State: "not submitted", Current: branch == s.current}
		p, ok := s.open[branch]
		if !ok {
			if n := s.links[branch].pull; n > 0 {
				if p, err = s.client.GetPull(ctx, s.repo, n); err != nil {
					return nil, "", err
				}
				row.Number, row.Title, row.State, row.Private = p.Number, p.Title, prState(p), p.Private
			}
			rows = append(rows, row)
			continue
		}
		row.Number, row.Title, row.State, row.Private = p.Number, p.Title, prState(p), p.Private
		for _, m := range s.stack.Members {
			if m.Number == p.Number && m.NeedsRestack {
				row.State, row.RestackReason = "needs restack", m.RestackReason
			}
		}
		reviews, err := s.client.ListReviews(ctx, s.repo, p.Number)
		if err != nil {
			return nil, "", err
		}
		row.Reviews = reviewSummary(reviews)
		if p.HeadSHA != "" {
			if row.Checks, err = s.client.CommitChecks(ctx, s.repo, p.HeadSHA); err != nil {
				return nil, "", err
			}
		}
		rows = append(rows, row)
	}
	return rows, base, nil
}

// reviewSummary counts each reviewer's last verdict; a comment is none.
func reviewSummary(reviews []cli.Review) string {
	verdicts := map[string]string{}
	for _, r := range reviews {
		if r.State != cli.ReviewCommented {
			verdicts[r.AuthorName] = r.State
		}
	}
	approvals := 0
	for _, state := range verdicts {
		switch state {
		case cli.ReviewChangesRequested:
			return "changes requested"
		case cli.ReviewApproved:
			approvals++
		}
	}
	switch approvals {
	case 0:
		return "no approvals"
	case 1:
		return "1 approval"
	}
	return fmt.Sprintf("%d approvals", approvals)
}

// printStack draws the chain from the top down to the branch it lands on, marking the one checked out.
func printStack(w io.Writer, base string, rows []stackRow) error {
	var b strings.Builder
	for _, r := range slices.Backward(rows) {
		mark := "○"
		if r.Current {
			mark = "●"
		}
		if r.Number == 0 {
			fmt.Fprintf(&b, "%s %s\n", mark, r.Branch)
		} else {
			fmt.Fprintf(&b, "%s #%d %s (%s)\n", mark, r.Number, r.Title, r.Branch)
		}
		state := r.State
		if r.RestackReason != "" {
			state += ": " + r.RestackReason
		}
		parts := []string{state}
		if r.Private {
			parts = append(parts, "private")
		}
		if r.Reviews != "" {
			parts = append(parts, r.Reviews)
		}
		if r.Checks != "" {
			parts = append(parts, "checks: "+r.Checks)
		}
		fmt.Fprintf(&b, "│   %s\n", strings.Join(parts, " · "))
	}
	fmt.Fprintf(&b, "┴ %s\n", base)
	_, err := io.WriteString(w, b.String())
	return err
}
