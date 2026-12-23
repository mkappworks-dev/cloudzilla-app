package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
)

// Stack is a chain of open pull requests, each based on the head branch of the one below; Members run lowest first.
type Stack struct {
	Members []StackMember `json:"members"`
}

type StackMember struct {
	Number        int    `json:"number"`
	Head          string `json:"head"`
	Base          string `json:"base"`
	NeedsRestack  bool   `json:"needs_restack"`
	RestackReason string `json:"restack_reason"`
}

// PullStack returns the Stack a pull request is in; one that is in none gives an empty Stack.
func (c *Client) PullStack(ctx context.Context, r Repo, number int) (Stack, error) {
	resp, err := c.Do(ctx, "GET", pullPath(r, number)+"/stack", nil, nil)
	var e *Error
	if errors.As(err, &e) && e.Status == http.StatusNotFound {
		return Stack{}, nil
	}
	if err != nil {
		return Stack{}, err
	}
	return decodeStack(resp.Body)
}

// SubmitStack links pull requests, given lowest first, into a Stack or adds the new ones on top of theirs.
func (c *Client) SubmitStack(ctx context.Context, r Repo, numbers []int) (Stack, error) {
	data, err := json.Marshal(map[string][]int{"pulls": numbers})
	if err != nil {
		return Stack{}, err
	}
	resp, err := c.Do(ctx, "POST", repoPath(r)+"/stacks", bytes.NewReader(data), jsonHeader)
	if err != nil {
		return Stack{}, err
	}
	return decodeStack(resp.Body)
}

func decodeStack(body []byte) (Stack, error) {
	var st Stack
	if err := json.Unmarshal(body, &st); err != nil {
		return Stack{}, errors.New("unexpected stack in the response; is this a Cloudzilla host?")
	}
	return st, nil
}

// CommitChecks is the combined state of a commit's checks, "" when it has none.
func (c *Client) CommitChecks(ctx context.Context, r Repo, sha string) (string, error) {
	resp, err := c.Do(ctx, "GET", repoPath(r)+"/commits/"+url.PathEscape(sha)+"/status", nil, nil)
	if err != nil {
		return "", err
	}
	var v struct {
		State    string            `json:"state"`
		Statuses []json.RawMessage `json:"statuses"`
	}
	if err := json.Unmarshal(resp.Body, &v); err != nil {
		return "", errors.New("unexpected commit status in the response")
	}
	if len(v.Statuses) == 0 {
		return "", nil
	}
	return v.State, nil
}
