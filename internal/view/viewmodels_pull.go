package view

import (
	"time"

	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

type PullsData struct {
	BasePage
	Repo        model.Repository
	Owner       string
	RepoName    string
	StateFilter string
	OpenURL     string
	MergedURL   string
	ClosedURL   string
	Filter      components.ListFilterData
	ClearURL    string

	Page       int
	TotalPages int
	PrevURL    string
	NextURL    string

	RepoEmpty   bool // no item in any state: the toolbar is hidden
	OpenCount   int
	MergedCount int
	ClosedCount int
	Rows        []components.PullTableRowData

	QueueURL     string // "" when no branch has a merge queue
	QueueWaiting int

	Bulk    *components.BulkSelectData
	Confirm components.ConfirmFactors // For Bulk.DeleteURL.
}

// owner is "" for an item from a query that doesn't name its repo, which is then the page's own.
func OtherRepo(pageOwner, pageRepo, owner, repo string) string {
	if owner == "" || strings.EqualFold(owner, pageOwner) && strings.EqualFold(repo, pageRepo) {
		return ""
	}
	return owner + "/" + repo
}

type LinkedIssue struct {
	Number    int
	Title     string
	State     string
	OtherRepo string
}

type LinkedIssuesSidebarData struct {
	Owner      string
	RepoName   string
	PullNumber int
	Linked     []LinkedIssue
	AllIssues  []LinkedIssue
	CanWrite   bool
}

type PullChromeCounts struct {
	ReadAt             time.Time
	ConversationCounts model.ConversationCounts
	CommitsCount       int
	ChecksTotal        int
	ChecksPassed       int
	FilesCount         int
	// MergedBy and MergedCommits describe a merged PR as it merged: afterwards its commit range is empty, and the
	// author may not be who merged it. MergedCommits is 0 for a PR merged before the count was recorded.
	MergedBy      string
	MergedCommits int
	HeadCI        components.CIBadge
	Blockers      []components.Blocker
	// Stack is nil for a pull request that isn't in one.
	Stack        *components.StackChain
	SinceReview  *SinceReview
	PendingCount int
	Commenting   components.ContributionNotice
	HeadPaused   bool
}

type SinceReview struct {
	Reviewed   model.ReviewedCommit
	ReviewedAt time.Time
	Known      bool
	Changes    []service.ReviewChange
}

func (s SinceReview) Dropped() int {
	n := 0
	for _, c := range s.Changes {
		if c.Dropped {
			n++
		}
	}
	return n
}

type FilesShown string

const (
	AllFiles     FilesShown = ""
	NewChanges   FilesShown = "changed"
	ChangedFiles FilesShown = "files"
)

func (s *SinceReview) Show(asked string) FilesShown {
	if s == nil || len(s.Changes) == 0 {
		return AllFiles
	}
	switch FilesShown(asked) {
	case NewChanges:
		return NewChanges
	case ChangedFiles:
		if s.Dropped() == len(s.Changes) {
			return NewChanges
		}
		return ChangedFiles
	}
	return AllFiles
}

func (c PullChromeCounts) ChangedFiles() int {
	if c.SinceReview == nil {
		return 0
	}
	return len(c.SinceReview.Changes)
}

type PullDetailData struct {
	BasePage
	PullChromeCounts
	Repo               model.Repository
	Pull               model.PullRequest
	Owner              string
	RepoName           string
	BodyHTML           string
	Labels             []model.Label
	Assignees          []model.User
	AllLabels          []model.Label
	Milestone          *model.Milestone
	AllMilestones      []model.Milestone
	CanWrite           bool
	Collaborators      []string
	HeadStatuses       []model.CommitStatus
	Reviews            []model.PullReview
	TeamRequests       []model.PullTeamReview
	RequestableTeams   []model.TeamRepoGrant
	Comments           []RenderedComment
	Participants       []string
	LinkedIssues       []LinkedIssue
	LinkableIssues     []LinkedIssue
	ThreadSubscription ThreadSubscriptionData
	AutoMergeEnabled   bool
	AutoMergeStrategy  string
	Mergeability       components.MergeabilityBoxData
	HeadBranchAction   string
	Activity           []ActivityItem
	Conversations      ConversationList
	// Nil for a visible pull request.
	Audience *PullAudience
	// Nil when nothing of it may be shown.
	MaintainerEdits *MaintainerEdits
	CanManage       bool
	Confirm         components.ConfirmFactors
	Deletion        DeletionStanding
}

// MaintainerEdits is the switch that lets the base's writers push to Head, "owner/name:branch".
type MaintainerEdits struct {
	On, MayChange, MayPush, PrivateFork bool
	Head                                string
	// Empty for a viewer who can't read the fork.
	HeadURL string
}

// MaintainerEditsOffer is the same switch on a pull request that isn't open yet.
type MaintainerEditsOffer struct {
	Branch                              string
	PrivateFork, DefaultBranch, Checked bool
}

type PullCommitsData struct {
	BasePage
	PullChromeCounts
	OwnerName   string
	Repo        *model.Repository
	Pull        *model.PullRequest
	Commits     []service.CommitSummary
	CanWrite    bool
	LoadError   bool
	Unavailable bool
}

type CheckRun struct {
	Title      string
	Status     string
	URL        string
	Meta       string
	Waiting    bool
	CanApprove bool
	// What a Job of the Run waits for a review of; empty when none does.
	Held string
	// What a writer approves with the Run; empty unless it waits for that.
	Sources         []SourceRow
	WorkflowChanged bool
	SourcesUnknown  bool
	Jobs            []components.CheckRow
}

type PullChecksData struct {
	BasePage
	PullChromeCounts
	OwnerName string
	Repo      *model.Repository
	Pull      *model.PullRequest
	Runs      []CheckRun
	Rows      []components.CheckRow
	// States are the states of the commit's statuses, so the banner counts what the tab badge counts even when two Runs
	// share a Job context.
	States    []string
	HeadSHA   string
	CanWrite  bool
	LoadError bool
}

type PullFilesData struct {
	BasePage
	PullChromeCounts
	OwnerName       string
	Repo            *model.Repository
	Pull            *model.PullRequest
	Tree            []components.DiffFileTreeItem
	Diff            *service.PRDiffResult
	Show            FilesShown
	Range           CommitRange
	HiddenThreads   map[string]int
	CanWrite        bool
	LineThreads     map[LineCommentKey][]RenderedThread
	FileThreads     map[string][]RenderedThread
	DetachedThreads []RenderedThread
	Unresolved      int
	FileViews       map[string]service.FileViewState
	Conflicts       map[string]bool
	LoadError       bool
	TooLarge        bool
	Unavailable     bool
	Symbols         components.DiffSymbols
}

type PullNewData struct {
	BasePage
	Repo         model.Repository
	Owner        string
	RepoName     string
	Title        string
	TemplateBody string
	Branches     []service.BranchInfo
	// BranchesFailed tells a listing that failed from a repository without branches; Branches is empty for both.
	BranchesFailed bool
	Base           string
	Head           string
	CanWrite       bool
	AllLabels      []model.Label
	Reviewer       components.ReviewerPickerData
	Error          string

	// HeadRepo is "owner/name", empty for the repository itself; HeadBranches are HeadRepo's branches.
	HeadRepo        string
	HeadRepoChoices []string
	HeadBranches    []service.BranchInfo
	Preview         *PullCompareData
}

type PullLabelSidebarData struct {
	Owner      string
	RepoName   string
	PullNumber int
	Labels     []model.Label
	AllLabels  []model.Label
	CanWrite   bool
}

type PullAssigneeSidebarData struct {
	Owner         string
	RepoName      string
	PullNumber    int
	Assignees     []model.User
	Collaborators []string
	CanWrite      bool
}

// LineCommentKey is a diff position. Line is a base-file line number when Side is "left" and a head-file one when it
// is "right", so the same Path and Line on the two sides can name different lines.
type LineCommentKey struct {
	Side string
	Path string
	Line int
}

// DiffLine names the line within its file; static/diff-threads.js matches a thread's row to its diff row by it.
func (k LineCommentKey) DiffLine() string {
	return k.Side + "-" + strconv.Itoa(k.Line)
}

func LinesLabel(startLine, line int) string {
	if startLine > 0 && startLine < line {
		return strconv.Itoa(startLine) + "-" + strconv.Itoa(line)
	}
	return strconv.Itoa(line)
}

func ThreadKeyOf(t model.PullReviewThread) LineCommentKey {
	return LineCommentKey{Side: t.DiffSide, Path: t.Path, Line: t.Line}
}

type PlacedThreads struct {
	OnLine   map[LineCommentKey][]RenderedThread
	OnFile   map[string][]RenderedThread
	Detached []RenderedThread
}

func ThreadsInSince(files []service.FileDiff, threads []model.PullReviewThread) (shown []model.PullReviewThread, hidden map[string]int) {
	whole, lines := map[string]bool{}, map[LineCommentKey]bool{}
	listed := map[string]bool{}
	for _, f := range files {
		path := f.DisplayPath()
		listed[path] = true
		whole[path] = f.ShowsPullLines()
		for _, h := range f.Hunks {
			for _, l := range h.Lines {
				if l.Type != "del" {
					lines[LineCommentKey{Side: "right", Path: path, Line: l.NewNum}] = true
				}
			}
		}
	}
	hidden = map[string]int{}
	for _, t := range threads {
		switch {
		case !listed[t.Path]:
		case whole[t.Path] || t.OutdatedAt != nil || lines[ThreadKeyOf(t)]:
			shown = append(shown, t)
		default:
			hidden[t.Path]++
		}
	}
	return shown, hidden
}

// HasOpenThread also counts a conversation with an unsent comment of the viewer, which no Unresolved count has.
func (d PullFilesData) HasOpenThread(path string) bool {
	open := func(t RenderedThread) bool {
		return !t.Resolved() || slices.ContainsFunc(t.Comments, func(c RenderedLineComment) bool { return c.IsPending() })
	}
	if slices.ContainsFunc(d.FileThreads[path], open) {
		return true
	}
	for k, threads := range d.LineThreads {
		if k.Path == path && slices.ContainsFunc(threads, open) {
			return true
		}
	}
	return false
}

func PlaceThreads(files []service.FileDiff, threads []RenderedThread) PlacedThreads {
	shown := map[LineCommentKey]bool{}
	inDiff := map[string]bool{}
	for _, f := range files {
		path := f.DisplayPath()
		inDiff[path] = true
		for _, h := range f.Hunks {
			for _, l := range h.Lines {
				if l.Type != "del" {
					shown[LineCommentKey{Side: "right", Path: path, Line: l.NewNum}] = true
				}
				if l.Type != "add" {
					shown[LineCommentKey{Side: "left", Path: path, Line: l.OldNum}] = true
				}
			}
		}
	}
	out := PlacedThreads{OnLine: map[LineCommentKey][]RenderedThread{}, OnFile: map[string][]RenderedThread{}}
	for _, t := range threads {
		key := ThreadKeyOf(t.PullReviewThread)
		switch {
		case !inDiff[t.Path]:
			t.Detached = true
			out.Detached = append(out.Detached, t)
		case t.OutdatedAt != nil || !shown[key]:
			t.Detached = true
			out.OnFile[t.Path] = append(out.OnFile[t.Path], t)
		default:
			out.OnLine[key] = append(out.OnLine[key], t)
		}
	}
	return out
}

type ThreadFragData struct {
	Owner          string
	RepoName       string
	PullNumber     int
	PullAuthorID   int64
	PullAuthorName string
	Thread         RenderedThread
	ViewerID       int64
	CanWrite       bool
	CanResolve     bool
	CanReply       bool
	PullOpen       bool
	Expanded       bool
	CanReview      bool
	PendingCount   int
}

func (d ThreadFragData) WithCommenting(n components.ContributionNotice) ThreadFragData {
	d.CanReply = d.CanReply && !n.Refused()
	return d
}

func (d ThreadFragData) WithPending(n int) ThreadFragData {
	d.PendingCount = n
	return d
}

func CanReviewPull(pr *model.PullRequest, viewerID int64, canWrite bool) bool {
	return viewerID != 0 && canWrite && pr.State == model.PRStateOpen && !pr.IsDraft
}

func NewThreadFragData(owner, repoName string, pr *model.PullRequest, t RenderedThread, viewerID int64, canWrite bool) ThreadFragData {
	return ThreadFragData{
		Owner:          owner,
		RepoName:       repoName,
		PullNumber:     pr.Number,
		PullAuthorID:   pr.AuthorID,
		PullAuthorName: pr.AuthorName,
		Thread:         t,
		ViewerID:       viewerID,
		CanWrite:       canWrite,
		CanResolve:     viewerID != 0 && t.HasPublished() && (canWrite || t.StartedByID == viewerID || pr.AuthorID == viewerID),
		CanReply:       viewerID != 0,
		CanReview:      CanReviewPull(pr, viewerID, canWrite),
		PullOpen:       pr.State == model.PRStateOpen,
	}
}

type LineCommentFormFragData struct {
	Owner        string
	RepoName     string
	PullNumber   int
	Path         string
	StartLine    int
	Line         int
	Side         string
	CanReview    bool
	PendingCount int
}

func PullHeadLabel(p *model.PullRequest) string {
	switch {
	case p.HeadRepoHidden:
		return "a fork"
	case p.CrossRepo && p.HeadRepo != "":
		return p.HeadRepo + ":" + p.HeadBranch
	default:
		return p.HeadBranch
	}
}

type PullCompareData struct {
	Owner     string
	RepoName  string
	Base      string
	BaseLabel string
	HeadLabel string
	// HeadOwner and HeadRepoName are the repository that holds the head, which is a fork's for a fork's branch.
	HeadOwner, HeadRepoName string
	NoHead                  bool
	// ListFailed means a repository's branches couldn't be listed, so no branch is claimed missing and no comparison is
	// attempted.
	ListFailed bool
	Missing    string
	// MissingIn is the fork ("owner/name") that lacks Missing, empty for the base repository.
	MissingIn   string
	MissingBase bool
	Comparison  *service.Comparison
	TooLarge    bool
	// Stack is the one a new pull request would join, with itself on top. The Compare page leaves it nil: it opens nothing.
	Stack   *components.StackChain
	Symbols components.DiffSymbols
	// Nil when the switch can't be offered.
	Edits *MaintainerEditsOffer
}

const BranchListingMessage = "The branches couldn't be loaded."

type ThreadConversation struct {
	ConversationViewer
	model.PullReviewThread
	Comments []RenderedLineComment
	Snippet  []service.SnippetLine
	ConversationCardState
}

func (t *ThreadConversation) SetSnippet(lines []service.SnippetLine) {
	t.Snippet = lines
	var commented []string
	for _, l := range lines {
		if l.Num >= t.FirstLine() {
			commented = append(commented, l.Text)
		}
	}
	whole := len(commented) == t.Line-t.FirstLine()+1
	for i := range t.Comments {
		c := &t.Comments[i]
		switch {
		case !c.IsSuggestion || c.AppliedAt != nil || c.DiffSide != "right":
		case whole:
			c.Original, c.HasOriginal = strings.Join(commented, "\n"), true
		case t.OutdatedAt != nil:
			c.Original, c.HasOriginal = "", false
		}
	}
}

func (t ThreadConversation) Lines() string { return LinesLabel(t.StartLine, t.Line) }

func (t ThreadConversation) MayResolve() bool { return t.CanResolve(t.StartedByID) }

func (t ThreadConversation) MayReply() bool { return t.CanComment() && t.PullOpen }

type ThreadResolvers struct {
	ViewerID     int64
	PullAuthorID int64
	CanWrite     bool
}

func (r ThreadResolvers) canResolve(startedByID int64) bool {
	return r.ViewerID != 0 && (r.CanWrite || startedByID == r.ViewerID || r.PullAuthorID == r.ViewerID)
}

func ThreadConversations(threads []model.PullReviewThread, comments []model.PullLineComment, render func([]model.PullLineComment) []RenderedLineComment, who ConversationViewer) []ThreadConversation {
	published := slices.DeleteFunc(slices.Clone(comments), func(c model.PullLineComment) bool { return c.IsPending() })
	byThread := map[int64][]RenderedLineComment{}
	for _, c := range render(published) {
		byThread[c.ThreadID] = append(byThread[c.ThreadID], c)
	}
	var out []ThreadConversation
	for _, t := range threads {
		if cs := byThread[t.ID]; len(cs) > 0 {
			out = append(out, ThreadConversation{ConversationViewer: who, PullReviewThread: t, Comments: cs})
		}
	}
	return out
}

const DiffExpandStep = 20

// DiffGap is a run of unchanged lines a pull request's diff leaves out, by new-side line number. Unchanged lines number
// New-Delta on the old side.
type DiffGap struct{ From, To, Delta int }

func (g DiffGap) Len() int { return max(0, g.To-g.From+1) }

func (g DiffGap) Split(dir string) (shown, rest DiffGap) {
	if g.Len() <= DiffExpandStep || dir == "all" {
		return g, DiffGap{From: 1, To: 0, Delta: g.Delta}
	}
	if dir == "up" {
		return DiffGap{g.To - DiffExpandStep + 1, g.To, g.Delta}, DiffGap{g.From, g.To - DiffExpandStep, g.Delta}
	}
	return DiffGap{g.From, g.From + DiffExpandStep - 1, g.Delta}, DiffGap{g.From + DiffExpandStep, g.To, g.Delta}
}

// Header is empty for the gap after the last hunk.
type DiffExpander struct {
	Endpoint string
	Layout   string // "unified" or "split"
	Path     string
	Blob     string
	Language string
	// At is the commit the file is read at, empty for the head.
	At     string
	Header string
	Gap    DiffGap
	// Detached marks a row with revealed lines between it and its hunk, so the hunk's header, which names a start line
	// now on screen below the row, is left out of it.
	Detached bool
	// FocusDir names the button this row's single "all" button stands in for, when a partial click left a gap small
	// enough to expand whole: the keyboard user pressed Up or Down, and focus-restore.js looks that key up.
	FocusDir string
}

func (e DiffExpander) CanUp() bool { return e.Header != "" }

func (e DiffExpander) CanDown() bool { return e.Gap.From > 1 }

func (e DiffExpander) Steps() int {
	n := 0
	if e.CanUp() {
		n++
	}
	if e.CanDown() {
		n++
	}
	return n
}

func (e DiffExpander) URL(dir string) string {
	q := url.Values{
		"layout": {e.Layout},
		"path":   {e.Path},
		"blob":   {e.Blob},
		"header": {e.Header},
		"from":   {strconv.Itoa(e.Gap.From)},
		"to":     {strconv.Itoa(e.Gap.To)},
		"delta":  {strconv.Itoa(e.Gap.Delta)},
		"dir":    {dir},
	}
	if e.Language != "" {
		q.Set("lang", e.Language)
	}
	if e.At != "" {
		q.Set("at", e.At)
	}
	if e.Detached {
		q.Set("detached", "1")
	}
	if e.FocusDir != "" {
		q.Set("fdir", e.FocusDir)
	}
	return e.Endpoint + "?" + q.Encode()
}

// FocusKey survives the swap that replaces the row with a smaller gap's row, so focus stays on the same control.
func (e DiffExpander) FocusKey(dir string) string {
	if dir == "all" && e.FocusDir != "" {
		dir = e.FocusDir
	}
	return "expand:" + e.Layout + ":" + e.Path + ":" + e.Header + ":" + dir
}

type DiffExpansion struct {
	Layout string
	Above  *DiffExpander
	Lines  []service.DiffLine
	Below  *DiffExpander
	// FocusKey goes on the first revealed row when the click left no expander row, so focus-restore.js lands there
	// instead of on <body>.
	FocusKey string
}

func PullDiffExpandEndpoint(owner, repo string, number int) string {
	return "/fragments/" + owner + "/" + repo + "/pulls/" + strconv.Itoa(number) + "/expand"
}

// Empty when the hunk starts at line 1, the only case where a hunk doesn't open with a context line.
func HunkGapAbove(f service.FileDiff, i int) DiffGap {
	if !expandable(f) {
		return DiffGap{From: 1}
	}
	first := f.Hunks[i].Lines[0]
	if first.Type != "ctx" {
		return DiffGap{From: 1}
	}
	from := 1
	if i > 0 {
		prev := f.Hunks[i-1].Lines
		from = prev[len(prev)-1].NewNum + 1
	}
	return DiffGap{From: from, To: first.NewNum - 1, Delta: first.NewNum - first.OldNum}
}

// A last hunk that doesn't close with a context line ends at the end of the file.
func GapAfterHunks(f service.FileDiff) DiffGap {
	if !expandable(f) || len(f.Hunks) == 0 {
		return DiffGap{From: 1}
	}
	lines := f.Hunks[len(f.Hunks)-1].Lines
	last := lines[len(lines)-1]
	if last.Type != "ctx" {
		return DiffGap{From: 1}
	}
	return DiffGap{From: last.NewNum + 1, To: f.NewLines, Delta: last.NewNum - last.OldNum}
}

func expandable(f service.FileDiff) bool {
	return !f.IsBinary && !f.IsNew && !f.IsDelete && !f.NewBlob.IsZero() && f.NewLines > 0
}
