package cli

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
)

type Branch struct {
	Name      string `json:"name"`
	SHA       string `json:"sha"`
	Default   bool   `json:"default"`
	Protected bool   `json:"protected"`
	Private   bool   `json:"private"`
	// InviteListID is 0 for a visible branch.
	InviteListID int64 `json:"invite_list_id"`

	Raw json.RawMessage `json:"-"`
}

type Tag struct {
	Name string `json:"name"`
	SHA  string `json:"sha"`

	Raw json.RawMessage `json:"-"`
}

func (c *Client) ListBranches(ctx context.Context, r Repo) ([]Branch, error) {
	return listDecoded[Branch](ctx, c, repoPath(r)+"/branches", func(b *Branch, raw json.RawMessage) { b.Raw = raw })
}

func (c *Client) GetBranch(ctx context.Context, r Repo, name string) (Branch, error) {
	parts := strings.Split(name, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	resp, err := c.Do(ctx, "GET", repoPath(r)+"/branches/"+strings.Join(parts, "/"), nil, nil)
	if err != nil {
		return Branch{}, err
	}
	b := Branch{Raw: resp.Body}
	if err := json.Unmarshal(resp.Body, &b); err != nil || b.Name == "" {
		return Branch{}, errors.New("unexpected branch in the response")
	}
	return b, nil
}

func (c *Client) ListTags(ctx context.Context, r Repo) ([]Tag, error) {
	return listDecoded[Tag](ctx, c, repoPath(r)+"/tags", func(t *Tag, raw json.RawMessage) { t.Raw = raw })
}

func listDecoded[T any](ctx context.Context, c *Client, path string, keepRaw func(*T, json.RawMessage)) ([]T, error) {
	raws, err := c.listAll(ctx, path, url.Values{})
	if err != nil {
		return nil, err
	}
	out := make([]T, 0, len(raws))
	for _, raw := range raws {
		var v T
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		keepRaw(&v, raw)
		out = append(out, v)
	}
	return out, nil
}
