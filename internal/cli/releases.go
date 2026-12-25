package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"time"
)

type Release struct {
	ID           int64      `json:"id"`
	TagName      string     `json:"tag_name"`
	Name         string     `json:"name"`
	IsPrerelease bool       `json:"is_prerelease"`
	IsDraft      bool       `json:"is_draft"`
	CreatedAt    time.Time  `json:"created_at"`
	PublishedAt  *time.Time `json:"published_at"`
	Assets       []Asset    `json:"assets"`

	Raw json.RawMessage `json:"-"`
}

type Asset struct {
	Name        string `json:"name"`
	Size        int64  `json:"size"`
	SHA256      string `json:"sha256"`
	DownloadURL string `json:"download_url"`

	Raw json.RawMessage `json:"-"`
}

type CreateRelease struct {
	TagName      string `json:"tag_name"`
	Target       string `json:"target,omitempty"`
	Name         string `json:"name"`
	Body         string `json:"body"`
	IsPrerelease bool   `json:"is_prerelease"`
	IsDraft      bool   `json:"is_draft"`
}

func releasesPath(r Repo) string { return repoPath(r) + "/releases" }

func releasePath(r Repo, id int64) string { return releasesPath(r) + "/" + strconv.FormatInt(id, 10) }

func (c *Client) ListReleases(ctx context.Context, r Repo) ([]Release, error) {
	raws, err := c.listRaw(ctx, releasesPath(r))
	if err != nil {
		return nil, err
	}
	out := make([]Release, 0, len(raws))
	for _, raw := range raws {
		rel, err := decodeRelease(raw)
		if err != nil {
			return nil, err
		}
		out = append(out, rel)
	}
	return out, nil
}

// ReleaseByTag looks through the list, which has no filter by tag but holds the drafts a writer may see.
func (c *Client) ReleaseByTag(ctx context.Context, r Repo, tag string) (Release, error) {
	all, err := c.ListReleases(ctx, r)
	if err != nil {
		return Release{}, err
	}
	for _, rel := range all {
		if rel.TagName == tag {
			return rel, nil
		}
	}
	return Release{}, fmt.Errorf("no release for the tag %q", tag)
}

// LatestRelease reports false when the repository has none.
func (c *Client) LatestRelease(ctx context.Context, r Repo) (Release, bool, error) {
	rel, err := c.releaseCall(ctx, http.MethodGet, releasesPath(r)+"/latest", nil)
	var e *Error
	if errors.As(err, &e) && e.Status == http.StatusNotFound {
		return Release{}, false, nil
	}
	return rel, err == nil, err
}

func (c *Client) GetRelease(ctx context.Context, r Repo, id int64) (Release, error) {
	return c.releaseCall(ctx, http.MethodGet, releasePath(r, id), nil)
}

func (c *Client) CreateRelease(ctx context.Context, r Repo, p CreateRelease) (Release, error) {
	return c.releaseCall(ctx, http.MethodPost, releasesPath(r), p)
}

func (c *Client) PublishRelease(ctx context.Context, r Repo, id int64) (Release, error) {
	return c.releaseCall(ctx, http.MethodPatch, releasePath(r, id)+"/publish", struct{}{})
}

func (c *Client) releaseCall(ctx context.Context, method, path string, body any) (Release, error) {
	var data []byte
	var header http.Header
	if body != nil {
		var err error
		if data, err = json.Marshal(body); err != nil {
			return Release{}, err
		}
		header = jsonHeader
	}
	resp, err := c.Do(ctx, method, path, bytes.NewReader(data), header)
	if err != nil {
		return Release{}, err
	}
	return decodeRelease(resp.Body)
}

func decodeRelease(raw []byte) (Release, error) {
	var rel Release
	if err := json.Unmarshal(raw, &rel); err != nil || rel.ID == 0 {
		return Release{}, errors.New("unexpected release in the response; is this a Cloudzilla host?")
	}
	rel.Raw = raw
	return rel, nil
}

// UploadAsset sends size bytes of file. The server may store it under a cleaned name, which the answer has.
func (c *Client) UploadAsset(ctx context.Context, r Repo, releaseID int64, name string, file io.Reader, size int64) (Asset, error) {
	var form bytes.Buffer
	mw := multipart.NewWriter(&form)
	if _, err := mw.CreateFormFile("file", name); err != nil {
		return Asset{}, err
	}
	head := bytes.Clone(form.Bytes())
	form.Reset()
	if err := mw.Close(); err != nil {
		return Asset{}, err
	}
	body := io.MultiReader(bytes.NewReader(head), file, bytes.NewReader(form.Bytes()))
	header := http.Header{
		"Content-Type": {mw.FormDataContentType()},
		// A refusal that needs no look at the file comes before it is sent.
		"Expect": {"100-continue"},
	}
	res, err := c.Stream(ctx, http.MethodPost, releasePath(r, releaseID)+"/assets", body, int64(len(head))+size+int64(form.Len()), header)
	if err != nil {
		return Asset{}, err
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxErrorBody))
	if err != nil {
		return Asset{}, &UnreachableError{"reading response: " + oneLine(err.Error())}
	}
	var a Asset
	if err := json.Unmarshal(data, &a); err != nil || a.Name == "" {
		return Asset{}, errors.New("unexpected response uploading the file")
	}
	a.Raw = data
	return a, nil
}

// OpenAsset starts the download of a. The caller closes it and checks its length and SHA-256.
func (c *Client) OpenAsset(ctx context.Context, a Asset) (io.ReadCloser, error) {
	res, err := c.Stream(ctx, http.MethodGet, a.DownloadURL, nil, 0, nil)
	if err != nil {
		return nil, err
	}
	return res.Body, nil
}
