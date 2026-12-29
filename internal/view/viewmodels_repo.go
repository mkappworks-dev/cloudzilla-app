package view

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

type RepoData struct {
	BasePage
	Repo              model.Repository
	Owner             string
	RepoName          string
	CloneHTTP         string
	CloneSSH          string
	CloneHidesPrivate bool
	Symbols           components.SymbolSource
	CanWrite          bool
	CanManage         bool
	ReadmeHTML        string
	StarCount         int
	IsStarred         bool
	WatchLevel        string
	ForkCount         int
	IsFork            bool
	ForkOfPath        string
	LatestRelease     *model.Release
	Topics            []model.Topic
	IsArchived        bool
	Mirror            *MirrorBanner
	Importing         *ImportBanner
	ImportedFrom      *ImportedFrom
	ForkSync          *ForkSyncStrip
	Languages         []components.LangBarItem
	TopContribs       []service.ContributorStat
	ContribCount      int
	Releases          []model.Release
	ReleaseCount      int
	Packages          []model.PackageSummary
	PackageCount      int
	Heatmap           map[time.Time]int
	Entries           []service.TreeEntryWithLastCommit
	LatestCommit      TreeLatestCommit
	ReadmeName        string
	Branches          []service.BranchInfo
	Tags              []service.TagInfo
	BranchCount       int
	TagCount          int
	CommitCount       int
	AllFiles          []string
}

const ForkSyncCountCap = 1000

type ForkSyncStrip struct {
	ParentPath   string
	ParentURL    string
	ParentBranch string
	Branch       string
	Ahead        int
	Behind       int
	SyncURL      string
	CompareURL   string
}

func ForkSyncCount(n int) string {
	if n >= ForkSyncCountCap {
		return strconv.Itoa(ForkSyncCountCap) + "+"
	}
	return strconv.Itoa(n)
}

func ForkSyncCommits(n int) string {
	if n == 1 {
		return "1 commit"
	}
	return ForkSyncCount(n) + " commits"
}

type NewFileData struct {
	BasePage
	Owner    string
	RepoName string
	Ref      string
	Dir      string
	Path     string
	Content  string
	Message  string
	Error    string
	Secret   *SecretBlock
	CommitTarget
	RefExists bool
}

type UploadFilesData struct {
	BasePage
	Owner         string
	RepoName      string
	Ref           string
	Folder        string
	Message       string
	Error         string
	Problems      []UploadProblem
	Chosen        []string
	ChosenPartial bool
	CommitTarget
	RefExists    bool
	MaxBodyBytes int64
}

type UploadProblem struct {
	Path, Reason, AlertURL string
}

type CommitTarget struct {
	Target          string
	DirectRefusal   string
	NewBranch       string
	SuggestedBranch string
	BranchError     string
	MessagePattern  string
}

type EditFileData struct {
	BasePage
	Owner        string
	RepoName     string
	Ref          string
	Path         string
	BlobSHA      string
	NewPath      string
	Content      string
	Message      string
	Error        string
	Secret       *SecretBlock
	ContentError string
	Notice       string
	Upstream     *service.FileDiff
	UpstreamSHA  string
	CommitTarget
	PathRefusal string
}

func (d CommitTarget) NewBranchSelected() bool {
	return d.Target == "branch" || d.DirectRefusal != ""
}

type EditPreviewData struct {
	Diff             service.FileDiff
	Unchanged        bool
	UnchangedMessage string
}

type RepoNewData struct {
	BasePage
	OwnedOrgs          []model.Organization
	GitignoreTemplates []string
	LicenseTemplates   []service.License

	DefaultName       string
	DefaultPrivate    bool
	DefaultInitReadme bool
	DefaultOwner      string
}

type ForkOwner struct {
	Name           string
	DisabledReason string
}

type RepoForkData struct {
	BasePage
	SourceOwner   string
	SourceName    string
	Description   string
	Private       bool
	DefaultBranch string
	Owners        []ForkOwner
	ExistingForks []RepoRef
}

type ReleaseView struct {
	model.Release
	IsLatest       bool
	DiffURL        string
	BodyHTML       string
	Long           bool
	Assets         []model.ReleaseAsset
	TotalDownloads int64
	Expanded       bool
}

func ExpandLatestRelease(rels []ReleaseView) {
	if len(rels) > 0 {
		rels[max(slices.IndexFunc(rels, func(r ReleaseView) bool { return r.IsLatest }), 0)].Expanded = true
	}
}

type ReleasesData struct {
	BasePage
	Repo     model.Repository
	Owner    string
	RepoName string
	Releases []ReleaseView
	CanWrite bool
}

type ReleaseNewData struct {
	BasePage
	Repo          model.Repository
	Owner         string
	RepoName      string
	Branches      []service.BranchInfo
	Tags          []string
	MaxAssetBytes int64
	MaxAssets     int
}

type ReleaseBodyCardData struct {
	Owner     string
	RepoName  string
	ReleaseID int64
	Body      string
	BodyHTML  string
	CanWrite  bool
	Editing   bool
}

type ReleaseDetailData struct {
	BasePage
	Repo          model.Repository
	Owner         string
	RepoName      string
	Release       model.Release
	BodyHTML      string
	CanWrite      bool
	IsLatest      bool
	CommitSHA     string
	Assets        []model.ReleaseAsset
	MaxAssetBytes int64
	MaxAssets     int
}

type CISettings struct {
	Enabled                bool
	Private, SharesSources bool
	Secrets                []model.CISecret
	HasKey                 bool
	Base                   string
	ActionsURL             string
	Inherited              []model.CISecret
	OrgName                string
	Environment            string
	Environments           []model.CIEnvironment
}

type CIEnvironmentData struct {
	BasePage
	Repo        model.Repository
	Environment model.CIEnvironment
	Secrets     CISettings
	Back        string
}

type CICaches struct {
	Base      string
	RepoPath  string
	Cap       int64
	Retention time.Duration
	Use       model.CICacheUse
	Recent    []model.CICache
}

type RepoSettingsData struct {
	BasePage
	Repo              model.Repository
	PullSettings      model.PullSettings
	Contributions     ContributionSettings
	CodeNavigation    bool
	Owner             string
	RepoName          string
	Webhooks          []model.Webhook
	OrgWebhooks       bool
	Collabs           []model.Permission
	TeamGrants        []model.TeamRepoGrant
	Labels            []model.Label
	DeployKeys        []model.DeployKey
	BranchProtections []*model.BranchProtection
	TagProtections    []*model.TagProtection
	PushRules         model.PushRules
	Branches          []string
	CanManage         bool
	IsOwner           bool
	PendingTransfer   *model.RepoTransfer
	Mirror            *MirrorSettings
	PushMirrors       *PushMirrorSettings
	SecretRules       *SecretRulesData
	Runners           *RunnersFragData
	CI                *CISettings
	CICaches          *CICaches
	Confirm           components.ConfirmFactors
}

type ContributionSettings struct {
	Owner    string
	RepoName string
	Levels   model.ContributionLevels
	Approved []model.ApprovedContributor
	Bans     []model.RepoBan
	Requests []model.DeletionRequest
	Waiting  int
	Private  bool
	InOrg    bool
}

type RepoTransfersData struct {
	BasePage
	Transfers []IncomingRepoTransfer
}

type IncomingRepoTransfer struct {
	model.RepoTransfer
	Collaborators []model.Permission
}

type BranchProtectionsFragData struct {
	Owner     string
	RepoName  string
	RepoID    int64
	Rules     []*model.BranchProtection
	CanManage bool
}

type TagProtectionsFragData struct {
	Owner    string
	RepoName string
	Rules    []*model.TagProtection
}

func TagRuleDialogID(ruleID int64) string {
	if ruleID == 0 {
		return "tag-rule-new"
	}
	return "tag-rule-" + strconv.FormatInt(ruleID, 10)
}

func PushRuleErrorID(field string) string {
	return "push-rules-" + strings.ReplaceAll(field, "_", "-") + "-error"
}

type DeployKeysFragData struct {
	Owner      string
	RepoName   string
	RepoID     int64
	DeployKeys []model.DeployKey
	CanManage  bool
}

type WebhooksFragData struct {
	Owner     string
	RepoName  string
	RepoID    int64
	Webhooks  []model.Webhook
	CanManage bool
}

func (d WebhooksFragData) HooksPath() string { return hooksPath(d.Owner, d.RepoName) }

func (d WebhooksFragData) Subject() string {
	if d.RepoName == "" {
		return d.Owner
	}
	return d.RepoName
}

func hooksPath(owner, repoName string) string {
	if repoName == "" {
		return "/api/v1/orgs/" + owner + "/hooks"
	}
	return "/api/v1/repos/" + owner + "/" + repoName + "/hooks"
}

type WebhookDeliveriesFragData struct {
	Owner      string
	RepoName   string
	WebhookID  int64
	Deliveries []model.WebhookDelivery
	CanManage  bool
}

func (d WebhookDeliveriesFragData) HooksPath() string { return hooksPath(d.Owner, d.RepoName) }

type RefsData struct {
	BasePage
	Repo             model.Repository
	Owner            string
	RepoName         string
	ShowTags         bool
	NewBranchSources []service.BranchInfo
	NewBranchTags    []service.TagInfo
	BranchList       BranchesFragData
	Tags             TagsFragData
	CanWrite         bool
}

type BranchesFragData struct {
	Owner         string
	RepoName      string
	Rows          []service.BranchRow
	Total         int
	Page          int
	PageSize      int
	Query         string
	Sort          string
	CanWrite      bool
	DefaultBranch string
	HeadPulls     map[string]service.HeadPulls
	Private       map[string]service.PrivateBranchInfo
	MayHide       map[string]bool
	OpenList      int64
	AllCount      int
}

type TagsFragData struct {
	Owner       string
	RepoName    string
	Tags        []service.TagInfo
	CanWrite    bool
	Undeletable map[string]bool
	Releases    map[string]string
	AllCount    int
	Total       int
	Page        int
	PageSize    int
	Query       string
}

type TreeData struct {
	BasePage
	Repo              model.Repository
	Owner             string
	RepoName          string
	Ref               string
	Path              string
	Breadcrumbs       []service.BreadcrumbPart
	Entries           []service.TreeEntryWithLastCommit
	RefsURL           string
	Branches          []service.BranchInfo
	Tags              []service.TagInfo
	CanManage         bool
	Sidebar           []components.TreeNode
	SidebarHidden     bool
	ExpandAllURL      string
	LatestCommit      TreeLatestCommit
	CanAddFile        bool
	AddRef            string
	CloneHTTP         string
	CloneSSH          string
	CloneHidesPrivate bool
	AllFiles          []string
	Symbols           components.SymbolSource
}

type TreeLatestCommit struct {
	SHA       string
	Message   string
	Author    string
	AuthorURL string
	CommitURL string
	Timestamp time.Time
	Signature service.SignatureResult
	CI        components.CIBadge
}

type BlobData struct {
	BasePage
	Repo          model.Repository
	Owner         string
	RepoName      string
	Ref           string
	Path          string
	Breadcrumbs   []service.BreadcrumbPart
	Branches      []service.BranchInfo
	Tags          []service.TagInfo
	Lines         []service.CodeLine
	IsBinary      bool
	IsImage       bool
	Size          int64
	LFSOID        string
	BlameURL      string
	RawURL        string
	EditURL       string
	DeleteURL     string
	BlobSHA       string
	CanEdit       bool
	CanDelete     bool
	CanManage     bool
	Sidebar       []components.TreeNode
	SidebarHidden bool
	ExpandAllURL  string
	LatestCommit  TreeLatestCommit
	MarkdownHTML  string
	Plain         bool
	Symbols       components.SymbolSource
	Outline       components.OutlineSource
}

type BlameData struct {
	BasePage
	Repo         model.Repository
	Owner        string
	RepoName     string
	Ref          string
	Path         string
	Breadcrumbs  []service.BreadcrumbPart
	Branches     []service.BranchInfo
	Tags         []service.TagInfo
	Lines        []service.BlameLine
	Usernames    map[string]string
	BlobURL      string
	Contributors int
	CanManage    bool
	Symbols      components.SymbolSource
}

type CommitsData struct {
	BasePage
	Repo             model.Repository
	Owner            string
	RepoName         string
	Log              *service.CommitLog
	RefsURL          string
	CI               map[string]components.CIBadge
	Filter           components.HistoryFilterData
	PrevURL, NextURL string
	Truncated        bool
	Scanned          int
}

type CommitData struct {
	BasePage
	Repo           model.Repository
	Owner          string
	RepoName       string
	Commit         *service.CommitDetail
	AuthorUsername string
	Statuses       []model.CommitStatus
	Symbols        components.DiffSymbols
}

const LargeDiffLines = 400

func CollapseByDefault(f service.FileDiff) bool {
	return !f.IsBinary && len(f.Hunks) > 0 && f.Added+f.Deleted > LargeDiffLines
}

type RepoCollaboratorsFragData struct {
	Owner      string
	RepoName   string
	RepoID     int64
	Collabs    []model.Permission
	TeamGrants []model.TeamRepoGrant
	CanManage  bool
	IsOwner    bool
	Banned     map[int64]bool
}

func BannedIDs(bans []model.RepoBan) map[int64]bool {
	ids := make(map[int64]bool, len(bans))
	for _, b := range bans {
		ids[b.UserID] = true
	}
	return ids
}

type RepoLabelsFragData struct {
	Owner    string
	RepoName string
	RepoID   int64
	Labels   []model.Label
	CanWrite bool
}

type StarButtonData struct {
	Owner     string
	RepoName  string
	RepoID    int64
	Count     int
	IsStarred bool
	LoggedIn  bool
}

type WatchButtonData struct {
	Owner    string
	RepoName string
	RepoID   int64
	Level    string
	LoggedIn bool
	Count    int
}

type RepoTopicsFragData struct {
	Owner     string
	RepoName  string
	RepoID    int64
	Topics    []model.Topic
	CanManage bool
}

type RepoImportData struct {
	BasePage
	OwnedOrgs       []model.Organization
	Form            ImportForm
	MirrorIntervals []IntervalOption
	Error           string
}

type ImportForm struct {
	URL, AuthUsername, Owner, Name, Description, Provider, MirrorInterval string
	Private, Mirror, PublicConfirmed                                      bool
	Issues, Pulls, Wiki, Releases, Discussions, Packages                  bool
}

func (f ImportForm) HasMetadata() bool {
	return f.Issues || f.Pulls || f.Wiki || f.Releases || f.Discussions || f.Packages
}

type IntervalOption struct {
	Value, Label string
	Selected     bool
}

type RepoImportStatusData struct {
	BasePage
	Job           service.ImportJob
	Kinds         []ImportKindRow
	Problems      []ImportProblem
	LeftOut       []model.ImportLeftOut
	TotalProblems int
	Listed        int
	CanRetry      bool
	RetryError    string
}

type InviteListData struct {
	Owner, RepoName string
	List            service.InviteListDetail
	Changed         bool
}

type MakePrivateData struct {
	Owner, RepoName string
	Plan            service.PrivatePlan
}

type PullAudience struct {
	ListID    int64
	Names     []string
	Manages   bool
	CanReveal bool
}
