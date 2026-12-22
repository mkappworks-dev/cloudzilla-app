package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
)

var ErrUnauthorized = errors.New("the server rejected the runner token (revoked?)")

type Client struct {
	Server string
	Token  string
	HTTP   *http.Client
}

func (c *Client) do(ctx context.Context, path, token string, in, out any) (int, error) {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return 0, err
		}
		body = bytes.NewReader(b)
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: (runnerapi.MaxClaimWaitSeconds + 30) * time.Second}
	}
	return c.send(ctx, hc, path, token, "application/json", body, -1, out)
}

// length is -1 when unknown.
func (c *Client) send(ctx context.Context, hc *http.Client, path, token, contentType string, body io.Reader, length int64, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.Server, "/")+path, body)
	if err != nil {
		return 0, err
	}
	if length >= 0 {
		req.ContentLength = length
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := hc.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return resp.StatusCode, ErrUnauthorized
	case resp.StatusCode >= 300 && resp.StatusCode != http.StatusNoContent:
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return resp.StatusCode, fmt.Errorf("%s: %d %s", path, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	if out != nil && resp.StatusCode != http.StatusNoContent {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return resp.StatusCode, fmt.Errorf("%s: decode response: %w", path, err)
		}
	}
	return resp.StatusCode, nil
}

func Register(ctx context.Context, server, regToken string, req runnerapi.RegisterRequest) (*runnerapi.RegisterResponse, error) {
	var out runnerapi.RegisterResponse
	if _, err := (&Client{Server: server}).do(ctx, "/api/runner/register", regToken, req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// A nil JobSpec means none came within wait.
func (c *Client) Claim(ctx context.Context, labels []string, wait time.Duration) (*runnerapi.JobSpec, error) {
	var spec runnerapi.JobSpec
	code, err := c.do(ctx, fmt.Sprintf("/api/runner/claim?wait=%d", int(wait.Seconds())), c.Token, runnerapi.ClaimRequest{Labels: labels}, &spec)
	if err != nil || code == http.StatusNoContent {
		return nil, err
	}
	return &spec, nil
}

func (c *Client) Heartbeat(ctx context.Context, jobID int64) (bool, error) {
	var out runnerapi.HeartbeatResponse
	if _, err := c.do(ctx, fmt.Sprintf("/api/runner/jobs/%d/heartbeat", jobID), c.Token, nil, &out); err != nil {
		return false, err
	}
	return out.Continue, nil
}

func (c *Client) SetStep(ctx context.Context, jobID int64, position int, status string) error {
	_, err := c.do(ctx, fmt.Sprintf("/api/runner/jobs/%d/steps/%d", jobID, position), c.Token, runnerapi.StepRequest{Status: status}, nil)
	return err
}

func (c *Client) Finish(ctx context.Context, jobID int64, result, message string) error {
	_, err := c.do(ctx, fmt.Sprintf("/api/runner/jobs/%d/finish", jobID), c.Token, runnerapi.FinishRequest{Result: result, Message: message}, nil)
	return err
}

// The bool reports whether the server has capped the log, after which sending more is pointless.
func (c *Client) PostLog(ctx context.Context, jobID int64, token string, step, seq int, data []byte) (bool, error) {
	var out runnerapi.LogResponse
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	path := fmt.Sprintf("/api/runner/jobs/%d/log?step=%d&seq=%d", jobID, step, seq)
	if _, err := c.send(ctx, hc, path, token, "text/plain; charset=utf-8", bytes.NewReader(data), int64(len(data)), &out); err != nil {
		return false, err
	}
	return out.Truncated, nil
}

// No client timeout of its own: ctx bounds it, since a large archive on a slow link legitimately takes minutes.
func (c *Client) UploadArtifact(ctx context.Context, jobID int64, token, name string, size int64, r io.Reader) error {
	path := fmt.Sprintf("/api/runner/jobs/%d/artifacts?name=%s", jobID, url.QueryEscape(name))
	_, err := c.send(ctx, &http.Client{}, path, token, "application/zip", r, size, nil)
	return err
}
