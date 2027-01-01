package service

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/gittransport"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var ErrQuotaReached = errors.New("quota reached")

// Its message is shown to the user as is.
type QuotaError struct {
	Storage bool
	LFS     bool
	Used    int64
	Limit   int64
}

func (e *QuotaError) Error() string {
	if e.LFS {
		return fmt.Sprintf("LFS quota reached (%s of %s)", FormatBytes(e.Used), FormatBytes(e.Limit))
	}
	if e.Storage {
		return fmt.Sprintf("storage quota reached (%s of %s)", FormatBytes(e.Used), FormatBytes(e.Limit))
	}
	return fmt.Sprintf("repository quota reached (%d of %d)", e.Used, e.Limit)
}

func (e *QuotaError) Is(target error) bool { return target == ErrQuotaReached }

// QuotaOwner is the namespace a quota is counted in: an org when OrgID is set, else a user.
type QuotaOwner struct{ UserID, OrgID int64 }

func RepoQuotaOwner(r *model.Repository) QuotaOwner {
	return QuotaOwner{UserID: r.OwnerID, OrgID: r.OrgID}
}

func targetQuotaOwner(t RepoTarget) QuotaOwner { return QuotaOwner{UserID: t.OwnerID, OrgID: t.OrgID} }

// A zero limit is not set.
type QuotaUsage struct {
	Repos  int
	Bytes  int64
	LFS    int64
	Limits config.QuotaLimits
}

func (u QuotaUsage) Summary() string {
	var parts []string
	if u.Limits.Repos > 0 {
		parts = append(parts, fmt.Sprintf("Repositories %d of %d", u.Repos, u.Limits.Repos))
	}
	if u.Limits.StorageBytes > 0 {
		parts = append(parts, fmt.Sprintf("Storage %s of %s", FormatBytes(u.Bytes), FormatBytes(u.Limits.StorageBytes)))
	}
	if u.Limits.LFSBytes > 0 {
		parts = append(parts, fmt.Sprintf("LFS %s of %s", FormatBytes(u.LFS), FormatBytes(u.Limits.LFSBytes)))
	}
	return strings.Join(parts, " · ")
}

func FormatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for x := n / unit; x >= unit; x /= unit {
		div *= unit
		exp++
	}
	v := fmt.Sprintf("%.1f", float64(n)/float64(div))
	return strings.TrimSuffix(v, ".0") + " " + string("KMGTPE"[exp]) + "iB"
}

// Every method is a no-op on a nil receiver, so tests that don't exercise quotas leave it unset.
type QuotaService struct {
	repos *store.RepoStore
	users *store.UserStore
	lfs   *store.LFSStore
	cfg   config.QuotaConfig
	root  string

	reserving sync.Mutex

	mu       sync.Mutex
	sizing   map[int64]*sizeJob
	reserved map[QuotaOwner]int64
	wg       sync.WaitGroup
}

type sizeJob struct {
	owner, name string
	again       bool
	stored      []reservation
}

type reservation struct {
	owner QuotaOwner
	bytes int64
}

func NewQuotaService(repos *store.RepoStore, users *store.UserStore, cfg config.QuotaConfig, reposRoot string) *QuotaService {
	return &QuotaService{repos: repos, users: users, cfg: cfg, root: reposRoot, sizing: map[int64]*sizeJob{}, reserved: map[QuotaOwner]int64{}}
}

func (q *QuotaService) limits(ctx context.Context, o QuotaOwner) (config.QuotaLimits, error) {
	if o.OrgID != 0 {
		return q.cfg.Org, nil
	}
	if q.cfg.User == (config.QuotaLimits{}) {
		return q.cfg.User, nil
	}
	u, err := q.users.GetByID(ctx, o.UserID)
	if err != nil {
		return config.QuotaLimits{}, fmt.Errorf("load quota owner: %w", err)
	}
	if u.IsSuperadmin {
		return config.QuotaLimits{}, nil
	}
	return q.cfg.User, nil
}

func (q *QuotaService) Usage(ctx context.Context, o QuotaOwner) (QuotaUsage, error) {
	if q == nil {
		return QuotaUsage{}, nil
	}
	limits, err := q.limits(ctx, o)
	if err != nil {
		return QuotaUsage{}, err
	}
	repos, bytes, err := q.repos.OwnerUsage(ctx, o.UserID, o.OrgID)
	if err != nil {
		return QuotaUsage{}, err
	}
	u := QuotaUsage{Repos: repos, Bytes: bytes, Limits: limits}
	if q.lfs != nil && limits.LFSBytes > 0 {
		u.LFS, err = q.lfs.OwnerBytes(ctx, o.UserID, o.OrgID)
	}
	return u, err
}

func (q *QuotaService) WithLFS(lfs *store.LFSStore) *QuotaService {
	q.lfs = lfs
	return q
}

// Concurrent links can each pass and together overshoot.
func (q *QuotaService) CheckLFS(ctx context.Context, o QuotaOwner, objects map[string]int64) error {
	if q == nil || q.lfs == nil || len(objects) == 0 {
		return nil
	}
	limits, err := q.limits(ctx, o)
	if err != nil || limits.LFSBytes <= 0 {
		return err
	}
	used, err := q.lfs.OwnerBytes(ctx, o.UserID, o.OrgID)
	if err != nil {
		return err
	}
	oids := make([]string, 0, len(objects))
	for oid := range objects {
		oids = append(oids, oid)
	}
	held, err := q.lfs.OwnerLinked(ctx, o.UserID, o.OrgID, oids)
	if err != nil {
		return err
	}
	var adding int64
	for oid, size := range objects {
		if !held[oid] {
			adding += size
		}
	}
	if adding > 0 && used+adding > limits.LFSBytes {
		return &QuotaError{LFS: true, Used: used, Limit: limits.LFSBytes}
	}
	return nil
}

// It checks and the caller creates afterwards, so creates racing each other can overshoot by as many as run at once.
func (q *QuotaService) CheckNewRepo(ctx context.Context, o QuotaOwner) error {
	if q == nil {
		return nil
	}
	limits, err := q.limits(ctx, o)
	if err != nil || limits.Repos <= 0 {
		return err
	}
	repos, _, err := q.repos.OwnerUsage(ctx, o.UserID, o.OrgID)
	if err != nil {
		return err
	}
	if repos >= limits.Repos {
		return &QuotaError{Used: int64(repos), Limit: int64(limits.Repos)}
	}
	return nil
}

func (q *QuotaService) usedStorage(ctx context.Context, o QuotaOwner) (used, limit int64, err error) {
	limits, err := q.limits(ctx, o)
	if err != nil || limits.StorageBytes <= 0 {
		return 0, 0, err
	}
	// Read first: a measurement is stored before what it covers stops being reserved.
	q.mu.Lock()
	reserved := q.reserved[o]
	q.mu.Unlock()
	_, used, err = q.repos.OwnerUsage(ctx, o.UserID, o.OrgID)
	return used + reserved, limits.StorageBytes, err
}

// reserve holds bytes of o's free space until stored is called, and then until the repository is measured. Only what
// this process reserves is seen.
func (q *QuotaService) reserve(ctx context.Context, o QuotaOwner, bytes int64) (stored func(*model.Repository), err error) {
	if q == nil {
		return func(*model.Repository) {}, nil
	}
	q.reserving.Lock()
	defer q.reserving.Unlock()
	used, limit, err := q.usedStorage(ctx, o)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		return func(*model.Repository) {}, nil
	}
	if left := limit - used; bytes > left {
		return nil, &gittransport.NoRoomError{Left: left, Reason: &QuotaError{Storage: true, Used: used, Limit: limit}}
	}
	q.mu.Lock()
	q.reserved[o] += bytes
	q.mu.Unlock()
	return func(repo *model.Repository) {
		if r := (reservation{o, bytes}); repo == nil {
			q.release([]reservation{r})
		} else {
			q.recompute(repo, r)
		}
	}, nil
}

func (q *QuotaService) release(rs []reservation) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, r := range rs {
		if q.reserved[r.owner] -= r.bytes; q.reserved[r.owner] <= 0 {
			delete(q.reserved, r.owner)
		}
	}
}

// limitPacks adds to l what bounds the packs that come in for repo. account is 0 for a pusher that is no user.
func (q *QuotaService) limitPacks(l gittransport.PackLimits, repo *model.Repository, account int64) gittransport.PackLimits {
	switch {
	case account != 0:
		l.Account = account
	case repo.OrgID != 0:
		l.Account = -repo.OrgID
	default:
		l.Account = repo.OwnerID
	}
	l.Reserve = func(ctx context.Context, bytes int64) (func(), error) {
		stored, err := q.reserve(ctx, RepoQuotaOwner(repo), bytes)
		if err != nil {
			return nil, err
		}
		return func() { stored(repo) }, nil
	}
	return l
}

func (q *QuotaService) CheckStorage(ctx context.Context, repo *model.Repository) error {
	if q == nil {
		return nil
	}
	used, limit, err := q.usedStorage(ctx, RepoQuotaOwner(repo))
	if err != nil {
		return err
	}
	if limit > 0 && used >= limit {
		return &QuotaError{Storage: true, Used: used, Limit: limit}
	}
	return nil
}

// limiter has already read cmds from the push. The returned refusal is for the caller to send only if limiter.Exceeded
// afterwards; it does not mean the push is over quota.
func (q *QuotaService) CapPush(ctx context.Context, repo *model.Repository, cmds []*packp.Command, limiter *gittransport.LimitedReadCloser) (*QuotaError, error) {
	if q == nil || onlyDeletes(cmds) {
		return nil, nil
	}
	used, limit, err := q.usedStorage(ctx, RepoQuotaOwner(repo))
	if err != nil || limit <= 0 {
		return nil, err
	}
	if !limiter.LimitTo(limit - used) {
		return nil, nil
	}
	return &QuotaError{Storage: true, Used: used, Limit: limit}, nil
}

func onlyDeletes(cmds []*packp.Command) bool {
	for _, c := range cmds {
		if c.Action() != packp.Delete {
			return false
		}
	}
	return true
}

// Runs in the background. Calls for a repo already being measured collapse into one more pass.
func (q *QuotaService) Recompute(repo *model.Repository) {
	if q == nil || repo == nil {
		return
	}
	q.recompute(repo)
}

func (q *QuotaService) recompute(repo *model.Repository, stored ...reservation) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if job, running := q.sizing[repo.ID]; running {
		job.owner, job.name, job.again = repo.OwnerName, repo.Name, true
		job.stored = append(job.stored, stored...)
		return
	}
	job := &sizeJob{owner: repo.OwnerName, name: repo.Name, stored: stored}
	q.sizing[repo.ID] = job
	q.wg.Add(1)
	concurrency.Go("quota.recompute", func() {
		defer q.wg.Done()
		q.measureUntilIdle(repo.ID, job)
	})
}

func (q *QuotaService) measureUntilIdle(id int64, job *sizeJob) {
	for {
		q.mu.Lock()
		owner, name := job.owner, job.name
		stored := job.stored
		job.again, job.stored = false, nil
		q.mu.Unlock()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		if err := q.measure(ctx, id, owner, name); err != nil {
			slog.Error("quota: measure repo size", "repo_id", id, "owner", owner, "name", name, "error", err)
		}
		cancel()
		q.release(stored)

		q.mu.Lock()
		if !job.again {
			delete(q.sizing, id)
			q.mu.Unlock()
			return
		}
		q.mu.Unlock()
	}
}

func (q *QuotaService) measure(ctx context.Context, id int64, owner, name string) error {
	gitDir, wikiDir := repoDirs(q.root, owner, name)
	size, err := DirSize(gitDir, wikiDir)
	if err != nil {
		return err
	}
	return q.repos.SetSize(ctx, id, size)
}

func (q *QuotaService) Wait() {
	if q != nil {
		q.wg.Wait()
	}
}

func (q *QuotaService) Backfill(ctx context.Context) {
	if q == nil {
		return
	}
	pending, err := q.repos.ListUnmeasured(ctx)
	if err != nil {
		slog.Error("quota: list unmeasured repos", "error", err)
		return
	}
	for _, r := range pending {
		if ctx.Err() != nil {
			return
		}
		if err := q.measure(ctx, r.ID, r.OwnerName, r.Name); err != nil {
			slog.Error("quota: backfill repo size", "repo_id", r.ID, "owner", r.OwnerName, "name", r.Name, "error", err)
		}
	}
	if len(pending) > 0 {
		slog.Info("quota: measured repository sizes", "repos", len(pending))
	}
}

// A dir that doesn't exist counts 0, and so does a file that vanishes mid-walk, as a push or gc may remove one.
func DirSize(dirs ...string) (int64, error) {
	var total int64
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			if !d.Type().IsRegular() || gittransport.IsUnfinishedPack(dir, path) {
				return nil
			}
			info, err := d.Info()
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			total += info.Size()
			return nil
		})
		if err != nil {
			return 0, fmt.Errorf("measure %s: %w", dir, err)
		}
	}
	return total, nil
}
