package view

import (
	"strconv"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

// RepoData holds template data for the repository home page.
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

// ForkSyncStrip is the fork home's "N commits ahead, M behind parent" line.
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

// ForkSyncCount is n for display, capped.
func ForkSyncCount(n int) string {
	if n >= ForkSyncCountCap {
		return strconv.Itoa(ForkSyncCountCap) + "+"
	}
	return strconv.Itoa(n)
}

// ForkSyncCommits is "1 commit" or "N commits".
func ForkSyncCommits(n int) string {
	if n == 1 {
		return "1 commit"
	}
	return ForkSyncCount(n) + " commits"
}

// NewFileData holds template data for the Add a file page.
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

// UploadFilesData holds template data for the Upload files page.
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
	// MaxBodyBytes is the request body the server takes, which the form checks before it sends.
	MaxBodyBytes int64
}

// UploadProblem is one reason an upload was refused, naming the file unless Path is blank. AlertURL links a blocked
// secret's alert.
type UploadProblem struct {
	Path, Reason, AlertURL string
}

// CommitTarget is the new and edit file pages' "Commit to" choice.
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

// EditFileData holds template data for the edit-file page. Path is the file
// being edited; NewPath, Content and Message are what the form shows.
type EditFileData struct {
	BasePage
	Owner    string
	RepoName string
	Ref      string
	Path     string
	BlobSHA  string
	NewPath  string
	Content  string
	Message  string
	Error    string
	Secret   *SecretBlock
	// ContentError is the inline error on the contents field.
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

// NewBranchSelected reports whether the commit-target radio sits on the new
// branch choice, which a protected branch forces.
func (d CommitTarget) NewBranchSelected() bool {
	return d.Target == "branch" || d.DirectRefusal != ""
}

// EditPreviewData holds template data for the edit page's Preview changes tab.
type EditPreviewData struct {
	Diff service.FileDiff
	// Unchanged means neither the path nor the content differs, so there is
	// nothing to commit.
	Unchanged        bool
	UnchangedMessage string
}

// RepoNewData holds template data for the new repository form page.
type RepoNewData struct {
	BasePage
	OwnedOrgs          []model.Organization
	GitignoreTemplates []string
	LicenseTemplates   []service.License

	// Prefill values read from query params (e.g. the profile-README CTA links
	// here with ?name=foo&visibility=public&init_readme=1).
	DefaultName       string
	DefaultPrivate    bool
	DefaultInitReadme bool
	// DefaultOwner preselects the owner dropdown. Empty falls back to the
	// signed-in user. Used by org pages that link here with ?owner=stitch-labs
	// so the new repo lands under the org the user came from.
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
	IsLatest   bool   // true for the single newest published, non-draft, non-prerelease release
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

// ExpandRecentReleases opens every draft, which only writers see and are working on, and the first
// expandedReleases other releases in list order.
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

// ReleasesData holds template data for the releases list page.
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
	AuthorName string               // resolved from Release.AuthorID
	IsLatest   bool                 // true if this is the newest published non-draft non-prerelease release
	CommitSHA  string               // full hash of the commit the tag points at; "" if tag cannot be resolved
	Assets     []model.ReleaseAsset // DownloadURL filled in
	// Upload limits, for the Add asset control's client-side checks; the server enforces them.
	MaxAssetBytes int64
	MaxAssets     int
}

// CISettings is the CI/CD section of the repo settings.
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

// RepoSettingsData holds template data for the repository settings page.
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

// RepoTransfersData lists the repositories offered to the viewer.
type RepoTransfersData struct {
	BasePage
	Transfers []IncomingRepoTransfer
}

// IncomingRepoTransfer is an offer with the collaborators who would keep
// their access, which the recipient should see before accepting.
type IncomingRepoTransfer struct {
	model.RepoTransfer
	Collaborators []model.Permission
}

// BranchProtectionsFragData holds template data for the branch protections HTMX fragment.
type BranchProtectionsFragData struct {
	Owner     string
	RepoName  string
	RepoID    int64
	Rules     []*model.BranchProtection
	CanManage bool
}

// DeployKeysFragData holds template data for the deploy keys HTMX fragment.
type DeployKeysFragData struct {
	Owner      string
	RepoName   string
	RepoID     int64
	DeployKeys []model.DeployKey
	CanManage  bool
}

// WebhooksFragData holds template data for the webhooks list HTMX fragment.
type WebhooksFragData struct {
	Owner     string
	RepoName  string // empty for an organization's list, where Owner is the organization
	RepoID    int64
	Webhooks  []model.Webhook
	CanManage bool
}

// HooksPath is the API collection the list's controls act on.
func (d WebhooksFragData) HooksPath() string { return hooksPath(d.Owner, d.RepoName) }

// Subject names what the webhooks send events for.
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

// WebhookDeliveriesFragData holds template data for the webhook delivery history HTMX fragment.
type WebhookDeliveriesFragData struct {
	Owner      string
	RepoName   string // empty for an organization webhook
	WebhookID  int64
	Deliveries []model.WebhookDelivery
	CanManage  bool
}

// HooksPath is the API collection the redeliver control acts on.
func (d WebhookDeliveriesFragData) HooksPath() string { return hooksPath(d.Owner, d.RepoName) }

// RefsData holds template data for the branches and tags page.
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

// BranchesFragData holds template data for the branches list HTMX fragment: one page of rows for Query and Sort.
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

// TagsFragData holds template data for the tags list HTMX fragment.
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

// TreeData holds template data for the repository tree browser page.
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

// TreeLatestCommit summarises the most recent commit touching anything in
// the current directory. Rendered as a sub-header row above the file listing.
type TreeLatestCommit struct {
	SHA       string // short SHA
	Message   string // first line of commit message
	Author    string
	AuthorURL string
	CommitURL string
	Timestamp time.Time
	Signature service.SignatureResult
	CI        components.CIBadge
}

// BlobData holds template data for the file blob viewer page.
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

// BlameData holds template data for the file blame page.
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

// CommitsData holds template data for the commit log page.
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

// CommitData holds template data for the single commit detail page.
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

// CollapseByDefault reports whether the commit page renders f collapsed: over LargeDiffLines, and with lines to show.
func CollapseByDefault(f service.FileDiff) bool {
	return !f.IsBinary && len(f.Hunks) > 0 && f.Added+f.Deleted > LargeDiffLines
}

// RepoCollaboratorsFragData holds template data for the repository collaborators HTMX fragment.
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

// Repo labels management (settings page)
// RepoLabelsFragData holds template data for the repository labels HTMX fragment.
type RepoLabelsFragData struct {
	Owner    string
	RepoName string
	RepoID   int64
	Labels   []model.Label
	CanWrite bool
}

// Star button fragment
// StarButtonData holds template data for the star/unstar button HTMX fragment.
type StarButtonData struct {
	Owner     string
	RepoName  string
	RepoID    int64
	Count     int
	IsStarred bool
	LoggedIn  bool
}

// Watch button fragment
// WatchButtonData holds template data for the watch/unwatch button HTMX fragment.
type WatchButtonData struct {
	Owner    string
	RepoName string
	RepoID   int64
	Level    string
	LoggedIn bool
	Count    int
}

// RepoTopicsFragData is the view model for the repo-topics HTMX fragment.
// RepoTopicsFragData holds template data for the repository topics HTMX fragment.
type RepoTopicsFragData struct {
	Owner     string
	RepoName  string
	RepoID    int64
	Topics    []model.Topic
	CanManage bool
}

// RepoImportData holds template data for the import form; the Default*
// fields come from query params, so "Try again" can prefill it.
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

// IntervalOption is one choice of a sync-interval picker.
type IntervalOption struct {
	Value, Label string
	Selected     bool
}

// RepoImportStatusData holds template data for an import's status page.
type RepoImportStatusData struct {
	BasePage
	Job service.ImportJob
}
