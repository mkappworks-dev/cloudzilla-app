package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/mkappworks-dev/cloudzilla-app/internal/adminmode"
	"regexp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var validNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

var ErrInvalidRepoName = errors.New("invalid repository name")

var ErrInvalidDefaultBranch = errors.New("invalid default branch")

var (
	ErrRepoArchived = errors.New("repository is archived")
	ErrRepoMirror   = errors.New("repository is a pull mirror")
)

// CheckContentWritable refuses any change to a repo's refs or commits. Every
// git-content write calls it, whatever the caller's role.
func CheckContentWritable(repo *model.Repository) error {
	switch {
	case repo.IsArchived:
		return ErrRepoArchived
	case repo.IsMirror:
		return ErrRepoMirror
	}
	return nil
}

// PushRefusal is what a git client shows for a push CheckContentWritable refuses.
func PushRefusal(err error) string {
	if errors.Is(err, ErrRepoMirror) {
		return "Repository is a mirror and is read-only."
	}
	return "Repository is archived and read-only."
}

// ValidateName checks that a repository or owner name is safe for filesystem
// use and URL routing. Names must start with an alphanumeric character and
// contain only alphanumeric, dot, underscore, or hyphen characters.
func ValidateName(name string) error {
	if len(name) == 0 || len(name) > 100 {
		return fmt.Errorf("%w: must be 1-100 characters", ErrInvalidRepoName)
	}
	if !validNameRe.MatchString(name) {
		return fmt.Errorf("%w: contains invalid characters", ErrInvalidRepoName)
	}
	if name == "." || name == ".." {
		return fmt.Errorf("%w: reserved", ErrInvalidRepoName)
	}
	return nil
}

// RepoService manages repository creation, access control, and git directory lifecycle.
type HeadPull = store.HeadPull

// HeadPulls are the open pull requests that use one branch as their head. Hidden counts those in repositories the viewer
// cannot read, which are never named.
type HeadPulls struct {
	Here, Elsewhere []HeadPull
	Hidden          int
}

type RepoService struct {
	lfs              *store.LFSStore
	repos            *store.RepoStore
	users            *store.UserStore
	noreplyHost      string
	commits          serverCommitter
	orgs             *store.OrgStore
	contributorStats *ContributorStatsService
	code             *CodeService
	language         *LanguageService
	pulls            *store.PullStore
	transfers        *store.RepoTransferStore
	aliases          *store.RepoAliasStore
	mirrors          *store.MirrorStore
	quota            *QuotaService
	attachments      *AttachmentService
	releaseAssets    *ReleaseAssetService
	packages         *PackageService
	workflowLogs     *WorkflowLogService
	afterMove        func(old model.Repository)
	cfg              config.GitConfig
}

// WithAfterMove calls f in the background with the repository as it was before each rename or transfer.
func (s *RepoService) WithAfterMove(f func(old model.Repository)) *RepoService {
	s.afterMove = f
	return s
}

// The code service may be nil in tests that do not exercise contributor queries.
func NewRepoService(repos *store.RepoStore, users *store.UserStore, orgs *store.OrgStore, contributorStats *ContributorStatsService, code *CodeService, cfg config.GitConfig) *RepoService {
	return &RepoService{repos: repos, users: users, orgs: orgs, contributorStats: contributorStats, code: code, cfg: cfg, noreplyHost: defaultNoreplyHost}
}

// WithServerCommits sets how the repository initial commit is committed and signed.
func (s *RepoService) WithServerCommits(c serverCommitter) *RepoService {
	s.commits = c
	return s
}

func (s *RepoService) WithNoreplyHostFrom(baseURL string) *RepoService {
	s.noreplyHost = noreplyHostFromBaseURL(baseURL)
	return s
}

// WithReleaseAssets removes a purged repo's release asset objects.
func (s *RepoService) WithReleaseAssets(a *ReleaseAssetService) *RepoService {
	s.releaseAssets = a
	return s
}

// WithPackages removes a purged repo's generic package objects.
func (s *RepoService) WithPackages(p *PackageService) *RepoService {
	s.packages = p
	return s
}

// WithWorkflowLogs removes a purged repo's Job logs and artifacts.
func (s *RepoService) WithWorkflowLogs(l *WorkflowLogService) *RepoService {
	s.workflowLogs = l
	return s
}

// WithAttachments removes a purged repo's attachments.
func (s *RepoService) WithAttachments(a *AttachmentService) *RepoService {
	s.attachments = a
	return s
}

func (s *RepoService) WithLanguageService(lang *LanguageService) *RepoService {
	s.language = lang
	return s
}

func (s *RepoService) WithAliasStore(a *store.RepoAliasStore) *RepoService {
	s.aliases = a
	return s
}

// WithMirrorStore lets RenameRepo see a running sync.
func (s *RepoService) WithMirrorStore(m *store.MirrorStore) *RepoService {
	s.mirrors = m
	return s
}

func (s *RepoService) WithQuota(q *QuotaService) *RepoService {
	s.quota = q
	return s
}

// CheckNewRepoQuota lets a caller refuse a repo for t before doing the work of creating it.
func (s *RepoService) CheckNewRepoQuota(ctx context.Context, t RepoTarget) error {
	return s.quota.CheckNewRepo(ctx, targetQuotaOwner(t))
}

func (s *RepoService) WithPullStore(pulls *store.PullStore) *RepoService {
	s.pulls = pulls
	return s
}

// ListVisibleTo is CanRead applied to every repo; viewerID is nil for anonymous viewers.
func (s *RepoService) ListVisibleTo(ctx context.Context, viewerID *int64) ([]model.Repository, error) {
	if viewerID == nil {
		return s.repos.ListPublic(ctx)
	}
	return s.repos.ListReadableBy(ctx, *viewerID)
}

func (s *RepoService) CountForUser(ctx context.Context, userID int64) (int, error) {
	return s.repos.CountForUser(ctx, userID)
}

// CountListedForUser counts the repositories ListForUser lists under "all".
func (s *RepoService) CountListedForUser(ctx context.Context, userID int64) (int, error) {
	return s.repos.CountListedForUser(ctx, userID)
}

// scope is "owned", "collaborator", or "all" (default for any unknown value).
func (s *RepoService) ListForUser(ctx context.Context, userID int64, scope string) ([]model.Repository, error) {
	if scope != "owned" && scope != "collaborator" {
		scope = "all"
	}
	return s.repos.ListForUser(ctx, userID, scope)
}

func (s *RepoService) GetByID(ctx context.Context, id int64) (*model.Repository, error) {
	return s.repos.GetByID(ctx, id)
}

func (s *RepoService) FillPrimaryLanguage(ctx context.Context, repoID int64, lang string) error {
	return s.repos.FillPrimaryLanguage(ctx, repoID, lang)
}

func (s *RepoService) Get(ctx context.Context, owner, name string) (*model.Repository, error) {
	repo, err := s.repos.GetByOwnerName(ctx, owner, name)
	if err != nil {
		return nil, err
	}
	s.enrichForkInfo(ctx, repo)
	return repo, nil
}

// ResolveAlias is for callers that already missed on Get: it returns the live
// repo whose former path is owner/name, or sql.ErrNoRows. Visibility is the
// caller's to check, as with Get.
func (s *RepoService) ResolveAlias(ctx context.Context, owner, name string) (*model.Repository, error) {
	if s.aliases == nil {
		return nil, sql.ErrNoRows
	}
	repo, err := s.aliases.Resolve(ctx, owner, name)
	if err != nil {
		return nil, err
	}
	s.enrichForkInfo(ctx, repo)
	return repo, nil
}

func (s *RepoService) enrichForkInfo(ctx context.Context, repo *model.Repository) {
	if repo.ForkOfID == nil {
		return
	}
	orig, err := s.repos.GetByID(ctx, *repo.ForkOfID)
	if err != nil {
		return
	}
	repo.ForkOfOwner = orig.OwnerName
	repo.ForkOfName = orig.Name
}

func (s *RepoService) ListByOwner(ctx context.Context, ownerUsername string) ([]model.Repository, error) {
	return s.repos.GetByOwnerNameList(ctx, ownerUsername)
}

// ListByOwnerVisibleTo returns the owner's repositories filtered to those the
// viewer is allowed to see: public repos plus any private repo the viewer owns,
// administers as an org owner, or has been granted a collaborator role on.
// Pass nil for viewerID for anonymous viewers.
func (s *RepoService) ListByOwnerVisibleTo(ctx context.Context, ownerUsername string, viewerID *int64) ([]model.Repository, error) {
	repos, err := s.repos.ListByOwnerReadableBy(ctx, ownerUsername, storeViewer(viewerID))
	if err != nil || !adminModeFor(ctx, viewerID) {
		return repos, err
	}
	all, err := s.repos.GetByOwnerNameList(ctx, ownerUsername)
	if err != nil {
		return nil, err
	}
	if len(all) > len(repos) && adminmode.Override(ctx, *viewerID) {
		return all, nil
	}
	return repos, nil
}

// ListSwitcherNames returns up to limit names from ListByOwnerVisibleTo, newest first, and the full count.
func (s *RepoService) ListSwitcherNames(ctx context.Context, ownerUsername string, viewerID *int64, limit int) ([]string, int, error) {
	names, total, err := s.repos.ListNamesByOwnerReadableBy(ctx, ownerUsername, storeViewer(viewerID), false, limit)
	if err != nil || !adminModeFor(ctx, viewerID) {
		return names, total, err
	}
	allNames, allTotal, err := s.repos.ListNamesByOwnerReadableBy(ctx, ownerUsername, *viewerID, true, limit)
	if err != nil {
		return nil, 0, err
	}
	if allTotal > total && adminmode.Override(ctx, *viewerID) {
		return allNames, allTotal, nil
	}
	return names, total, nil
}

// adminModeFor reports whether viewerID carries admin mode, without recording a use: the callers ask
// adminmode.Override only once the unfiltered list shows something the ordinary check hid.
func adminModeFor(ctx context.Context, viewerID *int64) bool {
	st := adminmode.FromContext(ctx)
	return viewerID != nil && st != nil && st.UserID() == *viewerID
}

func storeViewer(viewerID *int64) int64 {
	if viewerID == nil {
		return 0
	}
	return *viewerID
}
