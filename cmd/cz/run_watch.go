package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/cli"
	"github.com/spf13/cobra"
)

const (
	watchInterval = 3 * time.Second
	// The server looks at held Jobs every 15 seconds, and a person takes longer.
	heldInterval = 15 * time.Second
	watchRetries = 5

	exitWaiting     = 2
	exitInterrupted = 130
)

// exitError ends cz with a code of its own; every other error is 1.
type exitError struct {
	msg  string
	code int
}

func (e *exitError) Error() string { return e.msg }

func runWatchCmd(a *app) *cobra.Command {
	var flag string
	var exitOnWait bool
	cmd := &cobra.Command{
		Use:   "watch <number>",
		Short: "Follow a Run until it finishes",
		Long: "Print a line whenever a Job changes, until the Run finishes. The exit code is 0 for a successful Run and 1 for\n" +
			"a failed or cancelled one. A Run that waits for a person is watched until it goes on; with --exit-on-wait it\n" +
			"ends the watch with exit code 2. In a pipe the progress goes to stderr and the finished Run to stdout as JSON.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			n, err := runNumber(args[0])
			if err != nil {
				return err
			}
			creds, c, target, err := a.repoClient(flag)
			if err != nil {
				return err
			}
			w := &runWatch{app: a, out: a.stdout, url: runWebURL(creds.Host, target, n)}
			if a.jsonOut() {
				w.out = a.stderr
			}
			run, err := w.follow(cmd.Context(), c, target, n, exitOnWait)
			if err != nil {
				return err
			}
			if a.jsonOut() {
				if err := a.printJSON(run.Raw); err != nil {
					return err
				}
			}
			switch run.Status {
			case cli.RunSuccess:
				return nil
			case cli.RunWaiting:
				return &exitError{fmt.Sprintf("run #%d waits: %s", n, strings.Join(holds(run), "; ")), exitWaiting}
			case cli.RunCancelled:
				return fmt.Errorf("run #%d was cancelled", n)
			}
			return fmt.Errorf("run #%d failed", n)
		},
	}
	addRepoFlag(cmd, &flag)
	cmd.Flags().BoolVar(&exitOnWait, "exit-on-wait", false, "stop with exit code 2 when the Run waits for an approval or a timer")
	return cmd
}

type runWatch struct {
	*app
	out io.Writer
	url string

	attempt int
	// jobs and holds are what was printed last.
	jobs  map[int64]string
	holds []string
}

func (w *runWatch) follow(ctx context.Context, c *cli.Client, repo cli.Repo, number int, exitOnWait bool) (cli.Run, error) {
	clock := w.clock
	if clock == nil {
		clock = cli.SystemClock{}
	}
	failures := 0
	for {
		wait := watchInterval
		run, err := c.GetRun(ctx, repo, number)
		if err == nil {
			failures = 0
			w.report(run)
			if run.Finished() || exitOnWait && run.Status == cli.RunWaiting {
				return run, nil
			}
			if run.Status == cli.RunWaiting {
				wait = heldInterval
			}
		} else if ctx.Err() == nil {
			var ok bool
			if wait, ok = retryIn(err, failures); !ok {
				return cli.Run{}, err
			}
			if !rateLimited(err) {
				failures++
			}
		}
		if err := clock.Sleep(ctx, wait); err != nil {
			return cli.Run{}, &exitError{fmt.Sprintf("stopped watching; run #%d goes on", number), exitInterrupted}
		}
	}
}

func rateLimited(err error) bool {
	var e *cli.Error
	return errors.As(err, &e) && e.Status == http.StatusTooManyRequests
}

// retryIn reports whether the watch outlives err, and after what pause. A server being upgraded answers 502 to 504
// through its proxy or not at all.
func retryIn(err error, failures int) (time.Duration, bool) {
	var e *cli.Error
	if errors.As(err, &e) {
		switch e.Status {
		case http.StatusTooManyRequests:
			return max(e.RetryAfter, heldInterval), true
		case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		default:
			return 0, false
		}
	} else if unreachable := (*cli.UnreachableError)(nil); !errors.As(err, &unreachable) {
		return 0, false
	}
	return watchInterval * time.Duration(failures+1), failures < watchRetries
}

func (w *runWatch) report(run cli.Run) {
	if w.jobs == nil {
		_, _ = fmt.Fprintf(w.out, "Watching #%d %s\n%s\n", run.Number, runTitle(run), w.url)
	}
	if run.Attempt != w.attempt {
		if w.jobs != nil {
			_, _ = fmt.Fprintf(w.out, "Attempt %d\n", run.Attempt)
		}
		w.attempt, w.jobs = run.Attempt, map[int64]string{}
	}
	for _, j := range run.Jobs {
		if j.Status == cli.RunWaiting && !j.Held() {
			continue
		}
		line := j.Status
		if note := jobNote(j); note != "" {
			line += ": " + strings.Join(strings.Fields(note), " ")
		}
		if w.jobs[j.ID] == line {
			continue
		}
		w.jobs[j.ID] = line
		if j.FinishedAt != nil && j.StartedAt != nil {
			line += " (" + w.duration(j) + ")"
		}
		_, _ = fmt.Fprintf(w.out, "%s  %s\n", j.Name, line)
	}
	now := holds(run)
	if slices.ContainsFunc(now, func(why string) bool { return !slices.Contains(w.holds, why) }) {
		// The Jobs' own lines have given the reason already.
		if why := runHold(run); why != "" && run.WaitingFor == cli.WaitsForForkApproval {
			_, _ = fmt.Fprintf(w.out, "The run %s\n", why)
		}
		_, _ = fmt.Fprintf(w.out, "Decide in a browser: %s\n", w.url)
	}
	w.holds = now
	if run.Finished() {
		if run.Error != "" {
			_, _ = fmt.Fprintln(w.out, run.Error)
		}
		_, _ = fmt.Fprintf(w.out, "#%d %s\n", run.Number, run.Status)
	}
}
