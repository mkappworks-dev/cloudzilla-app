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
	SetupPending      bool
	CodeLight         string
	CodeDark          string
	ShortcutsOff      bool
	AvatarKey         string
	AdminMode         *AdminModeInfo
	Visit             *PaletteVisit
	Wide              bool
}

type AdminModeInfo struct {
	ExpiresAt time.Time
}

func (i AdminModeInfo) ISO() string   { return timefmt.ISO(i.ExpiresAt) }
func (i AdminModeInfo) Clock() string { return timefmt.Clock(i.ExpiresAt) }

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

const SwitcherRenderCap = 500

type RepoRef struct {
	Name string
	Path string
}

type AccountSubnavInfo struct {
	Active   string
	Username string
	Counts   map[string]int
}

type OrgSubnavInfo struct {
	Active    string
	OrgName   string
	IsMember  bool
	CanManage bool

	Repos    int
	Packages int
	People   int
	Teams    int
}

type ProfileHeader struct {
	User          model.User
	IsOwnProfile  bool
	ShowSuspended bool
	Active        string
	ReposTotal    int
	PackagesTotal int
	StarsTotal    int
	GistsTotal    int
	Follow        FollowButtonData
}

type ExploreSubnavInfo struct {
	Active string
}

type HomeData struct {
	BasePage
	LoadWarnings []string

	PublicRepos []model.Repository
	TotalPublic int
	OpenPRs     map[int64]int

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
	TotalPages  int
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
	Total      int
	Page       int
	TotalPages int

	IncomingTransfers int
	Imports           []model.Import
}

type AccountListTab struct {
	Label    string
	URL      string
	Active   bool
	CountKey string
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
	Counts      map[string]int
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
	Filter     model.StarFilter
	Stars      model.StarPage
	Languages  []string
	StarCounts map[int64]int
}
