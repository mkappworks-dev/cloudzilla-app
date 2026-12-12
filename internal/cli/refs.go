package cli

import (
	"context"
	"encoding/json"
	"net/url"
)

// Branch holds the fields the table shows; Raw is the server's JSON for --json.
type Branch struct {
	Name      string `json:"name"`
	SHA       string `json:"sha"`
	Default   bool   `json:"default"`
	Protected bool   `json:"protected"`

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
