package view

import (
	"encoding/json"
	"html/template"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

type UserData struct {
	BasePage
	User             model.User
	Repos            []model.Repository
	RecentActivity   []model.Event
	ProfileReadme    template.HTML
	ProfileReadmeRaw string
	ReadmeError      string

	IsOwnProfile bool
	Tab          string
	Packages     OwnerPackagesData
	PinnedRepos  []components.PinnedRepoData
	Heatmap      map[time.Time]int
	TopLangs     []components.LangBarItem
	Orgs         []service.OrgMembership

	HasProfileRepo           bool
	ProfileRepoDefaultBranch string

	PinnedRepoIDs map[int64]bool

	Follows model.FollowCounts
	Follow  FollowButtonData

	ReposTotal int
	StarsTotal int
	GistsTotal int

	RepoTabRepos          []model.Repository
	RepoTabRoles          map[int64]string
	RepoTabLanguages      []string
	RepoTabStars          map[int64]int
	RepoTabTopics         map[int64][]model.Topic
	RepoTabActiveQuery    string
	RepoTabActiveType     string
	RepoTabActiveLanguage string
	RepoTabActiveStatus   string
	RepoTabPage           int
	RepoTabTotalPages     int

	StarredRepos       []model.Repository
	StarsTabPage       int
	StarsTabTotalPages int

	FollowTabRows       []FollowRow
	FollowTabPage       int
	FollowTabTotalPages int

	GistsTabItems      []GistTabItem
	GistsTabPage       int
	GistsTabTotalPages int
}

func (d UserData) Header() ProfileHeader {
	return ProfileHeader{
		User:          d.User,
		IsOwnProfile:  d.IsOwnProfile,
		ShowSuspended: d.User.Suspended() && d.CurrentUser != nil && d.CurrentUser.IsSuperadmin,
		Active:        d.Tab,
		ReposTotal:    d.ReposTotal,
		PackagesTotal: d.Packages.Total,
		StarsTotal:    d.StarsTotal,
		GistsTotal:    d.GistsTotal,
		Follow:        d.Follow,
	}
}

type FollowButtonData struct {
	Username  string
	Following bool
	LoggedIn  bool
}

type FollowRow struct {
	model.FollowEntry
	Button FollowButtonData
	IsSelf bool
}

// Profile and ProfileTab name the page the button was pressed on, which decides the one count to refresh.
type FollowSwapData struct {
	Button            FollowButtonData
	FolloweeFollowers int
	Follower          string
	FollowerFollowing int
	Profile           string
	ProfileTab        string
}

type GistTabItem struct {
	model.Gist
	FileCount     int
	LanguageLabel string
	FirstFile     string
}

type OrgData struct {
	BasePage
	Tabs          OrgSubnavInfo
	Org           model.Organization
	Repos         []model.Repository
	Members       []model.OrgMember
	MemberCount   int
	CanManage     bool
	ProfileReadme template.HTML
	PinnedRepos   []components.PinnedRepoData
	RecentRepos   []components.PinnedRepoData
	ShowAllRepos  bool // ?tab=repositories: RecentRepos holds every visible repo
	RepoQuery     string
	RepoStatus    string
	ShowAllPeople bool
	People        []model.OrgMember
	PeopleQuery   string
	PeopleRole    model.OrgRole
	ShowPackages  bool
	ShowTeams     bool
	Teams         []model.Team
	Packages      OwnerPackagesData
	TopLangs      []components.LangBarItem
	ViewerRole    *model.OrgRole
	Confirm       components.ConfirmFactors
}

type OrgListData struct {
	BasePage
	Entries []OrgListEntry
}

type OrgListEntry struct {
	Org         model.Organization
	Role        model.OrgRole
	MemberCount int
	RepoCount   int
	Repos       []model.Repository // the most recently updated few
	OpenPRs     map[int64]int
	Teams       []model.Team
}

type OrgSettingsData struct {
	BasePage
	Tabs         OrgSubnavInfo
	ViewerRole   *model.OrgRole
	Org          model.Organization
	MemberCount  int
	RepoCount    int
	QuotaSummary string
	PackageUsage string
	AuditEntries []model.AuditEntry
	Webhooks     []model.Webhook
	CI           *CISettings
	Runners      *RunnersFragData
	Confirm      components.ConfirmFactors
}

type OrgMembersFragData struct {
	OrgName    string
	Members    []model.OrgMember
	CanManage  bool
	ViewerID   int64
	Query      string
	RoleFilter model.OrgRole
	Total      int  // members before the filter, for "3 of 47 members"
	Swap       bool // a response to a member change, which also updates the People tab's count
}

func (d OrgMembersFragData) Filtered() bool { return d.Query != "" || d.RoleFilter != "" }

// The filter's role travels as filter_role: the role change already posts role.
func (d OrgMembersFragData) ListVals() string {
	b, _ := json.Marshal(map[string]string{"q": d.Query, "filter_role": string(d.RoleFilter)})
	return string(b)
}

type OrgTeamsFragData struct {
	OrgName string
	Teams   []model.Team
	Swap    bool
}

type TeamMembersFragData struct {
	OrgName    string
	TeamSlug   string
	Members    []model.TeamMember
	Candidates []string
	CanManage  bool
}

type TeamReposFragData struct {
	OrgName    string
	TeamSlug   string
	Grants     []model.TeamRepoGrant
	Candidates []string
}

type OrgTeamData struct {
	BasePage
	Tabs       OrgSubnavInfo
	ViewerRole *model.OrgRole
	Org        model.Organization
	Team       model.Team
	Teams      []model.Team
	Members    TeamMembersFragData
	Repos      TeamReposFragData
	CanManage  bool
}

type NewOrganizationData struct {
	BasePage
	Error       string
	Name        string
	Description string
}
