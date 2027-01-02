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

// Every git-content write calls it, whatever the caller's role.
func CheckContentWritable(repo *model.Repository) error {
	switch {
	case repo.IsArchived:
		return ErrRepoArchived
	case repo.IsMirror:
		return ErrRepoMirror
	}
	return nil
}

func PushRefusal(err error) string {
	if errors.Is(err, ErrRepoMirror) {
		return "Repository is a mirror and is read-only."
	}
	return "Repository is archived and read-only."
}

// The rules keep a name safe for filesystem use and URL routing.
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

type HeadPull = store.HeadPull

// Hidden counts the pull requests in repositories the viewer cannot read, which are never named.
type HeadPulls struct {
	Here, Elsewhere []HeadPull
	Hidden          int
}

type RepoService struct {
	defaultBranchMoved func(ctx context.Context, repoID int64)
	lfs                *store.LFSStore
	repos              *store.RepoStore
	users              *store.UserStore
	noreplyHost        string
	commits            serverCommitter
	orgs               *store.OrgStore
	contributorStats   *ContributorStatsService
	code               *CodeService
	language           *LanguageService
	pulls              *store.PullStore
	transfers          *store.RepoTransferStore
	aliases            *store.RepoAliasStore
	mirrors            *store.MirrorStore
	symbols            *SymbolService
	quota              *QuotaService
	attachments        *AttachmentService
	releaseAssets      *ReleaseAssetService
	packages           *PackageService
	workflowLogs       *WorkflowLogService
	afterMove          func(old model.Repository)
	bans               *store.ContributionStore
	catchUp            func(ctx context.Context, base *model.Repository, userID int64)
	// outrun turns off an auto-merge that is on for an older head.
	outrun func(ctx context.Context, base *model.Repository, pullID, pusherID int64)
	cfg    config.GitConfig
}

func (s *RepoService) WithBans(bans *store.ContributionStore) *RepoService {
	s.bans = bans
	return s
}

// f runs in the background with the repository as it was before each rename or transfer.
func (s *RepoService) WithAfterMove(f func(old model.Repository)) *RepoService {
	s.afterMove = f
	return s
}

func NewRepoService(repos *store.RepoStore, users *store.UserStore, orgs *store.OrgStore, contributorStats *ContributorStatsService, code *CodeService, cfg config.GitConfig) *RepoService {
	return &RepoService{repos: repos, users: users, orgs: orgs, contributorStats: contributorStats, code: code, cfg: cfg, noreplyHost: defaultNoreplyHost}
}

func (s *RepoService) WithServerCommits(c serverCommitter) *RepoService {
	s.commits = c
	return s
}

func (s *RepoService) WithNoreplyHostFrom(baseURL string) *RepoService {
	s.noreplyHost = noreplyHostFromBaseURL(baseURL)
	return s
}

func (s *RepoService) WithReleaseAssets(a *ReleaseAssetService) *RepoService {
	s.releaseAssets = a
	return s
}

func (s *RepoService) WithPackages(p *PackageService) *RepoService {
	s.packages = p
	return s
}

func (s *RepoService) WithWorkflowLogs(l *WorkflowLogService) *RepoService {
	s.workflowLogs = l
	return s
}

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

func (s *RepoService) WithSymbols(symbols *SymbolService) *RepoService {
	s.symbols = symbols
	return s
}

func (s *RepoService) WithMirrorStore(m *store.MirrorStore) *RepoService {
	s.mirrors = m
	return s
}

func (s *RepoService) WithQuota(q *QuotaService) *RepoService {
	s.quota = q
	return s
}

func (s *RepoService) CheckNewRepoQuota(ctx context.Context, t RepoTarget) error {
	return s.quota.CheckNewRepo(ctx, targetQuotaOwner(t))
}

func (s *RepoService) WithPullStore(pulls *store.PullStore) *RepoService {
	s.pulls = pulls
	return s
}

func (s *RepoService) ListVisibleTo(ctx context.Context, viewerID *int64) ([]model.Repository, error) {
	if viewerID == nil {
		return s.repos.ListPublic(ctx)
	}
	return s.repos.ListReadableBy(ctx, *viewerID)
}

func (s *RepoService) CountForUser(ctx context.Context, userID int64) (int, error) {
	return s.repos.CountForUser(ctx, userID)
}

func (s *RepoService) CountListedForUser(ctx context.Context, userID int64) (int, error) {
	return s.repos.CountListedForUser(ctx, userID)
}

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

// Call only after Get missed. Visibility is the caller's to check, as with Get.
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

// It doesn't record a use: the callers ask adminmode.Override only once the unfiltered list shows something the
// ordinary check hid.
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
