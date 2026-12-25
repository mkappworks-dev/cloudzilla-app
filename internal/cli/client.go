// Package cli must not import internal/store or internal/service; a test enforces that.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	maxBody      = 32 << 20
	maxErrorBody = 64 << 10
)

const apiPrefix = "/api/v1/"

type Client struct {
	Host  string
	Token string
	HTTP  *http.Client

	// seenV1 spares the lacksV1 probe once the server has answered on /api/v1.
	seenV1 bool
}

type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

type User struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
}

type Error struct {
	Status int
	Msg    string
	// RetryAfter is the wait a 429 asks for, zero when it names none.
	RetryAfter time.Duration
}

func (e *Error) Error() string { return e.Msg }

// UnreachableError is a request that got no answer, or half of one.
type UnreachableError struct{ msg string }

func (e *UnreachableError) Error() string { return e.msg }

// NoV1Error is not an *Error with status 404: callers read that one as "no such object".
type NoV1Error struct{ Host string }

func (e *NoV1Error) Error() string {
	return e.Host + " has no /api/v1: it is older than Cloudzilla v0.12.0, or not a Cloudzilla server; upgrade the server or use an older cz"
}

func NormalizeHost(h string) string {
	h = strings.TrimRight(strings.TrimSpace(h), "/")
	if h != "" && !strings.Contains(h, "://") {
		h = "https://" + h
	}
	return h
}

// Never follows redirects: a bad token on a page route redirects to an HTML login, and the Authorization header must
// not travel further.
func (c *Client) Do(ctx context.Context, method, path string, body io.Reader, header http.Header) (*Response, error) {
	req, err := c.newRequest(ctx, method, path, body, header)
	if err != nil {
		return nil, err
	}
	res, err := c.send(c.httpClient(), req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	if err != nil {
		return nil, &UnreachableError{"reading response: " + oneLine(err.Error())}
	}
	resp := &Response{Status: res.StatusCode, Header: res.Header, Body: data}
	return resp, c.checkStatus(ctx, path, res, data)
}

// Stream is Do for a body too large for Do's timeout and for memory. size is the length of body. The caller closes the
// response's body, which is nil after an error.
func (c *Client) Stream(ctx context.Context, method, path string, body io.Reader, size int64, header http.Header) (*http.Response, error) {
	req, err := c.newRequest(ctx, method, path, body, header)
	if err != nil {
		return nil, err
	}
	req.ContentLength = size
	hc := c.httpClient()
	hc.Timeout = 0
	res, err := c.send(hc, req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode < 300 {
		return res, c.checkStatus(ctx, path, res, nil)
	}
	defer func() { _ = res.Body.Close() }()
	data, _ := io.ReadAll(io.LimitReader(res.Body, maxErrorBody))
	return nil, c.checkStatus(ctx, path, res, data)
}

func (c *Client) newRequest(ctx context.Context, method, path string, body io.Reader, header http.Header) (*http.Request, error) {
	if !strings.HasPrefix(path, "/") {
		return nil, fmt.Errorf("path %q must start with /", path)
	}
	req, err := http.NewRequestWithContext(ctx, strings.ToUpper(method), NormalizeHost(c.Host)+path, body)
	if err != nil {
		return nil, fmt.Errorf("bad request: %s", oneLine(err.Error()))
	}
	for k, v := range header {
		req.Header[k] = v
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "cz")
	req.Header.Set("Authorization", "Bearer "+c.Token)
	return req, nil
}

func (c *Client) send(hc *http.Client, req *http.Request) (*http.Response, error) {
	res, err := hc.Do(req)
	if err != nil {
		return nil, &UnreachableError{fmt.Sprintf("cannot reach %s: %s", NormalizeHost(c.Host), oneLine(unwrapURLError(err)))}
	}
	return res, nil
}

func (c *Client) checkStatus(ctx context.Context, path string, res *http.Response, data []byte) error {
	if res.StatusCode >= 300 {
		if res.StatusCode == http.StatusNotFound && strings.HasPrefix(path, apiPrefix) && c.lacksV1(ctx) {
			return &NoV1Error{Host: NormalizeHost(c.Host)}
		}
		return mapStatus(res, data)
	}
	c.seenV1 = c.seenV1 || strings.HasPrefix(path, apiPrefix)
	return nil
}

func (c *Client) httpClient() *http.Client {
	hc := http.Client{Timeout: 30 * time.Second}
	if c.HTTP != nil {
		hc = *c.HTTP
	}
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &hc
}

// lacksV1 tells a server from before /api/v1 apart from one that answered 404 for a missing repository. Signed out,
// /api/v1/user is a 401 on any server that has it. Anything but a 404 is inconclusive and leaves the first error alone.
func (c *Client) lacksV1(ctx context.Context) bool {
	if c.seenV1 {
		return false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, NormalizeHost(c.Host)+apiPrefix+"user", nil)
	if err != nil {
		return false
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "cz")
	res, err := c.httpClient().Do(req)
	if err != nil {
		return false
	}
	_ = res.Body.Close()
	c.seenV1 = res.StatusCode == http.StatusOK || res.StatusCode == http.StatusUnauthorized
	return res.StatusCode == http.StatusNotFound
}

func (c *Client) CurrentUser(ctx context.Context) (User, error) {
	resp, err := c.Do(ctx, "GET", "/api/v1/user", nil, nil)
	if err != nil {
		return User{}, err
	}
	var u User
	if err := json.Unmarshal(resp.Body, &u); err != nil || u.Username == "" {
		return User{}, errors.New("unexpected response from /api/v1/user; is this a Cloudzilla host?")
	}
	return u, nil
}

var scopeParam = regexp.MustCompile(`scope="([^"]*)"`)

func mapStatus(res *http.Response, body []byte) error {
	status := res.StatusCode
	switch {
	case status >= 300 && status < 400:
		return &Error{Status: status, Msg: fmt.Sprintf("unexpected redirect (%d) to %s", status, oneLine(res.Header.Get("Location")))}
	case status == http.StatusUnauthorized:
		return &Error{Status: status, Msg: "unauthorized: token missing, invalid or expired; run `cz auth login`"}
	case status == http.StatusForbidden && strings.Contains(res.Header.Get("WWW-Authenticate"), "insufficient_scope"):
		if m := scopeParam.FindStringSubmatch(res.Header.Get("WWW-Authenticate")); m != nil && m[1] != "" {
			return &Error{Status: status, Msg: fmt.Sprintf("forbidden: token lacks scope %q; create a token with it", m[1])}
		}
		return &Error{Status: status, Msg: "forbidden: no token scope allows this request"}
	case status == http.StatusTooManyRequests:
		msg := "rate limited"
		d, ok := retryAfter(res.Header.Get("Retry-After"))
		if ok {
			msg += fmt.Sprintf("; retry in %s", d.Round(time.Second))
		}
		return &Error{Status: status, Msg: msg, RetryAfter: d}
	}
	return &Error{Status: status, Msg: fmt.Sprintf("HTTP %d: %s", status, errorText(res, body))}
}

func retryAfter(v string) (time.Duration, bool) {
	if secs, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && secs >= 0 {
		return time.Duration(secs) * time.Second, true
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(time.Until(t), 0), true
	}
	return 0, false
}

func errorText(res *http.Response, body []byte) string {
	var j struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &j) == nil && j.Error != "" {
		return oneLine(j.Error)
	}
	if t := oneLine(string(body)); t != "" && !strings.HasPrefix(t, "<") {
		return truncate(t, 200)
	}
	return strings.ToLower(http.StatusText(res.StatusCode))
}

func unwrapURLError(err error) string {
	var ue interface{ Unwrap() error }
	if errors.As(err, &ue) && ue.Unwrap() != nil {
		return ue.Unwrap().Error()
	}
	return err.Error()
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
