package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
)

type Pull struct {
	Number     int    `json:"number"`
	Title      string `json:"title"`
	Body       string `json:"body"`
	State      string `json:"state"`
	HeadBranch string `json:"head_branch"`
	BaseBranch string `json:"base_branch"`
	AuthorName string `json:"author_name"`
	IsDraft    bool   `json:"is_draft"`
	CreatedAt  string `json:"created_at"`
	HeadSHA    string `json:"head_sha"`
	// HeadRepo is "owner/name" of the fork holding the head branch, empty when it is in the pull request's repository.
	HeadRepo       string `json:"head_repo"`
	HeadRepoHidden bool   `json:"head_repo_hidden"`
	Private        bool   `json:"private"`
	// MergedPulls is set on a merge of a stacked pull request: every number it merged, lowest first.
	MergedPulls []int `json:"merged_pulls"`

	Raw json.RawMessage `json:"-"`
}

type Review struct {
	AuthorName string `json:"author_name"`
	State      string `json:"state"`
	Body       string `json:"body"`

	Raw json.RawMessage `json:"-"`
}

type LineComment struct {
	AuthorName string `json:"author_name"`
	Path       string `json:"path"`
	StartLine  int    `json:"start_line"`
	Line       int    `json:"line"`
	Body       string `json:"body"`

	Raw json.RawMessage `json:"-"`
}

type CreatePull struct {
	Title string
	Body  string
	Head  string
	Base  string
	Draft bool
	// "owner/name" of the fork holding Head; empty means the pull request's own repository.
	HeadRepo string
}

const (
	ReviewApproved         = "approved"
	ReviewChangesRequested = "changes_requested"
	ReviewCommented        = "commented"
)

func pullPath(r Repo, number int) string {
	return repoPath(r) + "/pulls/" + strconv.Itoa(number)
}

// Also filters on the client, because a server from before the state parameter ignores it.
func (c *Client) ListPulls(ctx context.Context, r Repo, state string) ([]Pull, error) {
	raws, err := c.listAll(ctx, repoPath(r)+"/pulls/", stateQuery(state))
	if err != nil {
		return nil, err
	}
	out := make([]Pull, 0, len(raws))
	for _, raw := range raws {
		p, err := decodePull(raw)
		if err != nil {
			return nil, err
		}
		if state != "" && state != "all" && p.State != state {
			continue
		}
		out = append(out, p)
	}
	return out, nil
}

func (c *Client) GetPull(ctx context.Context, r Repo, number int) (Pull, error) {
	resp, err := c.Do(ctx, "GET", pullPath(r, number), nil, nil)
	if err != nil {
		return Pull{}, err
	}
	return decodePull(resp.Body)
}

func (c *Client) RevealPull(ctx context.Context, r Repo, number int) (Pull, error) {
	resp, err := c.Do(ctx, "POST", pullPath(r, number)+"/reveal", nil, nil)
	if err != nil {
		return Pull{}, err
	}
	return decodePull(resp.Body)
}

func (c *Client) ListReviews(ctx context.Context, r Repo, number int) ([]Review, error) {
	raws, err := c.listRaw(ctx, pullPath(r, number)+"/reviews")
	if err != nil {
		return nil, err
	}
	out := make([]Review, 0, len(raws))
	for _, raw := range raws {
		var v Review
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, errors.New("unexpected review in the response")
		}
		v.Raw = raw
		out = append(out, v)
	}
	return out, nil
}

func (c *Client) ListLineComments(ctx context.Context, r Repo, number int) ([]LineComment, error) {
	raws, err := c.listRaw(ctx, pullPath(r, number)+"/line_comments")
	if err != nil {
		return nil, err
	}
	out := make([]LineComment, 0, len(raws))
	for _, raw := range raws {
		var v LineComment
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, errors.New("unexpected line comment in the response")
		}
		v.Raw = raw
		out = append(out, v)
	}
	return out, nil
}

func (c *Client) listRaw(ctx context.Context, path string) ([]json.RawMessage, error) {
	resp, err := c.Do(ctx, "GET", path, nil, nil)
	if err != nil {
		return nil, err
	}
	var raws []json.RawMessage
	if err := json.Unmarshal(resp.Body, &raws); err != nil {
		return nil, errors.New("unexpected response; is this a Cloudzilla host?")
	}
	return raws, nil
}

func stateQuery(state string) url.Values {
	q := url.Values{}
	if state != "" && state != "all" {
		q.Set("state", state)
	}
	return q
}

// Stops a server that always offers a next page.
const maxListPages = 10000

// A server that sends no Link header, such as one from before paging, gives one page.
func (c *Client) listAll(ctx context.Context, path string, q url.Values) ([]json.RawMessage, error) {
	q = cloneValues(q)
	q.Set("per_page", "100")
	next := path + "?" + q.Encode()
	var all []json.RawMessage
	for range maxListPages {
		resp, err := c.Do(ctx, "GET", next, nil, nil)
		if err != nil {
			return nil, err
		}
		var page []json.RawMessage
		if err := json.Unmarshal(resp.Body, &page); err != nil {
			return nil, errors.New("unexpected response; is this a Cloudzilla host?")
		}
		all = append(all, page...)
		if next = nextLink(resp.Header); next == "" {
			return all, nil
		}
	}
	return nil, errors.New("the server kept offering more pages")
}

func cloneValues(q url.Values) url.Values {
	out := url.Values{}
	for k, v := range q {
		out[k] = v
	}
	return out
}

// "" unless the rel="next" target is a path on the same host.
func nextLink(h http.Header) string {
	for _, part := range strings.Split(h.Get("Link"), ",") {
		target, params, ok := strings.Cut(strings.TrimSpace(part), ">;")
		if ok && strings.Contains(params, `rel="next"`) && strings.HasPrefix(target, "</") && !strings.HasPrefix(target, "<//") {
			return strings.TrimPrefix(target, "<")
		}
	}
	return ""
}

func (c *Client) CreatePull(ctx context.Context, r Repo, p CreatePull) (Pull, error) {
	fields := map[string]any{
		"title": p.Title, "body": p.Body, "head_branch": p.Head, "base_branch": p.Base, "is_draft": p.Draft,
	}
	if p.HeadRepo != "" {
		fields["head_repo"] = p.HeadRepo
	}
	data, err := json.Marshal(fields)
	if err != nil {
		return Pull{}, err
	}
	resp, err := c.Do(ctx, "POST", repoPath(r)+"/pulls/", bytes.NewReader(data), jsonHeader)
	if err != nil {
		return Pull{}, err
	}
	return decodePull(resp.Body)
}

// ErrPublishUnconfirmed is a merge that would show private commits to more people.
var ErrPublishUnconfirmed = errors.New("the merge shows private commits to more people")

// MergePull merges only headSHA unless it is empty. The server then refuses a pull request with others below it in its
// Stack, because their heads aren't named. The server's 403 for a pulls:write token only names the scope, so say why it is needed.
func (c *Client) MergePull(ctx context.Context, r Repo, number int, strategy, headSHA string, publish bool) (Pull, error) {
	fields := map[string]any{"state": "merged", "merge_strategy": strategy}
	if headSHA != "" {
		fields["head_sha"], fields["stack_head_shas"] = headSHA, []string{}
	}
	if publish {
		fields["publish_private"] = true
	}
	p, err := c.patchPull(ctx, r, number, fields)
	return p, mergeError(err)
}

func mergeError(err error) error {
	var e *Error
	if errors.As(err, &e) && e.Status == http.StatusConflict && strings.Contains(e.Msg, "publish_private") {
		return ErrPublishUnconfirmed
	}
	if errors.As(err, &e) && e.Status == http.StatusForbidden && strings.Contains(e.Msg, `"repo:write"`) {
		return &Error{Status: e.Status, Msg: `forbidden: merging needs a token with the repo:write scope; pulls:write is not enough`}
	}
	return err
}

// ErrNoMergeQueue is for a pull request that merges directly.
var ErrNoMergeQueue = errors.New("the base branch has no merge queue")

type QueueEntry struct {
	Branch        string `json:"branch"`
	MergeStrategy string `json:"merge_strategy"`
	Pulls         []struct {
		Number int `json:"number"`
	} `json:"pulls"`

	Raw json.RawMessage `json:"-"`
}

// QueuePull adds a pull request to the merge queue of its base branch. An empty strategy leaves the choice to the server.
// It treats headSHA as MergePull does.
func (c *Client) QueuePull(ctx context.Context, r Repo, number int, strategy, headSHA string, publish bool) (QueueEntry, error) {
	fields := map[string]any{"merge_strategy": strategy, "publish_private": publish}
	if headSHA != "" {
		fields["head_sha"], fields["stack_head_shas"] = headSHA, []string{}
	}
	data, err := json.Marshal(fields)
	if err != nil {
		return QueueEntry{}, err
	}
	resp, err := c.Do(ctx, "POST", pullPath(r, number)+"/queue", bytes.NewReader(data), jsonHeader)
	var e *Error
	// A server from before the merge queue has no such route, and a workflow token may not use it. For a missing pull
	// request the merge says so, and it refuses a branch that has a queue.
	if errors.As(err, &e) && (e.Status == http.StatusNotFound || strings.Contains(e.Msg, "has no merge queue") ||
		strings.Contains(e.Msg, "workflow token can't use this route")) {
		return QueueEntry{}, ErrNoMergeQueue
	}
	if err != nil {
		return QueueEntry{}, mergeError(err)
	}
	var out QueueEntry
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		return QueueEntry{}, fmt.Errorf("decode merge queue entry: %w", err)
	}
	out.Raw = resp.Body
	return out, nil
}

// Refuses a pull request that is no longer open: the server would rewrite a merged one as closed.
func (c *Client) ClosePull(ctx context.Context, r Repo, number int) (Pull, error) {
	cur, err := c.GetPull(ctx, r, number)
	if err != nil {
		return Pull{}, err
	}
	if cur.State != "open" {
		return Pull{}, fmt.Errorf("#%d is already %s", number, cur.State)
	}
	return c.patchPull(ctx, r, number, map[string]any{"state": "closed"})
}

func (c *Client) patchPull(ctx context.Context, r Repo, number int, body map[string]any) (Pull, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return Pull{}, err
	}
	resp, err := c.Do(ctx, "PATCH", pullPath(r, number), bytes.NewReader(data), jsonHeader)
	if err != nil {
		return Pull{}, err
	}
	return decodePull(resp.Body)
}

func (c *Client) SubmitReview(ctx context.Context, r Repo, number int, state, body string) (Review, error) {
	data, err := json.Marshal(map[string]string{"state": state, "body": body})
	if err != nil {
		return Review{}, err
	}
	resp, err := c.Do(ctx, "POST", pullPath(r, number)+"/reviews", bytes.NewReader(data), jsonHeader)
	if err != nil {
		return Review{}, err
	}
	var v Review
	if err := json.Unmarshal(resp.Body, &v); err != nil {
		return Review{}, errors.New("unexpected response submitting the review")
	}
	v.Raw = resp.Body
	return v, nil
}

func decodePull(body []byte) (Pull, error) {
	var p Pull
	if err := json.Unmarshal(body, &p); err != nil || p.Number == 0 {
		return Pull{}, errors.New("unexpected pull request in the response; is this a Cloudzilla host?")
	}
	p.Raw = body
	return p, nil
}

func CurrentBranch(dir string) (string, error) {
	cmd := exec.Command("git", "-C", dir, "branch", "--show-current")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", errors.New("git is not installed; pass --head")
		}
		if strings.Contains(stderr.String(), "not a git repository") {
			return "", errors.New("not inside a git checkout; pass --head")
		}
		return "", fmt.Errorf("reading the current branch: %s", oneLine(stderr.String()))
	}
	b := strings.TrimSpace(string(out))
	if b == "" {
		return "", errors.New("HEAD is detached; pass --head")
	}
	return b, nil
}
