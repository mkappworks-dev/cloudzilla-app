package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/cli"
	"github.com/spf13/cobra"
)

func runCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{Use: "run", Short: "Work with CI Runs"}
	cmd.AddCommand(runListCmd(a), runViewCmd(a), runWatchCmd(a), runRerunCmd(a), runCancelCmd(a))
	return cmd
}

func (a *app) now() time.Time {
	if a.clock != nil {
		return a.clock.Now()
	}
	return time.Now()
}

func runNumber(arg string) (int, error) {
	n, err := strconv.Atoi(strings.TrimPrefix(arg, "#"))
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%q is not a run number", arg)
	}
	return n, nil
}

func runWebURL(host string, r cli.Repo, number int) string {
	return host + "/" + r.String() + "/actions/runs/" + strconv.Itoa(number)
}

// watchCommand repeats -R, without which the command would look at another repository.
func watchCommand(flag string, number int) string {
	cmd := "cz run watch " + strconv.Itoa(number)
	if flag != "" {
		cmd += " -R " + flag
	}
	return cmd
}

func runTitle(r cli.Run) string {
	if r.WorkflowName != "" {
		return r.WorkflowName
	}
	return r.WorkflowPath
}

func runListCmd(a *app) *cobra.Command {
	var flag string
	var f cli.RunFilter
	var limit int
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List Runs, newest first",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if limit < 1 {
				return errors.New("--limit must be at least 1")
			}
			creds, c, target, err := a.repoClient(flag)
			if err != nil {
				return err
			}
			runs, err := c.ListRuns(cmd.Context(), target, f, limit)
			if err != nil {
				return err
			}
			if a.jsonOut() {
				raws := make([]json.RawMessage, len(runs))
				for i, r := range runs {
					raws[i] = r.Raw
				}
				return a.printJSON(raws)
			}
			if len(runs) == 0 {
				_, err := fmt.Fprintln(a.stdout, "No runs")
				return err
			}
			tw := tabwriter.NewWriter(a.stdout, 0, 4, 2, ' ', 0)
			_, _ = fmt.Fprintln(tw, "NUMBER\tSTATUS\tWORKFLOW\tEVENT\tREF\tCOMMIT\tCREATED")
			for _, r := range runs {
				_, _ = fmt.Fprintf(tw, "#%d\t%s\t%s\t%s\t%s\t%s\t%s\n", r.Number, r.Status, shorten(runTitle(r), 40), r.Event, shorten(r.Ref, 40), shortSHA(r.SHA),
					r.CreatedAt.Local().Format("2006-01-02 15:04"))
			}
			if err := tw.Flush(); err != nil {
				return err
			}
			for _, r := range runs {
				if !r.Finished() && r.WaitingFor != cli.WaitsForForkApproval {
					// The list leaves out the Jobs, and one can be held while others of its Run go on.
					if full, err := c.GetRun(cmd.Context(), target, r.Number); err == nil {
						r = full
					}
				}
				if why := holds(r); len(why) > 0 {
					_, _ = fmt.Fprintf(a.stdout, "\n#%d: %s\nDecide in a browser: %s\n", r.Number, strings.Join(why, ", "), runWebURL(creds.Host, target, r.Number))
				}
			}
			return nil
		},
	}
	addRepoFlag(cmd, &flag)
	fl := cmd.Flags()
	fl.StringVarP(&f.Workflow, "workflow", "w", "", "only this Workflow file, e.g. ci.yml")
	fl.StringVarP(&f.Branch, "branch", "b", "", "only Runs of this branch")
	fl.StringVarP(&f.Status, "status", "s", "", "waiting, queued, running, success, failure or cancelled")
	fl.StringVarP(&f.Event, "event", "e", "", "push, pull_request, merge_group, schedule or manual")
	fl.IntVarP(&limit, "limit", "L", 20, "how many to list at most")
	return cmd
}

// runHold says what a waiting Run as a whole waits for, "" when it doesn't wait.
func runHold(r cli.Run) string {
	switch {
	case r.Status != cli.RunWaiting:
		return ""
	case r.WaitingFor == cli.WaitsForForkApproval:
		return "needs a writer's approval, because the pull request comes from a fork"
	}
	return "waiting at an environment"
}

// holds lists what keeps a Run or some of its Jobs from going on. Only a person signed in to the web page decides, so
// every caller prints the URL with it.
func holds(r cli.Run) []string {
	var out []string
	for _, j := range r.Jobs {
		if j.Held() {
			out = append(out, j.Name+": "+jobNote(j))
		}
	}
	if why := runHold(r); why != "" && len(out) == 0 {
		out = append(out, why)
	}
	return out
}

func jobNote(j cli.Job) string {
	if j.Message == "" && j.Held() {
		return "waiting at " + j.Environment
	}
	return j.Message
}

func runViewCmd(a *app) *cobra.Command {
	var flag, job string
	var log, logFailed bool
	cmd := &cobra.Command{
		Use:   "view <number>",
		Short: "Show a Run and its Jobs, or their logs",
		Long:  "Show a Run and its Jobs. --log and --log-failed print plain text in a pipe too; add --json for JSON.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			n, err := runNumber(args[0])
			if err != nil {
				return err
			}
			creds, c, target, err := a.repoClient(flag)
			if err != nil {
				return err
			}
			run, err := c.GetRun(cmd.Context(), target, n)
			if err != nil {
				return err
			}
			if job != "" {
				if run.Jobs, err = selectJob(run, job); err != nil {
					return err
				}
			}
			if log || logFailed {
				if logFailed {
					run.Jobs = slices.DeleteFunc(run.Jobs, func(j cli.Job) bool { return j.Status != cli.RunFailure })
				}
				return a.printLogs(cmd, c, target, run)
			}
			if a.jsonOut() {
				if job != "" {
					return a.printJSON(run.Jobs[0].Raw)
				}
				return a.printJSON(run.Raw)
			}
			return a.printRun(creds.Host, target, run)
		},
	}
	addRepoFlag(cmd, &flag)
	f := cmd.Flags()
	f.StringVarP(&job, "job", "j", "", "only this Job, by name or id")
	f.BoolVar(&log, "log", false, "print the logs")
	f.BoolVar(&logFailed, "log-failed", false, "print the logs of the failed Jobs")
	cmd.MarkFlagsMutuallyExclusive("log", "log-failed")
	return cmd
}

func selectJob(run cli.Run, want string) ([]cli.Job, error) {
	names := make([]string, len(run.Jobs))
	for i, j := range run.Jobs {
		if j.Name == want {
			return []cli.Job{j}, nil
		}
		names[i] = j.Name
	}
	for _, j := range run.Jobs {
		if strconv.FormatInt(j.ID, 10) == want {
			return []cli.Job{j}, nil
		}
	}
	return nil, fmt.Errorf("run #%d has no job %q; it has: %s", run.Number, want, strings.Join(names, ", "))
}

func (a *app) printRun(host string, repo cli.Repo, r cli.Run) error {
	w := a.stdout
	_, _ = fmt.Fprintf(w, "#%d %s\n", r.Number, runTitle(r))
	_, _ = fmt.Fprintf(w, "%s · %s on %s at %s", r.Status, r.Event, r.Ref, shortSHA(r.SHA))
	if r.Attempt > 1 {
		_, _ = fmt.Fprintf(w, " · attempt %d", r.Attempt)
	}
	_, _ = fmt.Fprintf(w, "\n%s\n", runWebURL(host, repo, r.Number))
	if r.Error != "" {
		_, _ = fmt.Fprintf(w, "\n%s\n", r.Error)
	}
	if len(r.Jobs) > 0 {
		_, _ = fmt.Fprintln(w)
		tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "JOB\tSTATUS\tDURATION\tID\tNOTE")
		for _, j := range r.Jobs {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\n", j.Name, j.Status, a.duration(j), j.ID, strings.Join(strings.Fields(jobNote(j)), " "))
		}
		if err := tw.Flush(); err != nil {
			return err
		}
	}
	if why := holds(r); len(why) > 0 {
		_, _ = fmt.Fprintf(w, "\n%s\nDecide in a browser: %s\n", strings.Join(why, "\n"), runWebURL(host, repo, r.Number))
	}
	return nil
}

func (a *app) duration(j cli.Job) string {
	if j.StartedAt == nil {
		return "-"
	}
	end := a.now()
	if j.FinishedAt != nil {
		end = *j.FinishedAt
	}
	return max(end.Sub(*j.StartedAt), 0).Round(time.Second).String()
}

type jobLog struct {
	ID     int64    `json:"id"`
	Name   string   `json:"name"`
	Status string   `json:"status"`
	Lines  []string `json:"lines"`
}

// printLogs prints text in a pipe too, unlike every other command: a log is there to be searched.
func (a *app) printLogs(cmd *cobra.Command, c *cli.Client, repo cli.Repo, run cli.Run) error {
	if a.jsonFlag {
		logs := make([]jobLog, len(run.Jobs))
		for i, j := range run.Jobs {
			logs[i] = jobLog{ID: j.ID, Name: j.Name, Status: j.Status, Lines: []string{}}
			if err := c.JobLog(cmd.Context(), repo, run.Number, j.ID, func(line string) error {
				logs[i].Lines = append(logs[i].Lines, line)
				return nil
			}); err != nil {
				return err
			}
		}
		return a.printJSON(logs)
	}
	if len(run.Jobs) == 0 {
		_, _ = fmt.Fprintln(a.stderr, "No logs to print")
		return nil
	}
	w := bufio.NewWriter(a.stdout)
	for i, j := range run.Jobs {
		if len(run.Jobs) > 1 {
			if i > 0 {
				_, _ = fmt.Fprintln(w)
			}
			_, _ = fmt.Fprintf(w, "==> %s (%s) <==\n", safeLine(j.Name), j.Status)
		}
		err := c.JobLog(cmd.Context(), repo, run.Number, j.ID, func(line string) error {
			_, err := io.WriteString(w, safeLine(line)+"\n")
			return err
		})
		if flushErr := w.Flush(); err == nil {
			err = flushErr
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func runRerunCmd(a *app) *cobra.Command {
	var flag string
	var failed bool
	cmd := &cobra.Command{
		Use:   "rerun <number>",
		Short: "Re-run a finished Run (needs a token with repo:write)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			n, err := runNumber(args[0])
			if err != nil {
				return err
			}
			creds, c, target, err := a.repoClient(flag)
			if err != nil {
				return err
			}
			run, err := c.RerunRun(cmd.Context(), target, n, failed)
			if err != nil {
				return err
			}
			if a.jsonOut() {
				return a.printJSON(run.Raw)
			}
			_, err = fmt.Fprintf(a.stdout, "Re-running #%d, attempt %d\n%s\nFollow it with `%s`\n", run.Number, run.Attempt, runWebURL(creds.Host, target, run.Number), watchCommand(flag, run.Number))
			return err
		},
	}
	addRepoFlag(cmd, &flag)
	cmd.Flags().BoolVar(&failed, "failed", false, "only the Jobs that failed")
	return cmd
}

func runCancelCmd(a *app) *cobra.Command {
	var flag string
	cmd := &cobra.Command{
		Use:   "cancel <number>",
		Short: "Cancel a Run that hasn't finished (needs a token with repo:write)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			n, err := runNumber(args[0])
			if err != nil {
				return err
			}
			_, c, target, err := a.repoClient(flag)
			if err != nil {
				return err
			}
			run, err := c.CancelRun(cmd.Context(), target, n)
			if err != nil {
				return err
			}
			if a.jsonOut() {
				return a.printJSON(run.Raw)
			}
			_, err = fmt.Fprintf(a.stdout, "Cancelled #%d\n", run.Number)
			return err
		},
	}
	addRepoFlag(cmd, &flag)
	return cmd
}
