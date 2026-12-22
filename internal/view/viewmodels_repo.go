package view

import (
	"strconv"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

type RepoData struct {
	BasePage
	Repo          model.Repository
	Owner         string
	RepoName      string
	CloneHTTP     string
	CloneSSH      string
	CanWrite      bool
	CanManage     bool
	ReadmeHTML    string
	StarCount     int
	IsStarred     bool
	WatchLevel    string
	ForkCount     int
	IsFork        bool
	ForkOfPath    string
	LatestRelease *model.Release
	Topics        []model.Topic
	IsArchived    bool
	Mirror        *MirrorBanner
	ForkSync      *ForkSyncStrip
	Languages     []components.LangBarItem
	TopContribs   []service.ContributorStat
	ContribCount  int // every contributor; TopContribs holds the first few
	Releases      []model.Release
	Heatmap       map[time.Time]int
	Entries       []service.TreeEntryWithLastCommit
	LatestCommit  TreeLatestCommit
	ReadmeName    string
	Branches      []service.BranchInfo
	Tags          []service.TagInfo
	BranchCount   int
	TagCount      int
	CommitCount   int
	AllFiles      []string
}

// ForkSyncCountCap is where a ForkSyncStrip's counts stop: a longer history is shown as "1000+".
const ForkSyncCountCap = 1000

type ForkSyncStrip struct {
	ParentPath   string // owner/name
	ParentURL    string
	ParentBranch string
	Branch       string
	Ahead        int
	Behind       int
	SyncURL      string // empty unless the viewer may sync a branch that is behind
	CompareURL   string // what this branch would send upstream; empty when it has no commits of its own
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
	Dir      string // optional subdirectory the file lands in
	Path     string
	Content  string
	Message  string
	Error    string
	Secret   *SecretBlock
	CommitTarget
	// RefExists is false in an empty repository, where the first commit creates Ref and there is no branch to start
	// a new one from.
	RefExists bool
}

type UploadFilesData struct {
	BasePage
	Owner    string
	RepoName string
	Ref      string
	Folder   string // as typed: where the files land, blank for the root
	Message  string
	Error    string
	Problems []UploadProblem
	// Chosen names the files a refused submit carried: a file input can't be refilled, so the page asks for them again.
	Chosen []string
	// ChosenPartial is set when the read stopped before the last file and no file_path fields named them all.
	ChosenPartial bool
	CommitTarget
	// RefExists is false in an empty repository, as on NewFileData.
	RefExists bool
	// The form checks MaxBodyBytes before it sends.
	MaxBodyBytes int64
}

// Path is blank when no single file is at fault. AlertURL links a blocked secret's alert.
type UploadProblem struct {
	Path, Reason, AlertURL string
}

type CommitTarget struct {
	// Target is "direct" or "branch": where the commit goes. DirectRefusal is
	// why the displayed branch takes no direct commit, "" when it does.
	Target        string
	DirectRefusal string
	// NewBranch is the typed name, and SuggestedBranch the prefill the server
	// may renumber when it is taken by submit time.
	NewBranch       string
	SuggestedBranch string
	BranchError     string
}

// Path is the file being edited; NewPath, Content and Message are what the form shows.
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
	// Notice and Upstream are set when the file changed after the page
	// loaded: what the merge did, and the diff of what changed on the branch
	// (nil when it can't be shown).
	Notice   string
	Upstream *service.FileDiff
	// UpstreamSHA is the blob the user first opened, so a refusal after a
	// conflict can show the same upstream diff again.
	UpstreamSHA string
	CommitTarget
}

// A protected branch forces the new branch choice.
func (d CommitTarget) NewBranchSelected() bool {
	return d.Target == "branch" || d.DirectRefusal != ""
}

type EditPreviewData struct {
	Diff service.FileDiff
	// Unchanged means neither the path nor the content differs, so there is nothing to commit.
	Unchanged        bool
	UnchangedMessage string
}

type RepoNewData struct {
	BasePage
	OwnedOrgs          []model.Organization
	GitignoreTemplates []string
	LicenseTemplates   []service.License

	// Prefill values from query params (e.g. the profile-README CTA links here with
	// ?name=foo&visibility=public&init_readme=1).
	DefaultName       string
	DefaultPrivate    bool
	DefaultInitReadme bool
	// DefaultOwner preselects the owner dropdown, so a repo created from an org's page lands under it. Empty falls back to
	// the signed-in user.
	DefaultOwner string
}

type ForkOwner struct {
	Name           string
	DisabledReason string // "" when the fork may land here
}

type RepoForkData struct {
	BasePage
	SourceOwner   string
	SourceName    string
	Description   string
	Private       bool
	DefaultBranch string      // "" unless that branch exists: otherwise there is nothing to prune to
	Owners        []ForkOwner // the User first, then their Organizations; the User is disabled when they own the source
	ExistingForks []RepoRef
}

type ReleaseView struct {
	model.Release
	AuthorName string
	IsLatest   bool   // the newest published, non-draft, non-prerelease release
	DiffURL    string // compare URL vs the previous release; "" if no compare route
	BodyHTML   string
	// Long notes are cut off on the list, with a link to the release.
	Long           bool
	Assets         []model.ReleaseAsset
	TotalDownloads int64
	// Expanded releases show their notes and files; the rest fold them into a disclosure.
	Expanded bool
}

const expandedReleases = 3

// Drafts always open: only writers see them and are working on them.
func ExpandRecentReleases(rels []ReleaseView) {
	published := 0
	for i := range rels {
		if rels[i].IsDraft {
			rels[i].Expanded = true
			continue
		}
		rels[i].Expanded = published < expandedReleases
		published++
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
	Repo     model.Repository
	Owner    string
	RepoName string
	Branches []service.BranchInfo
	// Tags are the repository's existing tag names, which the Tag field offers and checks against.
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
	Repo       model.Repository
	Owner      string
	RepoName   string
	Release    model.Release
	BodyHTML   string
	CanWrite   bool
	AuthorName string
	IsLatest   bool                 // the newest published, non-draft, non-prerelease release
	CommitSHA  string               // full hash of the commit the tag points at; "" if tag cannot be resolved
	Assets     []model.ReleaseAsset // DownloadURL filled in
	// Upload limits, for the Add asset control's client-side checks; the server enforces them.
	MaxAssetBytes int64
	MaxAssets     int
}

type CISettings struct {
	Enabled bool
	Secrets []model.CISecret
	// HasKey is false when security.secret_key is unset, so secrets can't be saved.
	HasKey     bool
	Base       string
	ActionsURL string
	// Inherited are the owning organization's secrets, listed read-only on a repo's page.
	Inherited []model.CISecret
	// OrgName is set on an organization's own CI section, which has no CI switch.
	OrgName string
}

type RepoSettingsData struct {
	BasePage
	Repo              model.Repository
	PullSettings      model.PullSettings
	Owner             string
	RepoName          string
	Webhooks          []model.Webhook
	OrgWebhooks       bool // the owning organization has webhooks, which also fire here; never their URLs or secrets
	Collabs           []model.Permission
	TeamGrants        []model.TeamRepoGrant
	Labels            []model.Label
	DeployKeys        []model.DeployKey
	BranchProtections []*model.BranchProtection
	// Branches are the names the default branch can be set to; empty in a repository with no commits.
	Branches        []string
	CanManage       bool
	IsOwner         bool
	PendingTransfer *model.RepoTransfer // nil unless IsOwner and a transfer awaits its recipient
	Mirror          *MirrorSettings     // nil unless the repo is a pull mirror
	PushMirrors     *PushMirrorSettings // nil unless the viewer can manage the repo
	Runners         *RunnersFragData    // nil when ci.enabled is off
	CI              *CISettings         // nil when ci.enabled is off
	// What the viewer confirms giving others access with.
	Confirm components.ConfirmFactors
}

type RepoTransfersData struct {
	BasePage
	Transfers []IncomingRepoTransfer
}

// The recipient should see the collaborators who would keep their access before accepting.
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

type DeployKeysFragData struct {
	Owner      string
	RepoName   string
	RepoID     int64
	DeployKeys []model.DeployKey
	CanManage  bool
}

type WebhooksFragData struct {
	Owner     string
	RepoName  string // empty for an organization's list, where Owner is the organization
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
		return "/api/orgs/" + owner + "/hooks"
	}
	return "/api/repos/" + owner + "/" + repoName + "/hooks"
}

type WebhookDeliveriesFragData struct {
	Owner      string
	RepoName   string // empty for an organization webhook
	WebhookID  int64
	Deliveries []model.WebhookDelivery
	CanManage  bool
}

func (d WebhookDeliveriesFragData) HooksPath() string { return hooksPath(d.Owner, d.RepoName) }

type RefsData struct {
	BasePage
	Repo     model.Repository
	Owner    string
	RepoName string
	// NewBranchSources and NewBranchTags are every ref, whatever the two lists are filtered to.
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
	// HeadPulls is filled only for writers, whose delete dialog names the pull requests a delete affects.
	HeadPulls map[string]service.HeadPulls
	// TagQuery is the tag list's filter, carried so that searching the branches keeps it.
	TagQuery string
}

type TagsFragData struct {
	Owner    string
	RepoName string
	Tags     []service.TagInfo
	CanWrite bool
	// Releases maps a tag name to its published release's title.
	Releases map[string]string
	// Total counts every tag; Tags holds those matching Query.
	Total int
	Query string
	// BranchQuery and BranchSort are the branch list's, carried so that filtering the tags keeps them.
	BranchQuery, BranchSort string
}

type TreeData struct {
	BasePage
	Repo          model.Repository
	Owner         string
	RepoName      string
	Ref           string
	Path          string
	Breadcrumbs   []service.BreadcrumbPart
	Entries       []service.TreeEntryWithLastCommit
	RefsURL       string
	Branches      []service.BranchInfo
	Tags          []service.TagInfo
	CanManage     bool
	Sidebar       []components.TreeNode
	SidebarHidden bool
	ExpandAllURL  string
	LatestCommit  TreeLatestCommit
	CanAddFile    bool
	AddRef        string
	CloneHTTP     string
	CloneSSH      string
	AllFiles      []string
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
	Size          int64 // the LFS object's size when LFSOID is set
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
	// MarkdownHTML is the rendered file when it is Markdown; Plain opens the code view first (?plain=1).
	MarkdownHTML string
	Plain        bool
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
	Usernames    map[string]string // author email -> account username
	BlobURL      string
	Contributors int
	CanManage    bool
}

type CommitsData struct {
	BasePage
	Repo     model.Repository
	Owner    string
	RepoName string
	Log      *service.CommitLog
	RefsURL  string
	// CI is the status badge of each commit by full SHA; a commit without statuses has none.
	CI     map[string]components.CIBadge
	Filter components.HistoryFilterData
	// PrevURL and NextURL page through the same query; blank at either end.
	PrevURL, NextURL string
	// Scanned is how many commits a truncated filtered search read before its cap or time budget stopped it.
	Truncated bool
	Scanned   int
}

type CommitData struct {
	BasePage
	Repo     model.Repository
	Owner    string
	RepoName string
	Commit   *service.CommitDetail
	// AuthorUsername is the account the author address belongs to, "" when it matches none.
	AuthorUsername string
	Statuses       []model.CommitStatus
}

// LargeDiffLines is the most added plus deleted lines a commit page renders expanded; a larger file starts collapsed.
const LargeDiffLines = 400

func CollapseByDefault(f service.FileDiff) bool {
	return !f.IsBinary && len(f.Hunks) > 0 && f.Added+f.Deleted > LargeDiffLines
}

type RepoCollaboratorsFragData struct {
	Owner    string
	RepoName string
	RepoID   int64
	Collabs  []model.Permission
	// TeamGrants are read-only: they are changed on the team page.
	TeamGrants []model.TeamRepoGrant
	CanManage  bool
	IsOwner    bool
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

// The Default* fields come from query params, so "Try again" can prefill the form.
type RepoImportData struct {
	BasePage
	OwnedOrgs      []model.Organization
	DefaultOwner   string
	DefaultPrivate bool
	DefaultURL     string
	DefaultName    string
	// MirrorIntervals is empty when mirror.enabled is off, which hides the option.
	MirrorIntervals []IntervalOption
}

type IntervalOption struct {
	Value, Label string
	Selected     bool
}

type RepoImportStatusData struct {
	BasePage
	Job service.ImportJob
}
