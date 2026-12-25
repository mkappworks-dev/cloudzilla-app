package service

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	gitconfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/metrics"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretbox"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const (
	importConcurrency  = 3
	importPerUserLimit = 5
	// Refusals finish in milliseconds; without this a loop of them grows rows for a day.
	importFinishedPerUser = 20
	importKeepWithoutRepo = 24 * time.Hour
	importPausedFor       = 7 * 24 * time.Hour
	// Owner names start with a letter or digit, so this can't collide with an owner dir.
	importTmpDirName = ".import-tmp"

	importLease         = time.Minute
	importHeartbeat     = 10 * time.Second
	importSweepInterval = 30 * time.Second
)

// importFailure is a sentence for the person who started the import, not for a log.
type importFailure string

func (e importFailure) Error() string { return string(e) }

const importFailedMessage importFailure = "The import failed."

var (
	ErrTooManyImports     = fmt.Errorf("you already have %d imports in progress; wait for one to finish", importPerUserLimit)
	ErrImportNotFound     = errors.New("import not found")
	ErrImportNotRetryable = errors.New("this import is running or has nothing left to fetch")
	ErrImportTokenAgain   = errors.New("enter a token: the import's own was deleted when it stopped")
)

// The causes a running job's context is cancelled with.
var (
	errImportCancelled = errors.New("import cancelled")
	errImportStopping  = errors.New("server is stopping")
)

// A var so a test can make the clone panic.
var cloneImport = cloneForImport

type ImportStatus = model.ImportStatus

const (
	ImportQueued    = model.ImportQueued
	ImportRunning   = model.ImportRunning
	ImportWaiting   = model.ImportWaiting
	ImportPaused    = model.ImportPaused
	ImportDone      = model.ImportDone
	ImportFailed    = model.ImportFailed
	ImportCancelled = model.ImportCancelled
)

type ImportJob = model.Import

type ImportRequest struct {
	CloneURL       string
	AuthUsername   string
	AuthToken      string
	Owner          string
	Name           string
	Description    string
	Private        bool
	Mirror         bool
	MirrorInterval time.Duration
	// Needed for a host that is neither github.com nor gitlab.com, when any of the four below is set.
	Provider string
	Issues   bool
	Pulls    bool
	Wiki     bool
	Releases bool
	// The new repository may be public although the source is not.
	PublicConfirmed bool
}

// importPause stops a job until a person continues it. The message is shown to them.
type importPause struct {
	msg string
	// The source refused the token.
	token bool
}

func (e *importPause) Error() string { return "import paused: " + e.msg }

// importRun is a job this process holds the lease of. Only its own goroutine touches job.
type importRun struct {
	job      model.Import
	holder   string
	token    importToken
	progress *importProgress
	ctx      context.Context
	cancel   context.CancelCauseFunc
	hasSlot  bool
	warning  string
}

// A job's row outlives a restart: a worker that stops renewing its lease loses the job to the next one.
type ImportService struct {
	lfs          *LFSService
	repo         *RepoService
	imports      *store.ImportStore
	items        *store.ImportItemStore
	authors      *store.ImportedAuthorStore
	attachments  *AttachmentService
	assets       *ReleaseAssetService
	secrets      *secretbox.Box
	root         string
	maxPackBytes int64
	cfg          config.ImportConfig
	slots        chan struct{}
	now          func() time.Time
	sleep        func(context.Context, time.Duration) error
	mirrors      *MirrorService
	scans        secretScanQueue
	stopCtx      context.Context
	stop         context.CancelCauseFunc

	mu   sync.Mutex
	runs map[string]*importRun
}

func NewImportService(repo *RepoService, imports *store.ImportStore, git config.GitConfig, cfg config.ImportConfig) *ImportService {
	installImportTransport()
	stopCtx, stop := context.WithCancelCause(context.Background())
	return &ImportService{
		repo:         repo,
		imports:      imports,
		root:         git.ReposRoot,
		maxPackBytes: git.MaxPackBytes,
		cfg:          cfg,
		slots:        make(chan struct{}, importConcurrency),
		now:          time.Now,
		sleep:        sleepFor,
		stopCtx:      stopCtx,
		stop:         stop,
		runs:         map[string]*importRun{},
	}
}

func (s *ImportService) WithMirrors(m *MirrorService) *ImportService {
	s.mirrors = m
	return s
}

func (s *ImportService) WithSecretScans(q secretScanQueue) *ImportService {
	s.scans = q
	return s
}

func (s *ImportService) WithRecords(items *store.ImportItemStore, authors *store.ImportedAuthorStore, attachments *AttachmentService) *ImportService {
	s.items, s.authors, s.attachments = items, authors, attachments
	return s
}

func (s *ImportService) WithReleaseAssets(assets *ReleaseAssetService) *ImportService {
	s.assets = assets
	return s
}

// WithSecrets lets a job keep its token across a restart. Without a key the token stays in memory.
func (s *ImportService) WithSecrets(box *secretbox.Box) *ImportService {
	s.secrets = box
	return s
}

func (s *ImportService) Start(ctx context.Context, actorID int64, actorUsername string, req ImportRequest) (ImportJob, error) {
	src, err := ParseImportURL(req.CloneURL)
	if err != nil {
		return ImportJob{}, err
	}
	job := model.Import{
		UserID: actorID, SourceURL: src, AuthUsername: req.AuthUsername, HasToken: req.AuthToken != "",
		Name: req.Name, Description: req.Description, Private: req.Private, Mirror: req.Mirror, MirrorInterval: req.MirrorInterval,
		Issues: req.Issues, Pulls: req.Pulls, Wiki: req.Wiki, Releases: req.Releases, PublicConfirmed: req.PublicConfirmed,
	}
	if err := s.checkMetadataRequest(&job, req); err != nil {
		return ImportJob{}, err
	}
	if (job.AuthUsername == "") != (req.AuthToken == "") {
		return ImportJob{}, ErrImportCredentials
	}
	if err := s.refuseInsecureToken(src, req.AuthToken); err != nil {
		return ImportJob{}, err
	}
	token := newImportToken(req.AuthToken)
	// Refused now rather than after the clone.
	if _, err := s.mirrorSpec(&job, token); err != nil {
		return ImportJob{}, err
	}
	target, err := s.repo.ResolveRepoTarget(ctx, actorID, actorUsername, req.Owner)
	if err != nil {
		return ImportJob{}, err
	}
	job.Owner, job.TargetOwnerID, job.TargetOrgID = target.OwnerName, target.OwnerID, target.OrgID
	if err := s.repo.CheckImportName(ctx, target.OwnerName, req.Name); err != nil {
		return ImportJob{}, err
	}
	if err := s.repo.CheckNewRepoQuota(ctx, target); err != nil {
		return ImportJob{}, err
	}
	if job.ID, err = newImportID(); err != nil {
		return ImportJob{}, err
	}
	if job.TokenEnc, err = sealImportToken(s.secrets, token); err != nil {
		return ImportJob{}, err
	}
	holder, err := newImportID()
	if err != nil {
		return ImportJob{}, err
	}
	err = s.imports.Create(ctx, &job, holder, importLease, importPerUserLimit)
	if errors.Is(err, store.ErrImportLimit) {
		return ImportJob{}, ErrTooManyImports
	}
	if err != nil {
		return ImportJob{}, err
	}
	if err := s.imports.Sweep(ctx, importPausedFor, importKeepWithoutRepo, importFinishedPerUser); err != nil {
		slog.Error("import: sweep failed", "error", err)
	}
	s.launch(job, holder, token)
	return job, nil
}

// Get answers ErrImportNotFound for a job the user may not see too, so a leaked ID reveals nothing.
func (s *ImportService) Get(ctx context.Context, userID int64, id string) (ImportJob, error) {
	job, err := s.imports.Get(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ImportJob{}, ErrImportNotFound
	}
	if err != nil {
		return ImportJob{}, err
	}
	if !s.canSee(ctx, job, userID) {
		return ImportJob{}, ErrImportNotFound
	}
	s.mu.Lock()
	run := s.runs[id]
	s.mu.Unlock()
	if run != nil && !job.Finished() {
		job.Progress = run.progress.String()
	}
	return *job, nil
}

// Unfinished answers nil unless issues, pull requests, a wiki or releases are still on their way into the repository.
func (s *ImportService) Unfinished(ctx context.Context, repoID int64) (*ImportJob, error) {
	job, err := s.imports.Unfinished(ctx, repoID)
	if err != nil || job == nil || !job.HasMetadata() {
		return nil, err
	}
	return job, nil
}

func (s *ImportService) canSee(ctx context.Context, job *model.Import, userID int64) bool {
	if job.RepoID == nil {
		return job.UserID == userID
	}
	repo, err := s.repo.GetByID(ctx, *job.RepoID)
	if err != nil {
		return false
	}
	// The job shows the repository's current name, so the importer needs to be able to read it still.
	return s.repo.CanManage(ctx, repo, userID) || (job.UserID == userID && s.repo.CanRead(ctx, repo, &userID))
}

// Cancel keeps what has arrived. It takes effect at once in this process, and at the next heartbeat in another.
func (s *ImportService) Cancel(ctx context.Context, userID int64, id string) error {
	job, err := s.imports.Get(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrImportNotFound
	}
	if err != nil {
		return err
	}
	// The importer's token is in use, so they can stop the job even after losing access to the repository.
	if job.UserID != userID && !s.canSee(ctx, job, userID) {
		return ErrImportNotFound
	}
	ended, err := s.imports.Cancel(ctx, id)
	if err != nil {
		return err
	}
	if ended {
		metrics.Imports.WithLabelValues("cancelled").Inc()
	}
	s.mu.Lock()
	run := s.runs[id]
	s.mu.Unlock()
	if run != nil {
		run.cancel(errImportCancelled)
	}
	return nil
}

type RetryRequest struct {
	AuthToken       string
	PublicConfirmed bool
}

// Retry goes on with a stopped job, with a token of whoever asks for it. It reads the source again from the start and
// writes only what has no finished item.
func (s *ImportService) Retry(ctx context.Context, userID int64, id string, req RetryRequest) (ImportJob, error) {
	job, err := s.imports.Get(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ImportJob{}, ErrImportNotFound
	}
	if err != nil {
		return ImportJob{}, err
	}
	if !s.canSee(ctx, job, userID) || !s.canRetry(ctx, job, userID) {
		return ImportJob{}, ErrImportNotFound
	}
	if job.NeedsToken() && req.AuthToken == "" {
		return ImportJob{}, ErrImportTokenAgain
	}
	if err := s.refuseInsecureToken(job.SourceURL, req.AuthToken); err != nil {
		return ImportJob{}, err
	}
	token := newImportToken(req.AuthToken)
	if !job.NeedsToken() {
		token = newImportToken("")
	}
	// What the import brings from now on is this person's doing, and the token's account is theirs.
	job.UserID, job.HasToken, job.PublicConfirmed = userID, !token.empty(), job.PublicConfirmed || req.PublicConfirmed
	if job.TokenEnc, err = sealImportToken(s.secrets, token); err != nil {
		return ImportJob{}, err
	}
	holder, err := newImportID()
	if err != nil {
		return ImportJob{}, err
	}
	switch err := s.imports.Retry(ctx, *job, holder, importLease, importPerUserLimit); {
	case errors.Is(err, store.ErrImportLimit):
		return ImportJob{}, ErrTooManyImports
	case errors.Is(err, store.ErrImportNotRetryable):
		return ImportJob{}, ErrImportNotRetryable
	case err != nil:
		return ImportJob{}, err
	}
	if job, err = s.imports.Get(ctx, id); err != nil {
		return ImportJob{}, err
	}
	s.launch(*job, holder, token)
	return *job, nil
}

// canRetry leaves admin mode out: the job goes on writing long after the request.
func (s *ImportService) canRetry(ctx context.Context, job *model.Import, userID int64) bool {
	if job.RepoID == nil {
		return job.UserID == userID
	}
	repo, err := s.repo.GetByID(ctx, *job.RepoID)
	return err == nil && s.repo.writesOrdinarily(ctx, repo, userID)
}

// CanRetry says whether to offer it.
func (s *ImportService) CanRetry(ctx context.Context, job ImportJob, userID int64) (bool, error) {
	if !s.canRetry(ctx, &job, userID) {
		return false, nil
	}
	return s.imports.Retryable(ctx, job.ID)
}

const importMaxListedProblems = 500

// Report is empty for a job without a repository. The caller has the job from Get, which checks who asks.
func (s *ImportService) Report(ctx context.Context, job ImportJob) (model.ImportReport, error) {
	if job.RepoID == nil || !job.HasMetadata() {
		return model.ImportReport{}, nil
	}
	return s.items.Report(ctx, *job.RepoID, importMaxListedProblems)
}

// Before the server accepts jobs, so it can't take a running clone's directory.
func (s *ImportService) RemoveStaleTemp() error {
	return os.RemoveAll(filepath.Join(s.root, importTmpDirName))
}

// tempDir is a run's own: one that lost its lease cleans up after the next has begun.
func (s *ImportService) tempDir(run *importRun) string {
	return filepath.Join(s.root, importTmpDirName, run.job.ID+"-"+run.holder)
}

// Run takes over the jobs of workers that stopped, until ctx ends.
func (s *ImportService) Run(ctx context.Context) {
	concurrency.Every(ctx, 0, importSweepInterval, func(ctx context.Context) {
		if err := s.imports.Sweep(ctx, importPausedFor, importKeepWithoutRepo, importFinishedPerUser); err != nil {
			slog.Error("import: sweep failed", "error", err)
		}
		s.takeOver(ctx)
	})
}

func (s *ImportService) takeOver(ctx context.Context) {
	holder, err := newImportID()
	if err != nil {
		slog.Error("import: take over failed", "error", err)
		return
	}
	jobs, err := s.imports.ClaimAbandoned(ctx, holder, importLease, 2*importConcurrency)
	if err != nil {
		slog.Error("import: take over failed", "error", err)
		return
	}
	for _, job := range jobs {
		token, err := openImportToken(s.secrets, job)
		if err != nil {
			s.settle(job, holder, model.ImportPaused, "The server restarted and no longer has the token. Enter it again to continue.", job.Warning)
			continue
		}
		s.launch(job, holder, token)
	}
}

// Shutdown hands the running jobs back, so a restart takes them up at once instead of waiting out the lease.
func (s *ImportService) Shutdown(ctx context.Context) {
	s.stop(errImportStopping)
	for {
		s.mu.Lock()
		n := len(s.runs)
		s.mu.Unlock()
		if n == 0 {
			return
		}
		select {
		case <-ctx.Done():
			slog.Warn("import: shutdown left jobs running; their leases expire on their own", "jobs", n)
			return
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func (s *ImportService) launch(job model.Import, holder string, token importToken) {
	ctx, cancel := context.WithCancelCause(s.stopCtx)
	run := &importRun{job: job, holder: holder, token: token, progress: &importProgress{}, ctx: ctx, cancel: cancel, warning: job.Warning}
	s.mu.Lock()
	s.runs[job.ID] = run
	s.mu.Unlock()
	concurrency.Go("repo.import", func() { s.run(run) })
}

func (s *ImportService) run(run *importRun) {
	defer func() {
		s.mu.Lock()
		// This process may have taken the job over from itself after a lost lease.
		if s.runs[run.job.ID] == run {
			delete(s.runs, run.job.ID)
		}
		s.mu.Unlock()
	}()
	defer run.cancel(nil)
	concurrency.Go("repo.import.heartbeat", func() { s.heartbeat(run) })

	err := s.acquireSlot(run)
	if err == nil {
		err = s.attempt(run)
	}
	s.releaseSlot(run)
	s.conclude(run, err)
}

func (s *ImportService) acquireSlot(run *importRun) error {
	select {
	case s.slots <- struct{}{}:
		run.hasSlot = true
	case <-run.ctx.Done():
		return context.Cause(run.ctx)
	}
	return s.imports.SetRunning(run.ctx, run.job.ID, run.holder)
}

func (s *ImportService) releaseSlot(run *importRun) {
	if run.hasSlot {
		<-s.slots
		run.hasSlot = false
	}
}

func (s *ImportService) heartbeat(run *importRun) {
	ticker := time.NewTicker(importHeartbeat)
	defer ticker.Stop()
	for {
		select {
		case <-run.ctx.Done():
			return
		case <-ticker.C:
		}
		stop, err := s.imports.Renew(run.ctx, run.job.ID, run.holder, run.progress.String(), importLease)
		switch {
		case errors.Is(err, store.ErrImportLeaseLost):
			run.cancel(err)
		case stop:
			run.cancel(errImportCancelled)
		case err != nil && run.ctx.Err() == nil:
			slog.Error("import: renew lease failed", "job_id", run.job.ID, "error", err)
		}
	}
}

func (s *ImportService) conclude(run *importRun, err error) {
	cause := context.Cause(run.ctx)
	var pause *importPause
	switch {
	case err == nil:
		s.settle(run.job, run.holder, model.ImportDone, "", run.warning)
	case errors.Is(cause, store.ErrImportLeaseLost), errors.Is(err, store.ErrImportLeaseLost):
	case errors.Is(cause, errImportStopping):
		if err := s.imports.Release(context.Background(), run.job.ID, run.holder); err != nil {
			slog.Error("import: release lease at shutdown failed", "job_id", run.job.ID, "error", err)
		}
	case errors.Is(cause, errImportCancelled):
		s.settle(run.job, run.holder, model.ImportCancelled, "", run.warning)
	case errors.As(err, &pause):
		s.settle(run.job, run.holder, model.ImportPaused, pause.msg, run.warning)
	default:
		var failure importFailure
		if !errors.As(err, &failure) {
			slog.Error("repo import failed", "job_id", run.job.ID, "error", err)
			failure = importFailedMessage
		}
		s.settle(run.job, run.holder, model.ImportFailed, string(failure), run.warning)
	}
}

func (s *ImportService) settle(job model.Import, holder string, status model.ImportStatus, message, warning string) {
	switch status {
	case model.ImportDone:
		metrics.Imports.WithLabelValues("succeeded").Inc()
	case model.ImportFailed:
		metrics.Imports.WithLabelValues("failed").Inc()
	case model.ImportCancelled:
		metrics.Imports.WithLabelValues("cancelled").Inc()
	}
	if err := s.imports.Settle(context.Background(), job.ID, holder, status, message, warning); err != nil {
		slog.Error("import: record result failed", "job_id", job.ID, "status", status, "error", err)
	}
}

func (s *ImportService) guard(tokenOrigin *url.URL) *importGuard {
	return &importGuard{
		tokenOrigins:  []*url.URL{tokenOrigin},
		allowLocal:    s.cfg.AllowLocalNetworks,
		maxPackBytes:  s.maxPackBytes,
		maxRefsBytes:  importMaxRefsBytes,
		maxErrorBytes: importMaxErrorBodyBytes,
	}
}

// attempt recovers a panic itself: concurrency.Go's recover would leave the job running until its lease ran out, for the
// next worker to panic on. The error it returns is a message for the user, except for a pause and a lost lease.
func (s *ImportService) attempt(run *importRun) (err error) {
	defer func() {
		if p := recover(); p != nil {
			slog.Error("repo import panicked", "job_id", run.job.ID, "owner", run.job.Owner, "name", run.job.Name,
				"source_host", importHost(run.job.SourceURL), "panic", p, "stack", string(debug.Stack()))
			err = importFailedMessage
			if run.job.Stage != model.ImportStageClone && run.job.Stage != model.ImportStagePublish {
				err = &importPause{msg: string(importFailedMessage)}
			}
		}
	}()
	if run.job.Stage == model.ImportStagePublish {
		if err := s.settlePublish(run); err != nil {
			return err
		}
	}
	if slices.Contains([]model.ImportStage{model.ImportStageClone, model.ImportStageRetry, model.ImportStagePublished}, run.job.Stage) {
		if err := s.importCode(run); err != nil {
			return err
		}
	}
	if !run.job.HasMetadata() {
		return nil
	}
	return s.importRecords(run)
}

func (s *ImportService) importCode(run *importRun) error {
	origin, err := sourceOrigin(run.job.SourceURL)
	if err != nil {
		return err
	}
	guard := s.guard(origin)
	ctx, cancel := s.jobContext(withImportGuard(run.ctx, guard))
	defer cancel()
	dir := s.tempDir(run)
	defer func() { _ = os.RemoveAll(dir) }()
	if run.job.Stage == model.ImportStageClone {
		if err := s.checkSource(ctx, run); err != nil {
			return err
		}
		if err := os.RemoveAll(dir); err != nil {
			return importFailure(s.failureMessage(ctx, run.job, guard, err))
		}
		if err := s.cloneAndPublish(ctx, dir, run); err != nil {
			if errors.Is(err, store.ErrImportLeaseLost) {
				return err
			}
			return importFailure(s.failureMessage(ctx, run.job, guard, err))
		}
	}
	if run.job.Stage == model.ImportStageRetry {
		if err := s.checkAgain(ctx, run); err != nil {
			return s.pauseOnError(run, err)
		}
	}
	return s.pauseOnError(run, s.afterPublish(ctx, run))
}

// checkAgain looks at the source with a retry's token. Whatever is wrong pauses the job, since the repository is here.
func (s *ImportService) checkAgain(ctx context.Context, run *importRun) error {
	repo, err := s.repo.GetByID(ctx, *run.job.RepoID)
	if err != nil {
		return fmt.Errorf("load imported repo: %w", err)
	}
	// Its visibility may have changed since the import began, and so may the source's.
	run.job.Private = repo.Private
	var failure importFailure
	if err := s.checkSource(ctx, run); errors.As(err, &failure) {
		return &importPause{msg: string(failure)}
	} else if err != nil {
		return err
	}
	run.job.Stage = model.ImportStagePublished
	return s.imports.SetStage(run.ctx, run.job.ID, run.holder, run.job.Stage, "", 0)
}

// pauseOnError keeps what arrived: from here on the repository is in use, so nothing ends as failed.
func (s *ImportService) pauseOnError(run *importRun, err error) error {
	var pause *importPause
	if err == nil || run.ctx.Err() != nil || errors.Is(err, store.ErrImportLeaseLost) || errors.As(err, &pause) {
		return err
	}
	slog.Error("repo import stopped after the clone", "job_id", run.job.ID, "stage", run.job.Stage,
		"source_host", importHost(run.job.SourceURL), "error", err)
	return &importPause{msg: "The import stopped unexpectedly."}
}

// settlePublish finishes what a crash cut between the repository's row and the job's next stage. The clone is moved into
// place in one rename, so a directory with a HEAD is the whole repository, and people may have pushed to it since.
func (s *ImportService) settlePublish(run *importRun) error {
	if run.job.RepoID == nil {
		run.job.Stage = model.ImportStageClone
		return s.imports.SetStage(run.ctx, run.job.ID, run.holder, run.job.Stage, "", 0)
	}
	repo, err := s.repo.GetByID(run.ctx, *run.job.RepoID)
	if errors.Is(err, sql.ErrNoRows) {
		return importFailure("The repository was deleted during the import.")
	}
	if err != nil {
		return err
	}
	gitDir, err := RepoDir(s.root, repo.OwnerName, repo.Name+".git")
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(gitDir, "HEAD")); err == nil {
		// The job may have a new token by now, or the source another visibility.
		run.job.Stage = model.ImportStageRetry
		return s.imports.SetStage(run.ctx, run.job.ID, run.holder, run.job.Stage, "", 0)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := s.imports.SetRepo(run.ctx, run.job.ID, run.holder, nil, model.ImportStageClone); err != nil {
		return err
	}
	run.job.RepoID, run.job.Stage = nil, model.ImportStageClone
	if err := s.repo.repos.DeleteByID(context.WithoutCancel(run.ctx), repo.ID); err != nil {
		return err
	}
	// Not RemoveAll: only the empty directory that claimed the name may go.
	if err := os.Remove(gitDir); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (s *ImportService) jobContext(parent context.Context) (context.Context, context.CancelFunc) {
	if s.cfg.Timeout > 0 {
		return context.WithTimeout(parent, s.cfg.Timeout)
	}
	return context.WithCancel(parent)
}

func (s *ImportService) cloneAndPublish(ctx context.Context, dir string, run *importRun) error {
	job := &run.job
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return fmt.Errorf("create import temp dir: %w", err)
	}
	var more []gitconfig.RefSpec
	if job.Pulls {
		more = append(more, pullRefSpec(job.Provider))
	}
	branch, err := cloneImport(ctx, dir, job.SourceURL, importAuth(job.AuthUsername, run.token.reveal()), run.progress, more...)
	if err != nil {
		return err
	}
	if job.Pulls {
		if err := dropPullHeads(dir, job.NumberFloor); err != nil {
			return fmt.Errorf("drop pull heads: %w", err)
		}
	}
	mirror, err := s.mirrorSpec(job, run.token)
	if err != nil {
		return err
	}
	target := RepoTarget{ActorID: job.UserID, OwnerName: job.Owner, OwnerID: job.TargetOwnerID, OrgID: job.TargetOrgID}
	repo, err := s.repo.createFromImport(ctx, target, job.Name, job.Description, job.Private, branch, dir, job.NumberFloor,
		repoImportHooks{
			create: func(ctx context.Context, r *model.Repository) error {
				return s.imports.CreateRepo(ctx, job.ID, run.holder, r)
			},
			then: func(ctx context.Context, r *model.Repository) error {
				if mirror == nil {
					return nil
				}
				return s.mirrors.create(ctx, r, *mirror)
			},
			// Deleting the repository would take the job along, and with it the reason for the failure.
			undo: func(ctx context.Context) error {
				return s.imports.SetRepo(ctx, job.ID, run.holder, nil, model.ImportStageClone)
			},
		})
	if err != nil {
		return err
	}
	job.RepoID, job.Stage = &repo.ID, model.ImportStagePublished
	return s.imports.SetStage(context.WithoutCancel(ctx), job.ID, run.holder, job.Stage, "", 0)
}

func (s *ImportService) afterPublish(ctx context.Context, run *importRun) error {
	repo, err := s.repo.GetByID(ctx, *run.job.RepoID)
	if err != nil {
		return fmt.Errorf("load imported repo: %w", err)
	}
	if run.job.Mirror {
		s.mirrors.indexImported(ctx, repo)
	}
	s.queueSecretScan(ctx, repo)
	run.warning = s.fetchLFS(ctx, run.job, repo, importAuth(run.job.AuthUsername, run.token.reveal()))
	if run.job.HasMetadata() && run.ctx.Err() == nil {
		it := model.ImportItem{Kind: model.ImportLFS, Key: "branches", State: model.ImportItemProblem, Reason: run.warning}
		if run.warning == "" {
			err = s.items.Forget(run.ctx, repo.ID, it.Kind, it.Key)
		} else {
			// In the report, so that a retry fetches them.
			err, run.warning = s.items.Note(run.ctx, repo.ID, it), ""
		}
		if err != nil {
			return err
		}
	}
	if run.warning != "" && run.job.Mirror {
		// Recorded on the mirror so its next sync retries. A scheduled sync may hold the lease by now.
		if err := s.mirrors.mirrors.SetLastError(context.WithoutCancel(ctx), repo.ID, run.warning); err != nil {
			slog.Error("import: record mirror lfs failure", "repo_id", repo.ID, "error", err)
		}
	}
	// The LFS fetch reports an interruption as a warning only.
	return context.Cause(run.ctx)
}

func (s *ImportService) mirrorSpec(job *model.Import, token importToken) (*mirrorSpec, error) {
	if !job.Mirror {
		return nil, nil
	}
	if s.mirrors == nil || !s.mirrors.Enabled() {
		return nil, ErrMirrorsDisabled
	}
	interval, err := s.mirrors.Interval(job.MirrorInterval)
	if err != nil {
		return nil, err
	}
	spec := &mirrorSpec{remoteURL: job.SourceURL, username: job.AuthUsername, interval: interval, createdBy: job.UserID}
	if !token.empty() {
		if spec.tokenEnc, err = s.mirrors.SealToken(token.reveal()); err != nil {
			return nil, err
		}
	}
	return spec, nil
}

func (s *ImportService) WithLFS(lfs *LFSService) *ImportService {
	s.lfs = lfs
	return s
}

// fetchLFS never fails the import: the Git history is already in place. It returns a warning instead.
func (s *ImportService) fetchLFS(ctx context.Context, job model.Import, repo *model.Repository, auth transport.AuthMethod, heads ...plumbing.Hash) string {
	if s.lfs == nil {
		return ""
	}
	gitDir, err := RepoDir(s.root, repo.OwnerName, repo.Name+".git")
	if err == nil {
		err = s.lfs.FetchFromSource(ctx, repo, gitDir, job.SourceURL, auth, heads...)
	}
	if err == nil {
		return ""
	}
	msg := "Git LFS: objects couldn't be fetched."
	var fetch *LFSFetchError
	if errors.As(err, &fetch) {
		msg = fetch.Msg
	}
	slog.Warn("import: lfs fetch failed", "job_id", job.ID, "repo_id", repo.ID, "error", errors.Unwrap(err))
	return msg
}

// The repository row is inserted before its content is moved in, so the scan the insert queued may run on an empty one.
func (s *ImportService) queueSecretScan(ctx context.Context, repo *model.Repository) {
	if s.scans == nil {
		return
	}
	if err := s.scans.MarkPending(context.WithoutCancel(ctx), repo.ID); err != nil {
		slog.Error("import: queue secret scan failed", "repo_id", repo.ID, "error", err)
	}
}

func (s *ImportService) failureMessage(ctx context.Context, job model.Import, guard *importGuard, err error) string {
	var blocked *PrivateNetworkError
	var tooLarge *importSizeError
	stopped := guard.failure()
	switch {
	case errors.As(stopped, &blocked):
		return blocked.Host + " resolves to a private network address. An administrator can allow this with import.allow_local_networks."
	case errors.As(stopped, &tooLarge):
		return tooLarge.message()
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return "The import took longer than " + formatImportTimeout(s.cfg.Timeout) + " and was stopped."
	case errors.Is(err, transport.ErrAuthenticationRequired), errors.Is(err, transport.ErrAuthorizationFailed),
		errors.Is(err, transport.ErrRepositoryNotFound):
		return "Repository not found, or it needs a username and token."
	case errors.Is(err, ErrImportEmptySource):
		return "The source repository is empty — create a new repository instead."
	case errors.Is(err, ErrRepoNameTaken):
		return job.Owner + "/" + job.Name + " was created while the import ran."
	case errors.Is(err, ErrForbidden):
		return "You can no longer create repositories under " + job.Owner + "."
	}
	slog.Error("repo import failed", "job_id", job.ID, "owner", job.Owner, "name", job.Name,
		"source_host", importHost(job.SourceURL), "error", err)
	return string(importFailedMessage)
}

// JobCounts counts this process's jobs, so a scrape needs no query.
func (s *ImportService) JobCounts() (queued, running int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return max(len(s.runs)-len(s.slots), 0), len(s.slots)
}

func newImportID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func importHost(src string) string {
	u, err := url.Parse(src)
	if err != nil {
		return ""
	}
	return u.Host
}

func formatImportBytes(n int64) string {
	const gib, mib = 1 << 30, 1 << 20
	if n >= gib && n%gib == 0 {
		return fmt.Sprintf("%d GiB", n/gib)
	}
	return fmt.Sprintf("%d MiB", (n+mib-1)/mib)
}

// formatImportTimeout drops Duration.String's zero units: 30m, not 30m0s.
func formatImportTimeout(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = s[:len(s)-2]
	}
	if strings.HasSuffix(s, "h0m") {
		s = s[:len(s)-2]
	}
	return s
}
