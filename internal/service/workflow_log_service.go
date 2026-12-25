package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/attachment"
	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/logmask"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var (
	ErrArtifactNotFound  = errors.New("artifact not found")
	ErrArtifactTooLarge  = errors.New("artifact is too large")
	ErrArtifactLimit     = errors.New("run has too many artifacts")
	ErrArtifactNameTaken = errors.New("job already has an artifact with this name")
	ErrArtifactName      = errors.New("artifact name is empty")
	ErrLogQuery          = errors.New("search text must be 1 to 200 bytes")
)

type LimitError struct {
	Err error
	Msg string
}

func (e *LimitError) Error() string { return e.Msg }
func (e *LimitError) Unwrap() error { return e.Err }

const (
	logSweepEvery = time.Hour
	sweepBatch    = 500
	// Retries after another chunk of the Job committed between the read and the write.
	logAppendTries  = 3
	MaxLogLineLimit = 5000
	DefaultLogLimit = 1000
	// MaxSearchQuery is in bytes.
	MaxSearchMatches = 1000
	MaxSearchQuery   = 200
	searchSnippet    = 200
)

var logEscape = regexp.MustCompile("\x1b(\\[[0-9;]*[A-Za-z])?")

// What the viewer shows for a raw log line. Search runs on it, so a coloured word still matches and a rewritten
// progress bar does not.
func displayedText(line string) string {
	line = strings.TrimRight(line, "\r")
	if i := strings.LastIndexByte(line, '\r'); i >= 0 {
		line = line[i+1:]
	}
	return logEscape.ReplaceAllString(line, "")
}

type SecretSource interface {
	SecretValues(ctx context.Context, repoID int64, envID *int64) ([]string, error)
}

// The storage Backend has no append, so a log is a series of chunk objects, each with a row giving its line range. The
// service does not decide who may read: callers check the repo first.
type WorkflowLogService struct {
	logs    *store.WorkflowLogStore
	backend storage.Backend
	cfg     config.CIConfig
	secrets SecretSource
	caches  *CICacheService
	actions *ActionSourceService
	maskers sync.Map // job id -> maskEntry
}

func NewWorkflowLogService(logs *store.WorkflowLogStore, cfg config.CIConfig) *WorkflowLogService {
	d := config.DefaultCI()
	if cfg.MaxLogBytes <= 0 {
		cfg.MaxLogBytes = d.MaxLogBytes
	}
	if cfg.MaxArtifactBytes <= 0 {
		cfg.MaxArtifactBytes = d.MaxArtifactBytes
	}
	if cfg.MaxArtifactsPerRun <= 0 {
		cfg.MaxArtifactsPerRun = d.MaxArtifactsPerRun
	}
	if cfg.LogRetention <= 0 {
		cfg.LogRetention = d.LogRetention
	}
	if cfg.ArtifactRetention <= 0 {
		cfg.ArtifactRetention = d.ArtifactRetention
	}
	return &WorkflowLogService{logs: logs, cfg: cfg}
}

func (s *WorkflowLogService) WithBackend(b storage.Backend) *WorkflowLogService {
	s.backend = b
	return s
}

func (s *WorkflowLogService) WithSecrets(src SecretSource) *WorkflowLogService {
	s.secrets = src
	return s
}

func (s *WorkflowLogService) WithActionSources(a *ActionSourceService) *WorkflowLogService {
	s.actions = a
	return s
}

func (s *WorkflowLogService) WithCaches(c *CICacheService) *WorkflowLogService {
	s.caches = c
	return s
}

func (s *WorkflowLogService) MaxArtifactBytes() int64 { return s.cfg.MaxArtifactBytes }

func humanBytes(n int64) string {
	if n >= 1<<20 && n%(1<<20) == 0 {
		return fmt.Sprintf("%d MiB", n>>20)
	}
	return fmt.Sprintf("%d bytes", n)
}

func (s *WorkflowLogService) truncationLine() string {
	return fmt.Sprintf("[log truncated: this Job reached the %s limit (ci.max_log_bytes)]\n", humanBytes(s.cfg.MaxLogBytes))
}

const maskerTTL = time.Hour

type maskEntry struct {
	m   *logmask.Masker
	exp time.Time
}

var workflowTokenShape = regexp.MustCompile(jobgrant.TokenPrefix + `[0-9a-f]{64}`)

func (s *WorkflowLogService) mask(ctx context.Context, tok *JobToken, data []byte) ([]byte, error) {
	data, err := s.maskSecrets(ctx, tok, data)
	if err != nil {
		return nil, err
	}
	return workflowTokenShape.ReplaceAllLiteral(data, []byte(logmask.Redacted)), nil
}

// The masker is built once per Job: loading and decrypting every secret for each chunk POST would repeat for the life
// of the Job.
func (s *WorkflowLogService) maskSecrets(ctx context.Context, tok *JobToken, data []byte) ([]byte, error) {
	if s.secrets == nil || tok.NoSecrets {
		return data, nil
	}
	now := time.Now()
	if v, ok := s.maskers.Load(tok.JobID); ok && now.Before(v.(maskEntry).exp) {
		return v.(maskEntry).m.MaskBytes(data), nil
	}
	values, err := s.secrets.SecretValues(ctx, tok.RepoID, tok.EnvironmentID)
	if err != nil {
		return nil, fmt.Errorf("log masking: %w", err)
	}
	s.maskers.Range(func(k, v any) bool {
		if !now.Before(v.(maskEntry).exp) {
			s.maskers.Delete(k)
		}
		return true
	})
	m := logmask.New(values)
	s.maskers.Store(tok.JobID, maskEntry{m: m, exp: now.Add(maskerTTL)})
	return m.MaskBytes(data), nil
}

// data must be whole lines of step (-1 for none). A seq already stored is a retried POST and succeeds without storing
// again. The bool reports whether the log is truncated at the Job's byte cap.
func (s *WorkflowLogService) AppendLog(ctx context.Context, tok *JobToken, step, seq int, data []byte) (bool, error) {
	if s.backend == nil {
		return false, ErrStorageUnconfigured
	}
	if len(data) == 0 {
		return false, nil
	}
	data, err := s.mask(ctx, tok, data)
	if err != nil {
		return false, err
	}
	if data[len(data)-1] != '\n' {
		data = append(data[:len(data):len(data)], '\n')
	}
	for range logAppendTries {
		truncated, err := s.appendOnce(ctx, tok, step, seq, data)
		if !errors.Is(err, store.ErrLogConflict) {
			return truncated, err
		}
	}
	return false, store.ErrLogConflict
}

func (s *WorkflowLogService) appendOnce(ctx context.Context, tok *JobToken, step, seq int, data []byte) (bool, error) {
	if dup, err := s.logs.ChunkExists(ctx, tok.JobID, seq); err != nil || dup {
		return false, err
	}
	st, err := s.logs.State(ctx, tok.JobID)
	if err != nil {
		return false, err
	}
	if st.Truncated {
		return true, nil
	}
	truncated := false
	if room := s.cfg.MaxLogBytes - st.Bytes; int64(len(data)) > room {
		keep := 0
		if room > 0 {
			keep = bytes.LastIndexByte(data[:room], '\n') + 1
		}
		data = append(data[:keep:keep], s.truncationLine()...)
		truncated = true
	}
	c := &model.WorkflowLogChunk{
		JobID: tok.JobID, RepoID: tok.RepoID, Seq: seq, FirstLine: st.Lines,
		LineCount: bytes.Count(data, []byte{'\n'}), SizeBytes: len(data),
		StorageKey: fmt.Sprintf("ci/logs/repo/%d/job/%d/%d-%s.log", tok.RepoID, tok.JobID, seq, attachment.NewToken()),
	}
	if err := s.backend.Put(ctx, c.StorageKey, bytes.NewReader(data), int64(len(data))); err != nil {
		return false, fmt.Errorf("store log chunk: %w", err)
	}
	if err := s.logs.AddChunk(ctx, c, step, truncated); err != nil {
		s.deleteObject(ctx, c.StorageKey)
		if errors.Is(err, store.ErrLogChunkExists) {
			return false, nil
		}
		return false, err
	}
	return truncated, nil
}

func (s *WorkflowLogService) ReadLog(ctx context.Context, jobID int64, offset, limit int) (*model.WorkflowLogPage, error) {
	if s.backend == nil {
		return nil, ErrStorageUnconfigured
	}
	offset = max(offset, 0)
	if limit <= 0 {
		limit = DefaultLogLimit
	}
	limit = min(limit, MaxLogLineLimit)
	st, err := s.logs.State(ctx, jobID)
	if err != nil {
		return nil, err
	}
	page := &model.WorkflowLogPage{Offset: offset, NextOffset: offset, TotalLines: st.Lines, Truncated: st.Truncated, Lines: []string{}}
	if offset >= st.Lines {
		return page, nil
	}
	chunks, err := s.logs.ChunksBetween(ctx, jobID, offset, offset+limit)
	if err != nil {
		return nil, err
	}
	for _, c := range chunks {
		if c.FirstLine > page.NextOffset {
			break
		}
		lines, err := s.chunkLines(ctx, c)
		if errors.Is(err, storage.ErrNotFound) {
			break
		}
		if err != nil {
			return nil, err
		}
		for i := max(page.NextOffset-c.FirstLine, 0); i < len(lines) && len(page.Lines) < limit; i++ {
			page.Lines = append(page.Lines, lines[i])
			page.Times = append(page.Times, c.CreatedAt)
			page.NextOffset++
		}
	}
	return page, nil
}

func (s *WorkflowLogService) SearchLog(ctx context.Context, jobID int64, q string, matchCase bool, limit int) (*model.WorkflowLogSearch, error) {
	if len(q) == 0 || len(q) > MaxSearchQuery {
		return nil, ErrLogQuery
	}
	if s.backend == nil {
		return nil, ErrStorageUnconfigured
	}
	if limit <= 0 || limit > MaxSearchMatches {
		limit = MaxSearchMatches
	}
	if !matchCase {
		q = strings.ToLower(q)
	}
	res := &model.WorkflowLogSearch{Matches: []model.WorkflowLogMatch{}}
	chunks, err := s.logs.ChunksBetween(ctx, jobID, 0, 1<<31-1)
	if err != nil {
		return nil, err
	}
	for _, c := range chunks {
		lines, err := s.chunkLines(ctx, c)
		if errors.Is(err, storage.ErrNotFound) {
			break
		}
		if err != nil {
			return nil, err
		}
		for i, raw := range lines {
			text := displayedText(raw)
			hay := text
			if !matchCase {
				hay = strings.ToLower(text)
			}
			if !strings.Contains(hay, q) {
				continue
			}
			if len(res.Matches) == limit {
				res.Capped = true
				return res, nil
			}
			res.Matches = append(res.Matches, model.WorkflowLogMatch{Line: c.FirstLine + i + 1, Snippet: snippet(text)})
			res.Total++
		}
	}
	return res, nil
}

func snippet(text string) string {
	r := []rune(text)
	if len(r) <= searchSnippet {
		return text
	}
	return string(r[:searchSnippet]) + "…"
}

func (s *WorkflowLogService) chunkLines(ctx context.Context, c model.WorkflowLogChunk) ([]string, error) {
	body, err := s.backend.Get(ctx, c.StorageKey)
	if err != nil {
		return nil, err
	}
	defer func() { _ = body.Close() }()
	b, err := io.ReadAll(body)
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n"), nil
}

// Stops at the first chunk whose object is gone, so a download is never a log with a hole in it.
func (s *WorkflowLogService) WriteLog(ctx context.Context, jobID int64, w io.Writer) error {
	if s.backend == nil {
		return ErrStorageUnconfigured
	}
	chunks, err := s.logs.ChunksBetween(ctx, jobID, 0, 1<<31-1)
	if err != nil {
		return err
	}
	next := 0
	for _, c := range chunks {
		if c.FirstLine != next {
			return nil
		}
		body, err := s.backend.Get(ctx, c.StorageKey)
		if errors.Is(err, storage.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		_, err = io.Copy(w, body)
		_ = body.Close()
		if err != nil {
			return err
		}
		next += c.LineCount
	}
	return nil
}

// r is spooled to a temp file because S3 needs the length before the first byte. The object is written before the row
// so a row never names a missing object.
func (s *WorkflowLogService) UploadArtifact(ctx context.Context, tok *JobToken, name string, r io.Reader) (*model.WorkflowArtifact, error) {
	if s.backend == nil {
		return nil, ErrStorageUnconfigured
	}
	name, err := CleanReleaseAssetName(name)
	if err != nil {
		return nil, ErrArtifactName
	}
	if n, err := s.logs.ArtifactCount(ctx, tok.RunID, tok.JobID); err != nil {
		return nil, err
	} else if n >= s.cfg.MaxArtifactsPerRun {
		return nil, s.countError()
	}
	tmp, err := os.CreateTemp("", "cz-artifact-*")
	if err != nil {
		return nil, fmt.Errorf("artifact spool: %w", err)
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, sum), io.LimitReader(r, s.cfg.MaxArtifactBytes+1))
	if err != nil {
		return nil, fmt.Errorf("artifact spool: %w", err)
	}
	if n > s.cfg.MaxArtifactBytes {
		return nil, &LimitError{Err: ErrArtifactTooLarge,
			Msg: fmt.Sprintf("artifact %q is larger than the %s limit (ci.max_artifact_bytes)", name, humanBytes(s.cfg.MaxArtifactBytes))}
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("artifact spool: %w", err)
	}
	a := &model.WorkflowArtifact{
		RunID: tok.RunID, JobID: tok.JobID, RepoID: tok.RepoID, Name: name, Size: n,
		SHA256:     hex.EncodeToString(sum.Sum(nil)),
		StorageKey: fmt.Sprintf("ci/artifacts/repo/%d/run/%d/%s.zip", tok.RepoID, tok.RunID, attachment.NewToken()),
		ExpiresAt:  time.Now().Add(s.cfg.ArtifactRetention),
	}
	if err := s.backend.Put(ctx, a.StorageKey, tmp, n); err != nil {
		return nil, fmt.Errorf("store artifact: %w", err)
	}
	if err := s.logs.CreateArtifact(ctx, a, s.cfg.MaxArtifactsPerRun); err != nil {
		s.deleteObject(ctx, a.StorageKey)
		switch {
		case errors.Is(err, store.ErrArtifactLimit):
			return nil, s.countError()
		case errors.Is(err, store.ErrArtifactNameTaken):
			return nil, fmt.Errorf("%w: %q", ErrArtifactNameTaken, name)
		}
		return nil, err
	}
	return a, nil
}

func (s *WorkflowLogService) countError() error {
	return &LimitError{Err: ErrArtifactLimit,
		Msg: fmt.Sprintf("a Run can have at most %d artifacts (ci.max_artifacts_per_run)", s.cfg.MaxArtifactsPerRun)}
}

// An artifact past its expiry is ErrArtifactNotFound too: the sweep has yet to delete its object.
func (s *WorkflowLogService) GetArtifact(ctx context.Context, id int64) (*model.WorkflowArtifact, error) {
	a, err := s.logs.GetArtifact(ctx, id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !a.ExpiresAt.After(time.Now())) {
		return nil, ErrArtifactNotFound
	}
	return a, err
}

func (s *WorkflowLogService) ListArtifacts(ctx context.Context, runID int64) ([]model.WorkflowArtifact, error) {
	all, err := s.logs.ListArtifacts(ctx, runID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out := all[:0]
	for _, a := range all {
		if a.ExpiresAt.After(now) {
			out = append(out, a)
		}
	}
	return out, nil
}

// Returns storage.ErrNotFound when the row outlived its object.
func (s *WorkflowLogService) OpenArtifact(ctx context.Context, a *model.WorkflowArtifact) (io.ReadCloser, error) {
	if s.backend == nil {
		return nil, ErrStorageUnconfigured
	}
	return s.backend.Get(ctx, a.StorageKey)
}

// The rows go first and the objects after, so a failed object delete leaves an orphan, which is safe to delete, rather
// than a row naming a missing object.
func (s *WorkflowLogService) Sweep(ctx context.Context, now time.Time) (int, error) {
	total := 0
	for _, del := range []func() ([]string, error){
		func() ([]string, error) {
			return s.logs.DeleteExpiredChunks(ctx, now.Add(-s.cfg.LogRetention), sweepBatch)
		},
		func() ([]string, error) { return s.logs.DeleteExpiredArtifacts(ctx, now, sweepBatch) },
		func() ([]string, error) { return s.logs.DeleteOrphanChunks(ctx, sweepBatch) },
		func() ([]string, error) { return s.logs.DeleteOrphanArtifacts(ctx, sweepBatch) },
	} {
		for {
			keys, err := del()
			if err != nil {
				return total, err
			}
			s.deleteObjects(ctx, keys)
			total += len(keys)
			if len(keys) < sweepBatch {
				break
			}
		}
	}
	if s.caches != nil {
		n, err := s.caches.Sweep(ctx, now)
		if total += n; err != nil {
			return total, err
		}
	}
	if s.actions != nil {
		n, err := s.actions.Sweep(ctx, now)
		return total + n, err
	}
	return total, nil
}

func (s *WorkflowLogService) DeleteForRepo(ctx context.Context, repoID int64) error {
	keys, err := s.logs.DeleteForRepo(ctx, repoID)
	s.deleteObjects(ctx, keys)
	if s.caches != nil {
		err = errors.Join(err, s.caches.DeleteForRepo(ctx, repoID))
	}
	return err
}

func (s *WorkflowLogService) SweepOrphans(ctx context.Context) {
	for _, del := range []func() ([]string, error){
		func() ([]string, error) { return s.logs.DeleteOrphanChunks(ctx, sweepBatch) },
		func() ([]string, error) { return s.logs.DeleteOrphanArtifacts(ctx, sweepBatch) },
	} {
		for {
			keys, err := del()
			if err != nil {
				slog.Warn("ci logs: orphan sweep failed; the hourly sweep will retry", "error", err)
				break
			}
			s.deleteObjects(ctx, keys)
			if len(keys) < sweepBatch {
				break
			}
		}
	}
	if s.caches != nil {
		if _, err := s.caches.SweepOrphans(ctx); err != nil {
			slog.Warn("ci caches: orphan sweep failed; the hourly sweep will retry", "error", err)
		}
	}
}

func (s *WorkflowLogService) Run(ctx context.Context) {
	t := time.NewTicker(logSweepEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if n, err := s.Sweep(ctx, time.Now()); err != nil {
				slog.Error("ci log, artifact and cache sweep failed", "error", err)
			} else if n > 0 {
				slog.Info("ci log, artifact and cache sweep completed", "deleted", n)
			}
		}
	}
}

func (s *WorkflowLogService) deleteObjects(ctx context.Context, keys []string) {
	if s.backend == nil {
		return
	}
	for _, k := range keys {
		s.deleteObject(ctx, k)
	}
}

func (s *WorkflowLogService) deleteObject(ctx context.Context, key string) {
	if err := s.backend.Delete(context.WithoutCancel(ctx), key); err != nil {
		slog.Warn("ci logs: delete object failed; leaving an orphan", "key", key, "error", err)
	}
}
