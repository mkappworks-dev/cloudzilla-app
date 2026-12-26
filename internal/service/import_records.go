package service

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"time"

	gitconfig "github.com/go-git/go-git/v5/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

const importMaxFloor = 1_000_000_000

func (s *ImportService) checkMetadataRequest(job *model.Import, req ImportRequest) error {
	if !job.HasMetadata() {
		return nil
	}
	if job.Mirror {
		return ErrImportMirrorMetadata
	}
	provider, err := importProviderFor(job.SourceURL, req.Provider)
	if err != nil {
		return err
	}
	if job.Discussions && provider != model.ImportProviderGitHub {
		return ErrImportDiscussions
	}
	if job.Packages && provider == model.ImportProviderGitHub {
		if _, ok := s.ghcr(job.SourceURL); !ok {
			return ErrImportPackages
		}
	}
	if _, err := sourceRepoPath(job.SourceURL, provider); err != nil {
		return err
	}
	if req.AuthToken == "" {
		return ErrImportTokenRequired
	}
	if u, err := url.Parse(job.SourceURL); err == nil && strings.EqualFold(u.Hostname(), "www.github.com") {
		u.Host = "github.com"
		job.SourceURL = u.String()
	}
	job.Provider, job.AuthUsername = provider, importTokenUser(provider)
	return nil
}

func pullRefSpec(provider string) gitconfig.RefSpec {
	if provider == model.ImportProviderGitLab {
		return "+refs/merge-requests/*/head:refs/pull/*/head"
	}
	return "+refs/pull/*/head:refs/pull/*/head"
}

func (s *ImportService) refuseInsecureToken(src, token string) error {
	if token != "" && !s.cfg.AllowLocalNetworks && !strings.HasPrefix(src, "https://") {
		return ErrImportInsecureToken
	}
	return nil
}

func (s *ImportService) source(run *importRun) (importSource, error) {
	base, err := importAPIBase(run.job.SourceURL, run.job.Provider)
	if err != nil {
		return nil, err
	}
	path, err := sourceRepoPath(run.job.SourceURL, run.job.Provider)
	if err != nil {
		return nil, err
	}
	c := &sourceClient{
		http: newSourceHTTPClient(), base: base, provider: run.job.Provider, token: run.token, now: s.now, sleep: s.sleep,
		wait: func(ctx context.Context, until time.Time) error { return s.waitForSource(ctx, run, until) },
	}
	if run.job.Provider == model.ImportProviderGitLab {
		origin, err := sourceOrigin(run.job.SourceURL)
		if err != nil {
			return nil, err
		}
		return &gitlabSource{sourceClient: c, project: path, webURL: origin.JoinPath(path)}, nil
	}
	owner, repo, _ := strings.Cut(path, "/")
	g := &githubSource{sourceClient: c, owner: owner, repo: repo}
	if run.job.Packages {
		g.registry, _ = s.ghcr(run.job.SourceURL)
	}
	return g, nil
}

func (s *ImportService) apiContext(ctx context.Context, job model.Import) (context.Context, *importGuard, error) {
	base, err := importAPIBase(job.SourceURL, job.Provider)
	if err != nil {
		return nil, nil, err
	}
	guard := &importGuard{allowLocal: s.cfg.AllowLocalNetworks, maxErrorBytes: importMaxErrorBodyBytes, tokenOrigins: []*url.URL{base}}
	return withImportGuard(ctx, guard), guard, nil
}

func (s *ImportService) checkSource(ctx context.Context, run *importRun) error {
	if !run.job.HasMetadata() {
		return nil
	}
	name := importProviderName(run.job.Provider)
	src, err := s.source(run)
	if err != nil {
		return err
	}
	apiCtx, guard, err := s.apiContext(ctx, run.job)
	if err != nil {
		return err
	}
	info, err := src.check(apiCtx, run.job)
	var pause *importPause
	var status *sourceStatusError
	switch {
	case err == nil:
	case errors.As(err, &pause) && pause.token:
		return importFailure(pause.msg)
	case pause != nil, run.ctx.Err() != nil:
		return err
	case errors.Is(err, errImportDiscussionsRefused), errors.Is(err, errImportPackagesRefused):
		return importFailure(err.Error() + ".")
	case errors.Is(err, errSourceGone):
		return importFailure(name + " has no such repository, or the token can't read it.")
	case errors.As(err, &status):
		return importFailure(name + " refused the token's request. Check what the token may read.")
	case errors.Is(err, errSourceUnreadable):
		return importFailure("The source doesn't answer like " + name + ".")
	default:
		return importFailure(s.failureMessage(ctx, run.job, guard, err))
	}
	if run.job.RepoID != nil {
		info.floor = run.job.NumberFloor
	}
	if info.floor > importMaxFloor {
		return importFailure(name + " names issue numbers that are too high to continue from.")
	}
	totals := s.sourceTotals(apiCtx, run)
	if err := s.imports.SetSource(run.ctx, run.job.ID, run.holder, info.private, info.floor, info.account, totals); err != nil {
		return err
	}
	run.about = info.about
	run.job.SourcePrivate, run.job.NumberFloor, run.job.TokenAccount, run.job.Totals = info.private, info.floor, info.account, totals
	if info.private && !run.job.Private && !run.job.PublicConfirmed {
		return &importPause{msg: "The source is private and the repository here is set to public. Confirm that to continue."}
	}
	return nil
}

func (s *ImportService) waitForSource(ctx context.Context, run *importRun, until time.Time) error {
	if deadline, ok := ctx.Deadline(); ok && until.After(deadline) {
		return &importPause{msg: importProviderName(run.job.Provider) + " limits requests for longer than this import may take."}
	}
	if err := s.imports.SetWaiting(ctx, run.job.ID, run.holder, until); err != nil {
		return err
	}
	s.releaseSlot(run)
	if err := s.sleep(ctx, until.Sub(s.now())); err != nil {
		return err
	}
	return s.acquireSlot(run)
}

func (s *ImportService) importRecords(run *importRun) error {
	if run.job.Deadline == nil && s.cfg.MetadataTimeout > 0 {
		deadline := s.now().Add(s.cfg.MetadataTimeout)
		if err := s.imports.SetDeadline(run.ctx, run.job.ID, run.holder, deadline); err != nil {
			return err
		}
		run.job.Deadline = &deadline
	}
	ctx, cancel := run.ctx, context.CancelFunc(func() {})
	if run.job.Deadline != nil {
		ctx, cancel = context.WithDeadline(run.ctx, *run.job.Deadline)
	}
	defer cancel()
	r, err := s.recordImporter(ctx, run)
	if err != nil {
		return s.pauseOnError(run, err)
	}
	if ctx, _, err = s.apiContext(ctx, run.job); err != nil {
		return err
	}
	err = r.runStages(ctx)
	switch {
	case err == nil || run.ctx.Err() != nil:
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return &importPause{msg: "The import took longer than " + formatImportTimeout(s.cfg.MetadataTimeout) + "."}
	case errors.Is(err, errSourceUnreadable), errors.Is(err, errSourceTooLarge):
		slog.Warn("import: unreadable answer", "job_id", run.job.ID, "stage", run.job.Stage, "error", err)
		return &importPause{msg: importProviderName(run.job.Provider) + " answered with something that can't be read."}
	}
	return s.pauseOnError(run, err)
}
