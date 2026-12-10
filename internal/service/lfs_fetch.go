package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/revlist"
	"github.com/go-git/go-git/v5/plumbing/transport"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

const (
	lfsFetchBatch    = 100
	lfsFetchMaxReply = 4 << 20
	lfsMediaType     = "application/vnd.git-lfs+json"
)

// LFSFetchError is a failure to copy a source's LFS objects. Its message is shown to the user as is.
type LFSFetchError struct {
	Msg string
	Err error
}

func (e *LFSFetchError) Error() string { return e.Msg }
func (e *LFSFetchError) Unwrap() error { return e.Err }

// FetchFromSource copies, into repo, the LFS objects its branches and tags point to and it doesn't link, from the
// LFS server of the Git remote at remoteURL. ctx carries the import guard that vets every address.
func (s *LFSService) FetchFromSource(ctx context.Context, repo *model.Repository, gitDir, remoteURL string, auth transport.AuthMethod) error {
	if !s.cfg.Enabled {
		return nil
	}
	missing, err := s.unlinkedPointers(ctx, repo.ID, gitDir)
	if err != nil {
		return &LFSFetchError{Msg: "Git LFS: the repository's pointer files couldn't be read.", Err: err}
	}
	if len(missing) == 0 {
		return nil
	}
	endpoint, err := lfsEndpoint(remoteURL)
	if err != nil {
		return &LFSFetchError{Msg: "Git LFS: objects can only be fetched over HTTP.", Err: err}
	}

	// The Git pack cap is not an LFS object's cap.
	guard := &importGuard{maxPackBytes: s.cfg.MaxObjectBytes, maxErrorBytes: importMaxErrorBodyBytes}
	if outer := importGuardFrom(ctx); outer != nil {
		guard.allowLocal = outer.allowLocal
	}
	ctx = withImportGuard(ctx, guard)
	f := &lfsFetcher{client: newImportHTTPClient(), endpoint: endpoint}
	if basic, ok := auth.(*githttp.BasicAuth); ok {
		f.user, f.password = basic.Username, basic.Password
	}
	f.client.CheckRedirect = f.checkRedirect

	failed := 0
	var last error
	for batch := range slices.Chunk(missing, lfsFetchBatch) {
		replies, err := f.batch(ctx, batch)
		if ctx.Err() != nil {
			return &LFSFetchError{Msg: "Git LFS: fetching the objects took too long and was stopped.", Err: ctx.Err()}
		}
		if err != nil {
			return &LFSFetchError{Msg: "Git LFS: the source's LFS server couldn't be reached or refused the request.", Err: redactURL(err)}
		}
		failed += len(batch) - len(replies)
		for _, o := range replies {
			err := s.fetchObject(ctx, repo, f, o)
			var quota *QuotaError
			if errors.As(err, &quota) {
				return &LFSFetchError{Msg: "Git LFS: " + quota.Error() + ".", Err: err}
			}
			if err != nil {
				failed, last = failed+1, redactURL(err)
			}
			if ctx.Err() != nil {
				return &LFSFetchError{Msg: "Git LFS: fetching the objects took too long and was stopped.", Err: ctx.Err()}
			}
		}
	}
	if failed > 0 {
		return &LFSFetchError{Msg: fmt.Sprintf("Git LFS: %d of %d objects couldn't be fetched from the source.", failed, len(missing)), Err: last}
	}
	return nil
}

func (s *LFSService) unlinkedPointers(ctx context.Context, repoID int64, gitDir string) ([]LFSObject, error) {
	local, err := gogit.PlainOpen(gitDir)
	if err != nil {
		return nil, err
	}
	refs, err := local.References()
	if err != nil {
		return nil, err
	}
	var tips []plumbing.Hash
	if err := refs.ForEach(func(r *plumbing.Reference) error {
		if r.Type() == plumbing.HashReference && (r.Name().IsBranch() || r.Name().IsTag()) {
			tips = append(tips, r.Hash())
		}
		return nil
	}); err != nil {
		return nil, err
	}
	hashes, err := revlist.Objects(local.Storer, tips, nil)
	if err != nil {
		return nil, err
	}
	pointers, err := pointersAmong(local, hashes)
	if err != nil {
		return nil, err
	}
	oids := make([]string, len(pointers))
	for i, p := range pointers {
		oids[i] = p.OID
	}
	linked, err := s.lfs.LinkedSizes(ctx, repoID, oids)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	return slices.DeleteFunc(pointers, func(p LFSObject) bool {
		_, has := linked[p.OID]
		dup := seen[p.OID]
		seen[p.OID] = true
		return has || dup
	}), nil
}

func (s *LFSService) fetchObject(ctx context.Context, repo *model.Repository, f *lfsFetcher, o lfsSourceObject) error {
	action, ok := o.Actions[LFSDownload]
	if !ok {
		return fmt.Errorf("source has no download for %s", o.OID)
	}
	if !ValidLFSOID(o.OID) || o.Size > s.cfg.MaxObjectBytes {
		return ErrLFSObjectTooLarge
	}
	// Refused before the download, not after it.
	if err := s.quota.CheckLFS(ctx, RepoQuotaOwner(repo), map[string]int64{o.OID: o.Size}); err != nil {
		return err
	}
	body, err := f.get(ctx, action)
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }()
	// The pointer's size was what quota allowed; a source sending more only fails the hash.
	return s.Upload(ctx, repo, o.OID, io.LimitReader(body, o.Size+1))
}

// redactURL drops the query from a request error's URL, where a presigned download carries its token.
func redactURL(err error) error {
	var ue *url.Error
	if !errors.As(err, &ue) {
		return err
	}
	if u, perr := url.Parse(ue.URL); perr == nil {
		u.User, u.RawQuery, u.Fragment = nil, "", ""
		return fmt.Errorf("%s %q: %w", ue.Op, u.String(), ue.Err)
	}
	return fmt.Errorf("%s: %w", ue.Op, ue.Err)
}

// lfsEndpoint is where git-lfs would look for remoteURL's LFS server.
func lfsEndpoint(remoteURL string) (*url.URL, error) {
	u, err := url.Parse(remoteURL)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("lfs: unsupported scheme %q", u.Scheme)
	}
	u.User, u.RawQuery, u.Fragment, u.RawPath = nil, "", "", ""
	u.Path = strings.TrimSuffix(u.Path, "/")
	if !strings.HasSuffix(u.Path, ".git") {
		u.Path += ".git"
	}
	u.Path += "/info/lfs"
	return u, nil
}

type lfsSourceAction struct {
	Href   string            `json:"href"`
	Header map[string]string `json:"header"`
}

type lfsSourceObject struct {
	LFSObject
	Actions map[string]lfsSourceAction `json:"actions"`
}

type lfsFetcher struct {
	client   *http.Client
	endpoint *url.URL
	user     string
	password string
}

// authorize sends the source's credential to the source's own origin and nowhere else.
func (f *lfsFetcher) authorize(req *http.Request) {
	if f.password != "" && req.Header.Get("Authorization") == "" && req.URL.Scheme == f.endpoint.Scheme && req.URL.Host == f.endpoint.Host {
		req.SetBasicAuth(f.user, f.password)
	}
}

func (f *lfsFetcher) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("lfs: too many redirects")
	}
	// net/http keeps Authorization across subdomains, which are not the same origin.
	if req.URL.Scheme != via[0].URL.Scheme || req.URL.Host != via[0].URL.Host {
		req.Header.Del("Authorization")
	}
	return nil
}

func (f *lfsFetcher) batch(ctx context.Context, objects []LFSObject) ([]lfsSourceObject, error) {
	body, err := json.Marshal(map[string]any{"operation": LFSDownload, "transfers": []string{"basic"}, "objects": objects})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.endpoint.String()+"/objects/batch", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", lfsMediaType)
	req.Header.Set("Content-Type", lfsMediaType)
	f.authorize(req)
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("lfs batch: status %d", resp.StatusCode)
	}
	var reply struct {
		Objects []lfsSourceObject `json:"objects"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, lfsFetchMaxReply)).Decode(&reply); err != nil {
		return nil, fmt.Errorf("lfs batch: %w", err)
	}
	// Only what was asked for, once each, at the size the pointer names: the source's word counts for neither.
	want := make(map[string]int64, len(objects))
	for _, o := range objects {
		want[o.OID] = o.Size
	}
	return slices.DeleteFunc(reply.Objects, func(o lfsSourceObject) bool {
		size, ok := want[o.OID]
		delete(want, o.OID)
		return !ok || o.Size != size
	}), nil
}

func (f *lfsFetcher) get(ctx context.Context, a lfsSourceAction) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.Href, nil)
	if err != nil {
		return nil, err
	}
	if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
		return nil, fmt.Errorf("lfs: unsupported href scheme %q", req.URL.Scheme)
	}
	for k, v := range a.Header {
		req.Header.Set(k, v)
	}
	f.authorize(req)
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("lfs download: status %d", resp.StatusCode)
	}
	return resp.Body, nil
}
