package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	gitconfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
	"github.com/mkappworks-dev/cloudzilla-app/internal/gittransport"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
)

const (
	maxActionFetches   = 3
	actionFetchTimeout = 2 * time.Minute
	fetchedRef         = plumbing.ReferenceName("refs/cloudzilla/source")
)

func copyPath(o workflow.Origin) (host, path string) {
	return strings.ToLower(o.Host), strings.ToLower(o.Owner + "/" + strings.TrimSuffix(o.Repo, ".git"))
}

// mayUseOutside is asked again each time the source is used: the operator can shorten the list.
func (s *ActionSourceService) mayUseOutside(o workflow.Origin) error {
	if strings.EqualFold(o.Host, s.ownHost) {
		return sourceErrorf("https://%s is this Instance: write %s/%s", o.Host, o.Owner, o.Repo)
	}
	if !s.cfg.AllowsActionSource(o.Host, o.Owner, strings.TrimSuffix(o.Repo, ".git")) {
		return sourceErrorf("%s is not in ci.allowed_action_sources, which an administrator sets", o.Name())
	}
	return nil
}

func (r *runSources) resolveOutside(u workflow.Uses, wantWorkflow bool) (*workflow.Source, error) {
	origin := u.Origin
	if err := r.svc.mayUseOutside(origin); err != nil {
		return nil, err
	}
	if !u.Local {
		if !u.Pinned() {
			return nil, sourceErrorf("an outside source needs a full commit SHA (40 characters) in place of %q", u.Ref)
		}
		origin.SHA = u.Ref
	}
	files, ok := r.outside[origin]
	if !ok {
		body, err := r.svc.openCopy(r.ctx, origin)
		if err != nil {
			return nil, err
		}
		if body == nil {
			r.missing = append(r.missing, origin)
			return nil, workflow.ErrPending
		}
		files, err = ciFilesIn(body)
		_ = body.Close()
		if err != nil {
			return nil, err
		}
		r.outside[origin] = files
	}
	names := sourceFiles(u, wantWorkflow)
	for _, f := range names {
		if content, ok := files[f]; ok {
			return &workflow.Source{Origin: origin, File: f, Content: content}, nil
		}
	}
	return nil, sourceErrorf("%s has no %s at %.7s", origin.Name(), names[0], origin.SHA)
}

// openCopy returns nil when the source is not stored.
func (s *ActionSourceService) openCopy(ctx context.Context, o workflow.Origin) (io.ReadCloser, error) {
	if s.backend == nil {
		return nil, ErrStorageUnconfigured
	}
	host, path := copyPath(o)
	c, err := s.copies.Use(ctx, host, path, o.SHA)
	if err != nil || c == nil {
		return nil, err
	}
	body, err := s.backend.Get(ctx, c.StorageKey)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, s.copies.Delete(ctx, c.ID)
	}
	return body, err
}

// fetch stores a copy of the source, unless there is one by the time it has its turn.
func (s *ActionSourceService) fetch(ctx context.Context, o workflow.Origin) error {
	if err := s.mayUseOutside(o); err != nil {
		return err
	}
	select {
	case s.fetches <- struct{}{}:
		defer func() { <-s.fetches }()
	case <-ctx.Done():
		return errActionFetchTime
	}
	if body, err := s.openCopy(ctx, o); err != nil {
		return err
	} else if body != nil {
		return body.Close()
	}
	dir, err := os.MkdirTemp("", "cz-action-*")
	if err != nil {
		return err
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			slog.Warn("ci action fetch: temporary directory left behind", "dir", dir, "error", err)
		}
	}()
	repo, commit, err := s.clone(ctx, dir, o)
	if err != nil {
		if ctx.Err() != nil {
			return errActionFetchTime
		}
		return err
	}
	return s.storeCopy(ctx, repo, commit, o)
}

var errActionFetchTime = sourceErrorf("fetching it took longer than %s", actionFetchTimeout)

func (s *ActionSourceService) clone(ctx context.Context, dir string, o workflow.Origin) (*gogit.Repository, *object.Commit, error) {
	guard := &importGuard{allowLocal: s.allowLocal, noRedirects: true, maxPackBytes: s.cfg.MaxActionBytes, maxRefsBytes: importMaxRefsBytes,
		maxErrorBytes: importMaxErrorBodyBytes}
	ctx = withImportGuard(ctx, guard)
	// No LargeObjectThreshold: git.max_object_bytes is what bounds a read here.
	repo, err := gogit.PlainInit(dir, true)
	if err != nil {
		return nil, nil, err
	}
	limited, err := gittransport.LimitPacks(ctx, repo.Storer, s.packLimits())
	if err != nil {
		return nil, nil, err
	}
	remote := gogit.NewRemote(limited, &gitconfig.RemoteConfig{Name: "origin", URLs: []string{s.scheme + "://" + o.Name()}})
	refs, err := remote.ListContext(ctx, &gogit.ListOptions{PeelingOption: gogit.AppendPeeled})
	if err != nil {
		return nil, nil, s.fetchError(o, guard, err, false)
	}
	opts := &gogit.FetchOptions{Tags: gogit.NoTags, RefSpecs: []gitconfig.RefSpec{"+refs/heads/*:refs/heads/*", "+refs/tags/*:refs/tags/*"}}
	history := true
	for _, r := range refs {
		name := plumbing.ReferenceName(strings.TrimSuffix(r.Name().String(), "^{}"))
		if r.Hash().String() == o.SHA && (name.IsBranch() || name.IsTag()) {
			opts.RefSpecs, opts.Depth, history = []gitconfig.RefSpec{gitconfig.RefSpec("+" + name.String() + ":" + fetchedRef.String())}, 1, false
			break
		}
	}
	err = remote.FetchContext(ctx, opts)
	var limit *gittransport.PackLimitError
	if err != nil && opts.Depth > 0 && !errors.As(err, &limit) && !errors.Is(err, errActionStoresTooMuch) && guard.failure() == nil && ctx.Err() == nil {
		// Servers built on go-git, such as another Cloudzilla, can't serve a shallow fetch.
		opts.Depth = 0
		err = remote.FetchContext(ctx, opts)
	}
	if err != nil && !errors.Is(err, gogit.NoErrAlreadyUpToDate) {
		return nil, nil, s.fetchError(o, guard, err, history)
	}
	if !history {
		commit, err := repo.CommitObject(plumbing.NewHash(o.SHA))
		if errors.Is(err, plumbing.ErrObjectNotFound) {
			return nil, nil, sourceErrorf("the branch or tag moved during the fetch: try again")
		}
		return repo, commit, err
	}
	commit, err := reachableCommit(ctx, repo, plumbing.NewHash(o.SHA), o.Name(), func(string) bool { return true })
	return repo, commit, err
}

var errActionStoresTooMuch = errors.New("its objects take too much space")

func (s *ActionSourceService) packLimits() gittransport.PackLimits {
	return gittransport.PackLimits{ObjectBytes: s.maxObject, PackBytes: s.cfg.MaxActionBytes, Reserve: func(_ context.Context, bytes int64) (func(), error) {
		// A pack whose objects are stored one by one takes more space than what was downloaded.
		if left := 10 * s.cfg.MaxActionBytes; bytes > left {
			return nil, &gittransport.NoRoomError{Left: left, Reason: errActionStoresTooMuch}
		}
		return func() {}, nil
	}}
}

func (s *ActionSourceService) fetchError(o workflow.Origin, g *importGuard, err error, history bool) error {
	var private *PrivateNetworkError
	var limit *gittransport.PackLimitError
	stopped := g.failure()
	switch {
	case errors.As(stopped, &private):
		return &SourceError{private}
	case errors.Is(stopped, ErrImportTooLarge) && history:
		return sourceErrorf("%w with its history, which is needed because no branch or tag points to %.7s", errActionTooLarge(s.cfg.MaxActionBytes), o.SHA)
	case errors.Is(stopped, ErrImportTooLarge):
		return errActionTooLarge(s.cfg.MaxActionBytes)
	case errors.As(err, &limit) && limit.OneObject():
		return sourceErrorf("%s holds a file larger than this server's limit of %s for one file", o.Name(), FormatBytes(limit.Limit))
	case errors.As(err, &limit) && limit.TooManyObjects():
		return sourceErrorf("the history of %s holds more objects than this server accepts", o.Name())
	case errors.As(err, &limit), errors.Is(err, errActionStoresTooMuch):
		return sourceErrorf("the history of %s unpacks to more than this server accepts", o.Name())
	case strings.Contains(err.Error(), errImportRedirect.Error()):
		return &SourceError{errImportRedirect}
	case errors.Is(err, transport.ErrAuthenticationRequired), errors.Is(err, transport.ErrAuthorizationFailed), errors.Is(err, transport.ErrRepositoryNotFound):
		return sourceErrorf("%s was not found, or it is not public", o.Name())
	}
	// What go-git says can quote the other server's answer.
	slog.Warn("ci action fetch failed", "source", o.Name(), "sha", o.SHA, "error", err)
	return sourceErrorf("%s could not be fetched", o.Name())
}

func (s *ActionSourceService) storeCopy(ctx context.Context, repo *gogit.Repository, commit *object.Commit, o workflow.Origin) error {
	tmp, err := os.CreateTemp("", "cz-action-*.tar.gz")
	if err != nil {
		return err
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()
	if err := writeActionArchive(ctx, tmp, repo, commit, s.cfg.MaxActionBytes); err != nil {
		return err
	}
	size, err := tmp.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return err
	}
	host, path := copyPath(o)
	sum := sha256.Sum256([]byte(host + "/" + path))
	c := &model.CIActionSource{Host: host, Path: path, SHA: o.SHA, Size: size,
		StorageKey: fmt.Sprintf("ci/actions/%s/%s.tar.gz", hex.EncodeToString(sum[:]), o.SHA)}
	if err := s.backend.Put(ctx, c.StorageKey, tmp, size); err != nil {
		return fmt.Errorf("store the copy: %w", err)
	}
	return s.copies.Insert(ctx, c)
}

// Sweep deletes the row before the object: a reader that finds a row without its object fetches the source again.
func (s *ActionSourceService) Sweep(ctx context.Context, now time.Time) (int, error) {
	total := 0
	for {
		keys, err := s.copies.DeleteUnused(ctx, now.Add(-s.cfg.ActionRetention), sweepBatch)
		if err != nil {
			return total, err
		}
		for _, k := range keys {
			if s.backend == nil {
				break
			}
			if err := s.backend.Delete(context.WithoutCancel(ctx), k); err != nil {
				slog.Warn("ci action sources: delete object failed; leaving an orphan", "key", k, "error", err)
			}
		}
		if total += len(keys); len(keys) < sweepBatch {
			return total, nil
		}
	}
}
