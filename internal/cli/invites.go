package cli

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// InviteList is who sees a private branch and everything built on it.
type InviteList struct {
	ID       int64 `json:"id"`
	Branches []struct {
		Name string `json:"name"`
	} `json:"branches"`

	Raw json.RawMessage `json:"-"`
}

var ErrNoPrivateBranches = errors.New("this server has no private branches; they need Cloudzilla v0.14.0 or later")

// InviteLists lists those the user is on or manages. A server without private branches gives ErrNoPrivateBranches.
func (c *Client) InviteLists(ctx context.Context, r Repo) ([]InviteList, error) {
	resp, err := c.Do(ctx, "GET", repoPath(r)+"/invite-lists", nil, nil)
	var e *Error
	if errors.As(err, &e) && e.Status == http.StatusNotFound {
		// A repository that can't be read is a 404 too.
		if _, repoErr := c.GetRepo(ctx, r); repoErr != nil {
			return nil, repoErr
		}
		return nil, ErrNoPrivateBranches
	}
	if err != nil {
		return nil, err
	}
	var lists []InviteList
	if err := json.Unmarshal(resp.Body, &lists); err != nil {
		return nil, errors.New("unexpected invite lists in the response")
	}
	return lists, nil
}

func (c *Client) Invite(ctx context.Context, r Repo, list int64, username string) (InviteList, error) {
	return c.changeInvite(ctx, "PUT", r, list, username)
}

func (c *Client) Uninvite(ctx context.Context, r Repo, list int64, username string) (InviteList, error) {
	return c.changeInvite(ctx, "DELETE", r, list, username)
}

func (c *Client) changeInvite(ctx context.Context, method string, r Repo, list int64, username string) (InviteList, error) {
	resp, err := c.Do(ctx, method, repoPath(r)+"/invite-lists/"+strconv.FormatInt(list, 10)+"/members/"+url.PathEscape(username), nil, nil)
	if err != nil {
		return InviteList{}, err
	}
	l := InviteList{Raw: resp.Body}
	if err := json.Unmarshal(resp.Body, &l); err != nil {
		return InviteList{}, errors.New("unexpected invite list in the response")
	}
	return l, nil
}

type CreateBranch struct {
	Name string
	// From is a branch, tag or commit; empty means the default branch.
	From    string
	Private bool
}

func (c *Client) CreateBranch(ctx context.Context, r Repo, b CreateBranch) (Branch, error) {
	form := url.Values{"name": {b.Name}}
	if b.From != "" {
		form.Set("from", b.From)
	}
	if b.Private {
		// A server from before private branches ignores the field and would show the branch to everyone.
		if _, err := c.InviteLists(ctx, r); err != nil {
			return Branch{}, err
		}
		form.Set("private", "true")
	}
	resp, err := c.Do(ctx, "POST", repoPath(r)+"/branches", strings.NewReader(form.Encode()),
		http.Header{"Content-Type": {"application/x-www-form-urlencoded"}})
	if err != nil {
		return Branch{}, err
	}
	out := Branch{Raw: resp.Body}
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		return Branch{}, errors.New("unexpected branch in the response")
	}
	return out, nil
}
