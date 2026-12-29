package view

import (
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/timefmt"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/highlight"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

type RenderedComment struct {
	model.Comment
	BodyHTML string
	New      bool
}

type RenderedLineComment struct {
	model.PullLineComment
	BodyHTML    string
	Original    string
	HasOriginal bool
	New         bool
}

type RenderedThread struct {
	model.PullReviewThread
	Comments []RenderedLineComment
	Detached bool
	New      int
}

// A thread holding only the viewer's pending comments isn't open for anyone else yet, so it isn't counted.
func CountUnresolved(threads []model.PullReviewThread, comments []model.PullLineComment) (map[string]int, int) {
	published := map[int64]bool{}
	for _, c := range comments {
		if !c.IsPending() {
			published[c.ThreadID] = true
		}
	}
	byPath := map[string]int{}
	total := 0
	for _, t := range threads {
		if !t.Resolved() && published[t.ID] {
			byPath[t.Path]++
			total++
		}
	}
	return byPath, total
}

func (t RenderedThread) HasPublished() bool {
	for _, c := range t.Comments {
		if !c.IsPending() {
			return true
		}
	}
	return false
}

type BasePage struct {
	CurrentUser       *middleware.Claims
	UnreadNotifCount  int
	AllowLogin        bool
	AllowRegistration bool
	// Path is the request path, set only when signed out.
	Path              string
	UserOrgs          []OrgEntry
	RepoSubnav        *RepoSubnavInfo
	AccountSubnav     *AccountSubnavInfo
	ExploreSubnav     *ExploreSubnavInfo
	RepoSwitcher      []RepoRef
	RepoSwitcherTotal int
	OwnerContext      string
	OwnerIsOrg        bool
	CIEnabled         bool
	// SetupPending hides site-wide links: until setup completes, every route but /setup redirects back to it.
	SetupPending bool
	// CodeLight and CodeDark are the viewer's code themes; read them through CodeThemeLight/CodeThemeDark.
	CodeLight    string
	CodeDark     string
	ShortcutsOff bool
	AvatarKey    string
	AdminMode    *AdminModeInfo
	// Visit is the issue or pull request on screen, for the palette's recents; a repository page records itself.
	Visit *PaletteVisit
	// Wide lets the page use the whole window from 1500px up.
	Wide bool
}

type AdminModeInfo struct {
	ExpiresAt time.Time
}

// Both are UTC because the server doesn't know the viewer's zone; local-time.js converts the clock.
func (i AdminModeInfo) ISO() string   { return timefmt.ISO(i.ExpiresAt) }
func (i AdminModeInfo) Clock() string { return timefmt.Clock(i.ExpiresAt) }

// CodeThemeLight falls back to the default for pages built without basePage(), such as setup and error pages.
func (b BasePage) CodeThemeLight() string {
	if b.CodeLight == "" {
		return highlight.DefaultLight
	}
	return b.CodeLight
}

func (b BasePage) CodeThemeDark() string {
	if b.CodeDark == "" {
		return highlight.DefaultDark
	}
	return b.CodeDark
}

type OrgEntry struct {
	Org  model.Organization
	Role model.OrgRole
}

type RepoSubnavInfo struct {
	OwnerName        string
	RepoName         string
	Active           string
	Counts           map[string]int
	CanManage        bool
	CanWrite         bool
	Private          bool
	DefaultBranch    string
	ContentReadOnly  bool
	IsMirror         bool
	ShowActions      bool
	AllowIssues      bool
	AllowDiscussions bool
	AllowProjects    bool
	AllowWiki        bool
	Refused          map[model.ContributionAction]components.ContributionNotice
}

func (b BasePage) Refusal(a model.ContributionAction) components.ContributionNotice {
	if b.RepoSubnav == nil {
		return components.ContributionNotice{}
	}
	return b.RepoSubnav.Refused[a]
}

// SwitcherRenderCap bounds the HTML an owner with thousands of repositories adds
// to every page; past it only the "View all" link reaches the rest.
const SwitcherRenderCap = 500

type RepoRef struct {
	Name string
	Path string
}

type AccountSubnavInfo struct {
	Active   string // "overview" | "repositories" | "stars" | "gists" | "pulls" | "issues" | "attention" | "activity" | "organizations" | "settings"
	Username string
	Counts   map[string]int
}

type OrgSubnavInfo struct {
	Active    string // "overview" | "repositories" | "packages" | "people" | "teams" | "settings"
	OrgName   string
	IsMember  bool // gates People and Teams; true for a superadmin in admin mode too
	CanManage bool

	Repos    int
	Packages int
	People   int
	Teams    int
}

// ProfileHeader is the header and tabs shared by /{user} and /settings.
type ProfileHeader struct {
	User          model.User
	IsOwnProfile  bool
	ShowSuspended bool
	Active        string // a UserData.Tab, or "settings"
	ReposTotal    int
	PackagesTotal int
	StarsTotal    int
	GistsTotal    int
	Follow        FollowButtonData
}

type ExploreSubnavInfo struct {
	Active string // "repositories" | "gists"
}

type HomeData struct {
	BasePage
	LoadWarnings []string

	// Signed out.
	PublicRepos []model.Repository
	TotalPublic int
	OpenPRs     map[int64]int

	// Signed in.
	Work         []HomeWorkTab
	Branches     []HomeBranch
	Recent       []model.Repository
	Activity     []model.Event
	Heatmap      map[time.Time]int
	HeatmapYear  int
	HeatmapTotal int
	HeatmapYears []int
	CommitsLast7 int
	CommitRepos7 int
}

type HomeWorkTab struct {
	ID, Label, Detail string
	Count             int
	Unavailable       bool
	Rows              []HomeWorkRow
	Empty             string
	AllURL, AllLabel  string
}

type HomeWorkRow struct {
	URL          string
	IsPull       bool
	Draft        bool
	Title        string
	Repo         string
	Number       int
	Verb         string
	At           time.Time
	Badge        string
	BadgeVariant components.BadgeVariant
}

type HomeBranch struct {
	Repo, Branch, Base string
	Ahead              int
	PushedAt           time.Time
}

type AttentionData struct {
	BasePage
	Items  []service.AttentionItem
	Kind   string
	Sort   string
	Counts map[string]int
	Total  int
}

type ActivityData struct {
	BasePage
	Username    string
	Events      []model.Event
	LoadFailed  bool
	Filter      string
	ScopeCounts map[string]int
	Page        int
	HasMore     bool
	PrevURL     string
	NextURL     string
	// TotalPages is 0 when the feed's size isn't known, and the pager then shows the page alone.
	TotalPages int
}

type AccountReposData struct {
	BasePage
	Repos      []model.Repository
	Filter     string
	TypeCounts map[string]int
	Language   string
	Languages  []string
	Sort       string
	StarCounts map[int64]int
	OpenPRs    map[int64]int
	Topics     map[int64][]model.Topic
	UserID     int64
	Total      int // before filtering
	Page       int
	TotalPages int

	IncomingTransfers int
	Imports           []model.Import
}

type AccountListTab struct {
	Label    string
	URL      string
	Active   bool
	CountKey string // "<scope>:<state>"
}

type AccountListNav struct {
	Filter      components.ListFilterData
	ScopeTabs   []AccountListTab
	StateFilter string
	Sort        string
	OpenURL     string
	ClosedURL   string
	MergedURL   string
	ActiveScope string
	Counts      map[string]int // keyed "<scope>:<state>"
	ClearURL    string
	Page        int
	TotalPages  int
	PrevURL     string
	NextURL     string
}

type AccountPullsData struct {
	BasePage
	AccountListNav
	Rows []components.PullTableRowData
}

type AccountIssuesData struct {
	BasePage
	AccountListNav
	Issues        []store.IssueListItem
	IssueComments map[int64]int
	IssueLabels   map[int64][]model.Label
}

type AccountStarsData struct {
	BasePage
	Filter model.StarFilter
	Stars  model.StarPage
	// Every language among the user's stars, whatever the filter.
	Languages  []string
	StarCounts map[int64]int
}
