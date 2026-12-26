package service

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

const (
	importUserAgent    = "Cloudzilla"
	importMaxJSONBytes = 32 << 20
	importMaxRedirects = 5
	importShortWait    = 30 * time.Second
	importTries        = 5
	importUnnamedWait  = time.Minute
	importMaxNamedWait = 24 * time.Hour
	importMaxWaits     = 20
	importReadTimeout  = 2 * time.Minute
)

var (
	ErrImportProviderUnknown    = errors.New("choose whether the source is GitHub or GitLab")
	ErrImportTokenRequired      = errors.New("enter a token: issues, pull requests, wikis, releases, discussions and packages are read with it")
	ErrImportInsecureToken      = errors.New("a token can't be sent over http://; use the source's https:// address")
	ErrImportMirrorMetadata     = errors.New("a repository that stays in sync can't also import issues, pull requests, wikis, releases, discussions or packages")
	ErrImportDiscussions        = errors.New("discussions can be imported only from GitHub")
	ErrImportPackages           = errors.New("packages can be imported only from github.com and GitLab")
	errImportPackagesRefused    = errors.New("GitHub refused to list the packages: they need a classic token with the read:packages scope")
	ErrImportSourcePath         = errors.New("enter the address of a repository, such as https://github.com/owner/name")
	errSourceGone               = errors.New("the source no longer has it")
	errImportDiscussionsRefused = errors.New("GitHub refused to list the discussions: check what the token may read, or import without them")
	errSourceTooLarge           = errors.New("the source's answer is too large")
	errSourceUnreadable         = errors.New("the source's answer isn't JSON")
	errImportTooManyRedirects   = errors.New("too many redirects")
	errImportDowngrade          = errors.New("redirected from https to http")
)

type sourceStatusError struct{ code int }

func (e *sourceStatusError) Error() string { return "the source answered " + strconv.Itoa(e.code) }

func importProviderFor(sourceURL, chosen string) (string, error) {
	u, err := url.Parse(sourceURL)
	if err != nil {
		return "", ErrImportURL
	}
	switch strings.ToLower(u.Hostname()) {
	case "github.com", "www.github.com":
		return model.ImportProviderGitHub, nil
	case "gitlab.com":
		return model.ImportProviderGitLab, nil
	}
	if chosen == model.ImportProviderGitHub || chosen == model.ImportProviderGitLab {
		return chosen, nil
	}
	return "", ErrImportProviderUnknown
}

func importTokenUser(provider string) string {
	if provider == model.ImportProviderGitLab {
		return "oauth2"
	}
	return "x-access-token"
}

func importProviderName(provider string) string {
	if provider == model.ImportProviderGitLab {
		return "GitLab"
	}
	return "GitHub"
}

func sourceRepoPath(sourceURL, provider string) (string, error) {
	u, err := url.Parse(sourceURL)
	if err != nil {
		return "", ErrImportURL
	}
	path := strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git")
	n := strings.Count(path, "/")
	if path == "" || n == 0 || (provider == model.ImportProviderGitHub && n != 1) {
		return "", ErrImportSourcePath
	}
	return path, nil
}

func sourceOrigin(sourceURL string) (*url.URL, error) {
	u, err := url.Parse(sourceURL)
	if err != nil {
		return nil, err
	}
	return &url.URL{Scheme: u.Scheme, Host: u.Host}, nil
}

func importAPIBase(sourceURL, provider string) (*url.URL, error) {
	origin, err := sourceOrigin(sourceURL)
	if err != nil {
		return nil, err
	}
	host := strings.ToLower(origin.Hostname())
	switch {
	case provider == model.ImportProviderGitLab:
		origin.Path = "/api/v4"
	case host == "github.com" || host == "www.github.com":
		origin = &url.URL{Scheme: "https", Host: "api.github.com"}
	default:
		origin.Path = "/api/v3"
	}
	return origin, nil
}

func originPort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if u.Scheme == "http" {
		return "80"
	}
	return "443"
}

func sameOrigin(u, origin *url.URL) bool {
	if !strings.EqualFold(u.Hostname(), origin.Hostname()) {
		return false
	}
	if u.Scheme == origin.Scheme {
		return originPort(u) == originPort(origin)
	}
	return origin.Scheme == "http" && u.Scheme == "https" && originPort(origin) == "80" && originPort(u) == "443"
}

type sourceClient struct {
	http     *http.Client
	base     *url.URL
	provider string
	token    importToken
	now      func() time.Time
	sleep    func(context.Context, time.Duration) error
	wait     func(ctx context.Context, until time.Time) error
	tries    int
	received int64
	// authorize replaces token, for a server that takes another credential. Like token it only reaches base's origin.
	authorize func(*http.Request)
	// from asks for the rest of a file from this byte on.
	from int64
}

func (c *sourceClient) name() string { return importProviderName(c.provider) }

func (c *sourceClient) endpoint(path string, query url.Values) string {
	u := *c.base
	u.RawPath = strings.TrimSuffix(c.base.EscapedPath(), "/") + path
	u.Path, _ = url.PathUnescape(u.RawPath)
	u.RawQuery = query.Encode()
	return u.String()
}

func (c *sourceClient) get(ctx context.Context, address string, out any) (next string, err error) {
	return c.request(ctx, http.MethodGet, address, "", nil, out)
}

func (c *sourceClient) request(ctx context.Context, method, address, accept string, body, out any) (next string, err error) {
	for tries := 1; ; tries++ {
		resp, err := c.open(ctx, method, address, accept, body)
		if err != nil {
			return "", err
		}
		raw, err := readWithin(resp.Body, importMaxJSONBytes, importReadTimeout)
		c.received += int64(len(raw))
		switch {
		case errors.Is(err, errSourceTooLarge):
			return "", err
		case ctx.Err() != nil:
			return "", context.Cause(ctx)
		case err != nil && tries == importTries:
			return "", c.unreachable()
		case err != nil:
			if err := c.sleep(ctx, time.Second<<tries); err != nil {
				return "", err
			}
			continue
		}
		if err := decodeAnswer(raw, out); err != nil {
			return "", err
		}
		return c.nextPage(resp, address)
	}
}

const importMaxPageItems = 5000

func decodeAnswer(raw []byte, out any) error { return decodeList(raw, importMaxPageItems, out) }

func decodeList(raw []byte, most int, out any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if first, err := dec.Token(); err == nil && first == json.Delim('[') {
		var item json.RawMessage
		for n := 0; dec.More(); n++ {
			if n == most {
				return errSourceTooLarge
			}
			if err := dec.Decode(&item); err != nil {
				return fmt.Errorf("%w: %w", errSourceUnreadable, err)
			}
		}
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("%w: %w", errSourceUnreadable, err)
	}
	return nil
}

func readWithin(body io.ReadCloser, limit int, d time.Duration) ([]byte, error) {
	defer func() { _ = body.Close() }()
	timer := time.AfterFunc(d, func() { _ = body.Close() })
	defer timer.Stop()
	raw, err := io.ReadAll(io.LimitReader(body, int64(limit)+1))
	if err == nil && len(raw) > limit {
		return nil, errSourceTooLarge
	}
	return raw, err
}

func (c *sourceClient) unreachable() error {
	return &importPause{msg: c.name() + " kept failing or couldn't be reached.", down: true}
}

func (c *sourceClient) nextPage(resp *http.Response, current string) (string, error) {
	next := linkNext(resp.Header.Values("Link"))
	if next == "" {
		return "", nil
	}
	u, err := resp.Request.URL.Parse(next)
	if err != nil {
		return "", fmt.Errorf("next page: %w", err)
	}
	if !sameOrigin(u, c.base) || u.String() == current {
		return "", &importPause{msg: c.name() + " named a next page that can't be followed."}
	}
	return u.String(), nil
}

func linkNext(headers []string) string {
	for _, h := range headers {
		for _, link := range strings.Split(h, ",") {
			address, params, ok := strings.Cut(link, ";")
			address = strings.TrimSpace(address)
			if ok && strings.Contains(params, `rel="next"`) && strings.HasPrefix(address, "<") && strings.HasSuffix(address, ">") {
				return address[1 : len(address)-1]
			}
		}
	}
	return ""
}

func (c *sourceClient) open(ctx context.Context, method, address, accept string, body any) (*http.Response, error) {
	u, err := url.Parse(address)
	if err != nil {
		return nil, err
	}
	tries := cmp.Or(c.tries, importTries)
	var payload []byte
	if body != nil {
		if payload, err = json.Marshal(body); err != nil {
			return nil, err
		}
	}
	for failures, limited := 0, 0; ; {
		req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		c.setHeaders(req, u, accept, body != nil)
		resp, err := c.http.Do(req)
		if err == nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return resp, nil
		}
		if ctx.Err() != nil {
			closeResponse(resp)
			return nil, context.Cause(ctx)
		}
		if err != nil {
			if permanentRequestError(err) {
				return nil, redactURL(err)
			}
		} else {
			text, _ := io.ReadAll(io.LimitReader(resp.Body, importMaxErrorBodyBytes))
			closeResponse(resp)
			if until, ok := c.rateLimit(resp, string(text), limited); ok {
				limited++
				if err := c.pauseUntil(ctx, until, limited); err != nil {
					return nil, err
				}
				continue
			}
			switch code := resp.StatusCode; {
			case code == http.StatusUnauthorized:
				return nil, &importPause{msg: c.name() + " refused the token.", token: true}
			case code == http.StatusNotFound || code == http.StatusGone:
				return nil, errSourceGone
			case code < 500:
				return nil, &sourceStatusError{code}
			}
		}
		if failures++; failures == tries {
			return nil, c.unreachable()
		}
		if err := c.sleep(ctx, time.Second<<failures); err != nil {
			return nil, err
		}
	}
}

func closeResponse(resp *http.Response) {
	if resp != nil {
		_ = resp.Body.Close()
	}
}

func permanentRequestError(err error) bool {
	var private *PrivateNetworkError
	return errors.As(err, &private) || errors.Is(err, errImportTooManyRedirects) || errors.Is(err, errImportDowngrade) || errors.Is(err, errImportRedirect)
}

func (c *sourceClient) setHeaders(req *http.Request, u *url.URL, accept string, hasBody bool) {
	req.Header.Set("User-Agent", importUserAgent)
	if accept == "" {
		accept = "application/json"
		if c.provider == model.ImportProviderGitHub {
			accept = "application/vnd.github+json"
		}
	}
	req.Header.Set("Accept", accept)
	if hasBody {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.from > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", c.from))
	}
	if !sameOrigin(u, c.base) || c.token.empty() && c.authorize == nil {
		return
	}
	if c.authorize != nil {
		c.authorize(req)
		return
	}
	if c.provider == model.ImportProviderGitLab {
		req.Header.Set("Private-Token", c.token.reveal())
	} else {
		req.Header.Set("Authorization", "Bearer "+c.token.reveal())
		req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	}
}

func (c *sourceClient) rateLimit(resp *http.Response, body string, before int) (time.Time, bool) {
	if resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusTooManyRequests {
		return time.Time{}, false
	}
	now := c.now()
	if after := resp.Header.Get("Retry-After"); after != "" {
		if secs, err := strconv.ParseInt(after, 10, 64); err == nil && secs >= 0 {
			return now.Add(time.Duration(min(secs, 1<<31)) * time.Second), true
		}
		if at, err := http.ParseTime(after); err == nil {
			return at, true
		}
	}
	prefix := "X-RateLimit-"
	if c.provider == model.ImportProviderGitLab {
		prefix = "RateLimit-"
	}
	if resp.Header.Get(prefix+"Remaining") == "0" {
		if at, err := strconv.ParseInt(resp.Header.Get(prefix+"Reset"), 10, 64); err == nil {
			return time.Unix(at, 0).Add(time.Second), true
		}
	}
	if resp.StatusCode == http.StatusForbidden && !strings.Contains(strings.ToLower(body), "rate limit") {
		return time.Time{}, false
	}
	return now.Add(importUnnamedWait << min(before, 10)), true
}

func (c *sourceClient) pauseUntil(ctx context.Context, until time.Time, n int) error {
	if n > importMaxWaits {
		return &importPause{msg: c.name() + " keeps limiting requests."}
	}
	d := min(until.Sub(c.now()), importMaxNamedWait)
	if d <= importShortWait {
		return c.sleep(ctx, max(d, time.Second))
	}
	return c.wait(ctx, c.now().Add(d))
}

func sleepFor(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}
