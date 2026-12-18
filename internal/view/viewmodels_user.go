package view

import (
	"encoding/json"
	"html/template"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

// UserData holds template data for the user profile page.
type UserData struct {
	BasePage
	User             model.User
	Repos            []model.Repository
	RecentActivity   []model.Event
	ProfileReadme    template.HTML
	ProfileReadmeRaw string
	ReadmeError      string

	IsOwnProfile bool
	Tab          string // "overview" | "repositories" | "stars" | "gists" | "packages"
	Packages     OwnerPackagesData
	PinnedRepos  []components.PinnedRepoData
	Heatmap      map[time.Time]int
	TopLangs     []components.LangBarItem
	Orgs         []service.OrgMembership

	// HasProfileRepo is true when the user owns a public repo named after
	// themselves; the README itself may still be empty.
	HasProfileRepo           bool
	ProfileRepoDefaultBranch string

	PinnedRepoIDs map[int64]bool

	Follows model.FollowCounts
	// Follow is the header's Follow button; unused on your own profile.
	Follow FollowButtonData

	// Tab nav counters (always populated)
	ReposTotal int
	StarsTotal int
	GistsTotal int

	// Repositories tab — populated only when ?tab=repositories
	RepoTabRepos          []model.Repository
	RepoTabRoles          map[int64]string        // viewer's role per repo ID
	RepoTabLanguages      []string                // distinct primary languages for filter chips
	RepoTabStars          map[int64]int           // star count per repo ID
	RepoTabTopics         map[int64][]model.Topic // up to 3 topics per repo ID
	RepoTabActiveQuery    string
	RepoTabActiveType     string // "sources" | "forks" | "templates" | ""
	RepoTabActiveLanguage string
	RepoTabActiveStatus   string // "public" | "private" | ""
	RepoTabPage           int
	RepoTabTotalPages     int

	// Stars tab — populated only when ?tab=stars
	StarredRepos       []model.Repository
	StarsTabPage       int
	StarsTabTotalPages int

	// Followers and Following tabs — populated only when ?tab=followers or ?tab=following
	FollowTabRows       []FollowRow
	FollowTabPage       int
	FollowTabTotalPages int

	// Gists tab — populated only when ?tab=gists
	GistsTabItems      []GistTabItem
	GistsTabPage       int
	GistsTabTotalPages int
}

type FollowButtonData struct {
	Username  string
	Following bool
	LoggedIn  bool
}

// FollowRow is one person on the Followers or Following tab. Button is unused when the row is the viewer.
type FollowRow struct {
	model.FollowEntry
	Button FollowButtonData
	IsSelf bool
}

// FollowSwapData is what a follow or unfollow sends back: the new button and the counts that changed. Only a profile
// header shows the counts, so each goes out only when the request came from that user's profile.
type FollowSwapData struct {
	Button            FollowButtonData
	FolloweeFollowers int
	Follower          string
	FollowerFollowing int
	OnFolloweeProfile bool
	OnFollowerProfile bool
}

// GistTabItem is one gist row on the profile Gists tab, with its derived language label.
type GistTabItem struct {
	model.Gist
	FileCount       int
	LanguageLabel   string
	LanguageVariant components.BadgeVariant
}

// OrgData holds template data for the organization profile page.
type OrgData struct {
	BasePage
	// Tabs is drawn in the page, under the organization's header, rather than in the site header.
	Tabs          OrgSubnavInfo
	Org           model.Organization
	Repos         []model.Repository
	Members       []model.OrgMember
	MemberCount   int
	CanManage     bool
	ProfileReadme template.HTML
	PinnedRepos   []components.PinnedRepoData
	RecentRepos   []components.PinnedRepoData
	ShowAllRepos  bool              // ?tab=repositories: RecentRepos holds every visible repo
	RepoQuery     string            // ?q= on the repositories tab
	ShowAllPeople bool              // ?tab=people
	People        []model.OrgMember // the People tab's rows, filtered by PeopleQuery and PeopleRole
	PeopleQuery   string
	PeopleRole    model.OrgRole
	ShowPackages  bool // ?tab=packages
	ShowTeams     bool // ?tab=teams, members only
	Teams         []model.Team
	Packages      OwnerPackagesData
	TopLangs      []components.LangBarItem
	ViewerRole    *model.OrgRole            // nil if the viewer is not a member
	Confirm       components.ConfirmFactors // owners only: promoting a member asks for these
}

// OrgListData holds template data for the organizations listing page.
type OrgListData struct {
	BasePage
	Entries []OrgListEntry
}

// OrgListEntry is one organization row with the viewer's role and member count.
type OrgListEntry struct {
	Org         model.Organization
	Role        model.OrgRole
	MemberCount int
}

// OrgSettingsData holds template data for the organization settings page.
type OrgSettingsData struct {
	BasePage
	Org         model.Organization
	Members     []model.OrgMember
	MemberCount int
	RepoCount   int
	// QuotaSummary is "" when the instance sets no quota for orgs.
	QuotaSummary string
	PackageUsage string
	AuditEntries []model.AuditEntry
	Webhooks     []model.Webhook
	Teams        []model.Team
	// CI and Runners are nil when ci.enabled is off.
	CI      *CISettings
	Runners *RunnersFragData
	// What the viewer confirms making someone an owner with.
	Confirm components.ConfirmFactors
}

// OrgMembersFragData holds template data for the org members HTMX fragment.
type OrgMembersFragData struct {
	OrgName   string
	Members   []model.OrgMember
	CanManage bool
	ViewerID  int64 // for marking the viewer's own row with a "You" badge
	// People renders the People tab's list (#org-people-list), whose actions carry its filter back so the swapped list
	// stays filtered; otherwise the settings card's #org-members-list.
	People     bool
	Query      string
	RoleFilter model.OrgRole
	Total      int  // members before the filter, for "3 of 47 members"
	Swap       bool // a response to a member change, which also updates the People heading's count
}

func (d OrgMembersFragData) Filtered() bool { return d.People && (d.Query != "" || d.RoleFilter != "") }

// ListVals is the hx-vals that row actions send so the response re-renders this list. The filter's role travels as
// filter_role: the role change already posts role.
func (d OrgMembersFragData) ListVals() string {
	if !d.People {
		return "{}"
	}
	b, _ := json.Marshal(map[string]string{"view": "people", "q": d.Query, "filter_role": string(d.RoleFilter)})
	return string(b)
}

func (d OrgMembersFragData) ListID() string {
	if d.People {
		return "org-people-list"
	}
	return "org-members-list"
}

// OrgTeamsFragData holds template data for the org settings team list.
type OrgTeamsFragData struct {
	OrgName string
	Teams   []model.Team
}

// TeamMembersFragData holds template data for the team members HTMX fragment.
type TeamMembersFragData struct {
	OrgName  string
	TeamSlug string
	Members  []model.TeamMember
	// Candidates are the usernames of org members not yet in the team; only filled for an owner.
	Candidates []string
	CanManage  bool
}

// TeamReposFragData holds template data for the team repositories HTMX fragment; only an org owner sees it.
type TeamReposFragData struct {
	OrgName  string
	TeamSlug string
	Grants   []model.TeamRepoGrant
	// Candidates are the names of org repositories the team holds no grant on.
	Candidates []string
}

// OrgTeamData holds template data for a team page.
type OrgTeamData struct {
	BasePage
	Org       model.Organization
	Team      model.Team
	Teams     []model.Team
	Members   TeamMembersFragData
	Repos     TeamReposFragData
	CanManage bool
}

// NewOrganizationData holds template data for the new-organization form page.
type NewOrganizationData struct {
	BasePage
	Error       string // non-empty re-renders the form with an error banner
	Name        string // preserved on validation-error re-render
	Description string // preserved on re-render
}
