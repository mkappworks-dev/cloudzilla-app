package service

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	registryMaxSignInBytes = 1 << 20
	// The default of the token spec for an answer that names no lifetime.
	registryTokenLife = time.Minute
	registryTokenEdge = 15 * time.Second
	registryAccept    = mediaTypeOCIIndex + ", " + mediaTypeDockerList + ", " + mediaTypeOCIManifest + ", " + mediaTypeDockerManifest
)

var (
	errRegistryManifest = errors.New("the registry's answer isn't the manifest that was asked for")
	errLayerTooLong     = errors.New("the layer is longer than its manifest says")
)

// registryAccess names both servers. signIn is built from the job, never from an answer: it is the one address besides
// the API that gets the person's token, and a registry's WWW-Authenticate header could name any.
type registryAccess struct {
	base, signIn  *url.URL
	service, user string
}

// registryPuller reads one image. The registry sees only the short-lived token that the sign-in answers.
type registryPuller struct {
	api    *sourceClient
	access registryAccess
	image  string

	bearer  string
	expires time.Time
}

func newRegistryPuller(api *sourceClient, access registryAccess, image string) *registryPuller {
	return &registryPuller{api: api, access: access, image: image}
}

func (p *registryPuller) client(base *url.URL, authorize func(*http.Request)) *sourceClient {
	c := *p.api
	c.base, c.token, c.authorize = base, importToken{}, authorize
	return &c
}

// Each server gets a guard of its own, so that no context allows a token to more than one origin.
func registryGuard(ctx context.Context, origin *url.URL, noRedirects bool) context.Context {
	guard := &importGuard{maxErrorBytes: importMaxErrorBodyBytes, tokenOrigins: []*url.URL{origin}, noRedirects: noRedirects}
	if outer := importGuardFrom(ctx); outer != nil {
		guard.allowLocal = outer.allowLocal
	}
	return withImportGuard(ctx, guard)
}

func (p *registryPuller) signIn(ctx context.Context) error {
	if p.bearer != "" && p.api.now().Add(registryTokenEdge).Before(p.expires) {
		return nil
	}
	p.bearer = ""
	address := *p.access.signIn
	address.RawQuery = url.Values{"service": {p.access.service}, "scope": {"repository:" + p.image + ":pull"}}.Encode()
	c := p.client(p.access.signIn, func(req *http.Request) { req.SetBasicAuth(p.access.user, p.api.token.reveal()) })
	resp, err := c.open(registryGuard(ctx, p.access.signIn, true), http.MethodGet, address.String(), "application/json", nil)
	if err != nil {
		return refusedToken(err)
	}
	raw, err := readWithin(resp.Body, registryMaxSignInBytes, importReadTimeout)
	if err != nil {
		return err
	}
	var answer struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(raw, &answer); err != nil {
		return errSourceUnreadable
	}
	life := time.Duration(min(max(answer.ExpiresIn, 0), 3600)) * time.Second
	p.bearer, p.expires = cmp.Or(answer.Token, answer.AccessToken), p.api.now().Add(cmp.Or(life, registryTokenLife))
	if p.bearer == "" {
		return errSourceUnreadable
	}
	return nil
}

// The person's token passed the check already, so a 401 is about this image and not a reason to pause the job.
func refusedToken(err error) error {
	var pause *importPause
	if errors.As(err, &pause) && pause.token {
		return &sourceStatusError{http.StatusUnauthorized}
	}
	return err
}

func (p *registryPuller) open(ctx context.Context, path, accept string, tries int, from int64) (*http.Response, error) {
	address := *p.access.base
	address.Path = "/v2/" + p.image + path
	for again := false; ; again = true {
		if err := p.signIn(ctx); err != nil {
			return nil, err
		}
		c := p.client(p.access.base, func(req *http.Request) { req.Header.Set("Authorization", "Bearer "+p.bearer) })
		c.tries, c.from = tries, from
		resp, err := c.open(registryGuard(ctx, p.access.base, false), http.MethodGet, address.String(), accept, nil)
		if err = refusedToken(err); err == nil {
			return resp, nil
		}
		var status *sourceStatusError
		if again || !errors.As(err, &status) || status.code != http.StatusUnauthorized {
			return nil, err
		}
		p.bearer = ""
	}
}

func (p *registryPuller) manifest(ctx context.Context, ref string) (mediaType string, content []byte, err error) {
	resp, err := p.open(ctx, "/manifests/"+ref, registryAccept, 0, 0)
	if err != nil {
		return "", nil, err
	}
	content, err = readWithin(resp.Body, maxManifestBytes, importReadTimeout)
	if err != nil {
		if ctx.Err() != nil {
			err = context.Cause(ctx)
		} else if !errors.Is(err, errSourceTooLarge) {
			err = errors.Join(errSourceRead, err)
		}
		return "", nil, err
	}
	digest := sha256Digest(content)
	named := resp.Header.Get("Docker-Content-Digest")
	if strings.Contains(ref, ":") && ref != digest || ValidBlobDigest(named) && named != digest {
		return "", nil, errRegistryManifest
	}
	mediaType, _, _ = strings.Cut(resp.Header.Get("Content-Type"), ";")
	return strings.TrimSpace(mediaType), content, nil
}

// layer writes exactly size bytes to f, which is empty. It doesn't check the digest.
func (p *registryPuller) layer(ctx context.Context, digest string, size int64, f *os.File) error {
	timed, cancel := context.WithTimeout(ctx, importFileTimeout)
	defer cancel()
	var have int64
	for try := 1; ; try++ {
		n, err := p.continueLayer(timed, digest, size, have, f)
		if have = n; err == nil && have == size {
			return nil
		}
		if err == nil {
			err = io.ErrUnexpectedEOF
		}
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		if !errors.Is(err, errSourceRead) && !errors.Is(err, io.ErrUnexpectedEOF) || try == importFileTries {
			return err
		}
		if err := p.api.sleep(timed, time.Second<<try); err != nil {
			return err
		}
	}
}

func (p *registryPuller) continueLayer(ctx context.Context, digest string, size, have int64, f *os.File) (int64, error) {
	resp, err := p.open(ctx, "/blobs/"+digest, "application/octet-stream", importFileTries, have)
	if err != nil {
		var status *sourceStatusError
		if have > 0 && errors.As(err, &status) && status.code == http.StatusRequestedRangeNotSatisfiable {
			return 0, errSourceRead
		}
		return have, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusPartialContent || !strings.HasPrefix(resp.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-", have)) {
		have = 0
	}
	if err := f.Truncate(have); err != nil {
		return 0, fmt.Errorf("truncate spool file: %w", err)
	}
	if _, err := f.Seek(have, io.SeekStart); err != nil {
		return 0, fmt.Errorf("seek spool file: %w", err)
	}
	body := &readErrors{Reader: io.LimitReader(resp.Body, size-have+1)}
	n, err := io.Copy(f, body)
	have += n
	switch {
	case body.err != nil:
		return have, errSourceRead
	case err != nil:
		return have, fmt.Errorf("spool layer: %w", err)
	case have > size:
		return have, errLayerTooLong
	}
	return have, nil
}

// readErrors tells a broken download from a full disk, which io.Copy reports alike.
type readErrors struct {
	io.Reader
	err error
}

func (r *readErrors) Read(b []byte) (int, error) {
	n, err := r.Reader.Read(b)
	if err != nil && !errors.Is(err, io.EOF) {
		r.err = err
	}
	return n, err
}
