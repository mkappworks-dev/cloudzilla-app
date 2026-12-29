package view

import (
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

type RenderedDiscussionReply struct {
	model.DiscussionReply
	BodyHTML       string
	Reactions      []model.ReactionSummary
	ReplyToName    string
	ReplyToReplyID int64
}

// Replies are oldest first.
type DiscussionThread struct {
	Root    RenderedDiscussionReply
	Replies []RenderedDiscussionReply
}

// Expects replies oldest first. A reply whose root is missing becomes a thread of its own rather than vanishing.
func DiscussionThreads(replies []RenderedDiscussionReply) []DiscussionThread {
	var threads []DiscussionThread
	at := map[int64]int{}
	byID := make(map[int64]RenderedDiscussionReply, len(replies))
	for _, r := range replies {
		byID[r.ID] = r
	}
	for _, r := range replies {
		if !r.ParentID.Valid {
			at[r.ID] = len(threads)
			threads = append(threads, DiscussionThread{Root: r})
		}
	}
	for _, r := range replies {
		if !r.ParentID.Valid {
			continue
		}
		i, ok := at[r.ParentID.Int64]
		if !ok {
			at[r.ID] = len(threads)
			threads = append(threads, DiscussionThread{Root: r})
			continue
		}
		to := threads[i].Root
		if t, ok := byID[r.ReplyToID.Int64]; r.ReplyToID.Valid && ok && (t.ID == to.ID || t.ParentID.Int64 == to.ID) {
			to = t
		}
		r.ReplyToName, r.ReplyToReplyID = to.AuthorName, to.ID
		threads[i].Replies = append(threads[i].Replies, r)
	}
	return threads
}

type DiscussionsData struct {
	BasePage
	Repo             model.Repository
	Owner            string
	RepoName         string
	Categories       []model.DiscussionCategory
	Discussions      []model.Discussion
	ActiveCategoryID int64
	CategoryCounts   map[int64]int
	TotalCount       int
	StateFilter      string
	OpenCount        int
	AnsweredCount    int
	ClosedCount      int
	CanWrite         bool
	Labels           map[int64][]model.Label
	ReplyCounts      map[int64]int
	Participants     map[int64][]string
	Page             int
	TotalPages       int
	PrevURL          string
	NextURL          string
	PageNotice       string
	Filter           components.ListFilterData
	Query            string
	AllCategoriesURL string
	CategoryURLs     map[int64]string
	StateURLs        map[string]string
	ClearURL         string
}

type DiscussionDetailData struct {
	BasePage
	Commenting         components.ContributionNotice
	Repo               model.Repository
	Owner              string
	RepoName           string
	Discussion         model.Discussion
	Category           model.DiscussionCategory
	AllCategories      []model.DiscussionCategory
	Labels             []model.Label
	AllLabels          []model.Label
	Replies            []RenderedDiscussionReply
	Threads            []DiscussionThread
	ReplyTo            int64
	Participants       []string
	OPReactions        []model.ReactionSummary
	BodyHTML           string
	CanWrite           bool
	CanManage          bool
	Confirm            components.ConfirmFactors
	Deletion           DeletionStanding
	ThreadSubscription ThreadSubscriptionData
}

type DiscussionNewData struct {
	BasePage
	Repo             model.Repository
	Owner            string
	RepoName         string
	Categories       []model.DiscussionCategory
	ActiveCategoryID int64
	Title            string
	Body             string
	Error            string
}

type GistListItem struct {
	model.GistListRow
	LanguageLabel string
	FirstFile     string
	Preview       string
}

type GistsData struct {
	BasePage
	Gists   []GistListItem
	Page    int
	HasNext bool
	Tab     string
	Sort    string
}

type GistDetailData struct {
	BasePage
	Gist    model.Gist
	Files   []model.GistFile
	IsOwner bool
	Social  model.GistSocial
	// ForkedFrom is nil unless the source gist is still readable by the viewer.
	ForkedFrom *model.Gist
	Comments   []RenderedComment
}

type GistStarData struct {
	GistID   string
	LoggedIn bool
	Social   model.GistSocial
}

type GistNewData struct {
	BasePage
}

type GistEditData struct {
	BasePage
	Gist  model.Gist
	Files []model.GistFile
}

type StargazersData struct {
	BasePage
	Repo       model.Repository
	Owner      string
	RepoName   string
	Stargazers []model.User
	StarCount  int
}

type SearchData struct {
	BasePage
	Query   string
	Type    string
	Sort    string
	Results *service.SearchResults
	// Failed means a query errored, so Results may be missing rows.
	Failed bool
}

type SearchSuggestionsData struct {
	Suggestions *service.Suggestions
	ListID      string // id of the element the rows are swapped into; prefixes the option ids
}

type TopicData struct {
	BasePage
	TopicName   string
	Repos       []model.RepositoryWithStats
	Total       int
	Sort        string
	Page        int
	HasNext     bool
	TotalPages  int
	OtherTopics []string
}

type CodeSearchData struct {
	BasePage
	Query      string
	RepoFilter string
	Lang       string
	Results    []model.CodeSearchResult
	Total      int
	Page       int
	Failed     bool
}

type ExploreData struct {
	BasePage
	Tab       string
	Period    string
	Query     string
	Language  string
	Languages []string
	Page      int
	Total     int
	PageSize  int
	Repos     []model.RepositoryWithStats
}

type DependenciesData struct {
	BasePage
	Repo                model.Repository
	Owner               string
	RepoName            string
	Groups              []components.DependencyGroupData
	UnsupportedManifest string
	Revision            DependencyRevision
	Advisories          DependencyAdvisorySummary
}

type DependencyAdvisorySummary struct {
	FeedLoaded bool
	CanSync    bool
	// StaleSince is the oldest sync of a feed this repository's managers use, set only when older than StaleAfter.
	StaleSince     time.Time
	StaleAfter     time.Duration
	Vulnerable     int
	Advisories     int
	Severities     []string
	NotChecked     int
	VulnerableOnly bool
	PageURL        string
}

type DependencyRevision struct {
	SHA       string
	ShortSHA  string
	Branch    string
	CommitURL string
	ScannedAt time.Time
}

type ProjectsData struct {
	BasePage
	Repo        model.Repository
	Owner       string
	RepoName    string
	Items       []service.ProjectListView
	StateFilter string
	SearchQuery string
	OpenCount   int
	ClosedCount int
	CanWrite    bool
	CanManage   bool
}

type ProjectDetailData struct {
	BasePage
	Repo      model.Repository
	Owner     string
	RepoName  string
	Project   model.Project
	Columns   []service.KanbanColumnView
	CanWrite  bool
	CanManage bool
	Labels    []model.Label
	People    []model.CardUser
}

type WikiPageData struct {
	BasePage
	Repo          model.Repository
	Owner         string
	RepoName      string
	Slug          string
	ContentHTML   string
	PageList      []service.WikiPageMeta
	CanWrite      bool
	CanManage     bool
	Exists        bool
	LastEdit      *WikiRevisionView
	RevisionCount int
}

type WikiRevisionView struct {
	service.WikiRevision
	AuthorUsername string
}

type WikiHistoryData struct {
	BasePage
	Repo       model.Repository
	Owner      string
	RepoName   string
	Slug       string
	PageList   []service.WikiPageMeta
	CanWrite   bool
	Revisions  []WikiRevisionView
	Total      int
	Page       int
	TotalPages int
}

type WikiRevisionData struct {
	BasePage
	Repo        model.Repository
	Owner       string
	RepoName    string
	Slug        string
	PageList    []service.WikiPageMeta
	CanWrite    bool
	Revision    WikiRevisionView
	Number      int
	Total       int
	Previous    *service.WikiRevision
	Diff        service.FileDiff
	ContentHTML string
}

func WikiPageURL(owner, repoName, slug string) string {
	return "/" + owner + "/" + repoName + "/wiki/" + slug
}

type WikiSearchRefusal string

const (
	WikiSearchBlank    WikiSearchRefusal = "blank"
	WikiSearchTooShort WikiSearchRefusal = "short"
)

type WikiSearchData struct {
	BasePage
	Repo     model.Repository
	Owner    string
	RepoName string
	PageList []service.WikiPageMeta
	CanWrite bool
	Query    string
	Refused  WikiSearchRefusal
	Hits     []WikiSearchHitView
	Pages    int
}

type WikiSearchHitView struct {
	service.WikiSearchHit
	LastEdit *WikiRevisionView
}

type WikiEditData struct {
	BasePage
	Repo     model.Repository
	Owner    string
	RepoName string
	Slug     string
	Content  string
	PageList []service.WikiPageMeta
	CanWrite bool
}

type WikiNewData struct {
	BasePage
	Repo     model.Repository
	Owner    string
	RepoName string
	PageList []service.WikiPageMeta
}

type PulseData struct {
	BasePage
	Repo          model.Repository
	Owner         string
	RepoName      string
	IssuesOpened  int
	IssuesClosed  int
	PullsOpened   int
	PullsMerged   int
	RecentCommits int
	// Every figure covers Since to Until; the weekly series have one bucket per calendar week of it.
	Since, Until  time.Time
	CommitsWeekly []int
	IssuesWeekly  []int
	PullsWeekly   []int
	Contributors  []service.ContributorWithTimeline
}

type ContributorsData struct {
	BasePage
	Repo     *model.Repository
	Rows     []service.ContributorWithTimeline
	Counting bool
}

type ChecksData struct {
	BasePage
	Repo         model.Repository
	Owner        string
	RepoName     string
	Commits      []service.CommitChecks
	PrevURL      string
	NextURL      string
	StatusAPIURL string
}
