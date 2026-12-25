package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	RunWaiting   = "waiting"
	RunSuccess   = "success"
	RunFailure   = "failure"
	RunCancelled = "cancelled"

	WaitsForForkApproval = "fork_approval"
)

type Run struct {
	Number       int    `json:"number"`
	WorkflowPath string `json:"workflow_path"`
	WorkflowName string `json:"workflow_name"`
	Event        string `json:"event"`
	Ref          string `json:"ref"`
	SHA          string `json:"sha"`
	Status       string `json:"status"`
	// WaitingFor is set on a Run that waits as a whole. A held Job of a running one shows only in Jobs.
	WaitingFor string     `json:"waiting_for"`
	Attempt    int        `json:"attempt"`
	Error      string     `json:"error"`
	CreatedAt  time.Time  `json:"created_at"`
	StartedAt  *time.Time `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`
	Jobs       []Job      `json:"jobs"`

	Raw json.RawMessage `json:"-"`
}

type Job struct {
	ID          int64      `json:"id"`
	Name        string     `json:"name"`
	Status      string     `json:"status"`
	Message     string     `json:"message"`
	Environment string     `json:"environment"`
	StartedAt   *time.Time `json:"started_at"`
	FinishedAt  *time.Time `json:"finished_at"`
}

// Held reports whether the Job waits at an environment, and not for another Job.
func (j Job) Held() bool { return j.Status == RunWaiting && j.Environment != "" }

func (r Run) Finished() bool {
	return r.Status == RunSuccess || r.Status == RunFailure || r.Status == RunCancelled
}

type RunFilter struct {
	// Workflow is a file name or a path.
	Workflow, Branch, Status, Event string
}

const (
	workflowDir  = ".cloudzilla/workflows/"
	maxRunsPage  = 100
	maxLogWindow = 5000
)

func runsPath(r Repo) string { return repoPath(r) + "/actions/runs" }

func runPath(r Repo, number int) string { return runsPath(r) + "/" + strconv.Itoa(number) }

func (c *Client) ListRuns(ctx context.Context, r Repo, f RunFilter, limit int) ([]Run, error) {
	if f.Workflow != "" && !strings.Contains(f.Workflow, "/") {
		f.Workflow = workflowDir + f.Workflow
	}
	q := url.Values{"per_page": {strconv.Itoa(min(limit, maxRunsPage))}}
	for k, v := range map[string]string{"workflow": f.Workflow, "branch": f.Branch, "status": f.Status, "event": f.Event} {
		if v != "" {
			q.Set(k, v)
		}
	}
	runs := []Run{}
	for page := 1; ; page++ {
		q.Set("page", strconv.Itoa(page))
		resp, err := c.Do(ctx, "GET", runsPath(r)+"?"+q.Encode(), nil, nil)
		if err != nil {
			return nil, err
		}
		var body struct {
			Runs    []json.RawMessage `json:"runs"`
			HasMore bool              `json:"has_more"`
		}
		if err := json.Unmarshal(resp.Body, &body); err != nil {
			return nil, errors.New("unexpected response listing runs; is this a Cloudzilla host?")
		}
		for _, raw := range body.Runs {
			run, err := decodeRun(raw)
			if err != nil {
				return nil, err
			}
			// A Run created meanwhile pushes one already listed onto the next page.
			if len(runs) > 0 && run.Number >= runs[len(runs)-1].Number {
				continue
			}
			if runs = append(runs, run); len(runs) == limit {
				return runs, nil
			}
		}
		if !body.HasMore || len(body.Runs) == 0 {
			return runs, nil
		}
	}
}

func (c *Client) GetRun(ctx context.Context, r Repo, number int) (Run, error) {
	return c.runCall(ctx, http.MethodGet, runPath(r, number), nil)
}

func (c *Client) CancelRun(ctx context.Context, r Repo, number int) (Run, error) {
	return c.runCall(ctx, http.MethodPost, runPath(r, number)+"/cancel", struct{}{})
}

func (c *Client) RerunRun(ctx context.Context, r Repo, number int, failedOnly bool) (Run, error) {
	return c.runCall(ctx, http.MethodPost, runPath(r, number)+"/rerun", map[string]bool{"failed_only": failedOnly})
}

func (c *Client) runCall(ctx context.Context, method, path string, body any) (Run, error) {
	var data []byte
	var header http.Header
	if body != nil {
		var err error
		if data, err = json.Marshal(body); err != nil {
			return Run{}, err
		}
		header = jsonHeader
	}
	resp, err := c.Do(ctx, method, path, bytes.NewReader(data), header)
	if err != nil {
		return Run{}, err
	}
	return decodeRun(resp.Body)
}

func decodeRun(raw []byte) (Run, error) {
	var run Run
	if err := json.Unmarshal(raw, &run); err != nil || run.Number == 0 {
		return Run{}, errors.New("unexpected run in the response; is this a Cloudzilla host?")
	}
	run.Raw = raw
	return run, nil
}

// JobLog calls each for every line the Job has logged so far.
func (c *Client) JobLog(ctx context.Context, r Repo, number int, jobID int64, each func(line string) error) error {
	path := runPath(r, number) + "/jobs/" + strconv.FormatInt(jobID, 10) + "/logs?limit=" + strconv.Itoa(maxLogWindow) + "&offset="
	for offset := 0; ; {
		resp, err := c.Do(ctx, "GET", path+strconv.Itoa(offset), nil, nil)
		if err != nil {
			return err
		}
		var page struct {
			Lines      []string `json:"lines"`
			NextOffset int      `json:"next_offset"`
			TotalLines int      `json:"total_lines"`
		}
		if err := json.Unmarshal(resp.Body, &page); err != nil {
			return errors.New("unexpected response reading a log")
		}
		for _, line := range page.Lines {
			if err := each(line); err != nil {
				return err
			}
		}
		if page.NextOffset >= page.TotalLines {
			return nil
		}
		if page.NextOffset <= offset {
			return fmt.Errorf("the log has %d lines, but the server no longer keeps those from %d on", page.TotalLines, offset+1)
		}
		offset = page.NextOffset
	}
}

// DispatchWorkflow sends inputs as strings: the server types them by the Workflow's declaration, and a guess here would
// turn a version 007 into 7.
func (c *Client) DispatchWorkflow(ctx context.Context, r Repo, file, ref string, inputs map[string]string) (Run, error) {
	return c.runCall(ctx, http.MethodPost, repoPath(r)+"/actions/dispatch",
		map[string]any{"workflow": strings.TrimPrefix(file, workflowDir), "ref": ref, "inputs": inputs})
}
