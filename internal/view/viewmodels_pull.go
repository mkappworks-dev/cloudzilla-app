package view

import (
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

// PullsData holds template data for the pull request list page.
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
	Rows        []components.PRListRowData

	// Bulk is set when the viewer can triage: the rows get checkboxes and the list a selection bar.
	Bulk *components.BulkSelectData
}

// OtherRepo is "owner/repo" when the item is in a repo other than the page's
// own, where an item from a query that doesn't name its repo is assumed to be.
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
	ConvCount    int
	CommitsCount int
	ChecksTotal  int
	ChecksPassed int
	FilesCount   int
	Added        int
	Deleted      int
	// MergedBy and MergedCommits describe a merged PR as it merged: afterwards its commit range is empty, and the
	// author may not be who merged it. MergedCommits is 0 for a PR merged before the count was recorded.
	MergedBy      string
	MergedCommits int
	// HeadCI is the combined state of the head commit, shown beside the title.
	HeadCI components.CIBadge
	// Blockers is the strip under the header; the Conversation tab derives it from the merge box's own inputs.
	Blockers []components.Blocker
}

// PullDetailData holds template data for the pull request detail page.
type PullDetailData struct {
	BasePage
	PullChromeCounts
	Repo               model.Repository
	Pull               model.PullRequest
	Owner              string
	RepoName           string
	AuthorUsername     string // resolved by handler; empty -> chrome falls back to Pull.AuthorName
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
	Events             []model.PullEvent
	AutoMergeEnabled   bool
	AutoMergeStrategy  string
	Mergeability       components.MergeabilityBoxData
	// HeadBranchAction is what the merged pull request's card offers the viewer: "delete" or "restore" the head
	// branch, or "" for neither.
	HeadBranchAction string
	// PendingCount is how many comments the viewer holds in their pending review.
	PendingCount int
	// ReviewThreads lists, per review ID, the threads that review published.
	ReviewThreads map[int64][]ReviewThreadItem
	// UnresolvedThreads ends the timeline of an open pull request; nil otherwise.
	UnresolvedThreads []UnresolvedThreadItem
}

type PullCommitsData struct {
	BasePage
	PullChromeCounts
	OwnerName      string
	Repo           *model.Repository
	Pull           *model.PullRequest
	AuthorUsername string
	Commits        []service.CommitSummary
	CanWrite       bool
	LoadError      bool
	// Unavailable marks a merged PR whose commits were never recorded.
	Unavailable bool
}

// CheckRun is one workflow Run on a pull request's head commit with its Jobs.
type CheckRun struct {
	Title      string
	Status     string
	URL        string
	Meta       string
	Waiting    bool
	CanApprove bool
	Jobs       []components.CheckRow
}

type PullChecksData struct {
	BasePage
	PullChromeCounts
	OwnerName      string
	Repo           *model.Repository
	Pull           *model.PullRequest
	AuthorUsername string
	Runs           []CheckRun
	// Rows are the statuses no Run owns, posted by external CI.
	Rows []components.CheckRow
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
	OwnerName      string
	Repo           *model.Repository
	Pull           *model.PullRequest
	AuthorUsername string
	Tree           []components.DiffFileTreeItem
	Diff           *service.PRDiffResult
	CanWrite       bool
	// LineThreads places each thread by its position; threads at one position are in creation order.
	LineThreads map[LineCommentKey][]RenderedThread
	// FileThreads are a file's Outdated threads and those whose line is in none of its hunks, by path, rendered above
	// its first hunk.
	FileThreads map[string][]RenderedThread
	// DetachedThreads are on files no longer in the diff, rendered above the first file.
	DetachedThreads []RenderedThread
	// Unresolved counts the pull request's unresolved threads.
	Unresolved int
	// PendingCount is how many comments the viewer holds in their pending review.
	PendingCount int
	// FileViews is the signed-in viewer's mark on each file by display path; anonymous viewers have none.
	FileViews map[string]service.FileViewState
	// Conflicts holds the paths both branches changed, the ones the merge box lists, by path.
	Conflicts map[string]bool
	LoadError bool
	// Unavailable marks a merged PR whose diff was never recorded.
	Unavailable bool
}

type PullNewData struct {
	BasePage
	Repo         model.Repository
	Owner        string
	RepoName     string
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

	// HeadRepo is the "owner/name" the head branch is taken from, empty for the repository itself. HeadRepoChoices
	// are the other repositories of the fork network the viewer can write to; HeadBranches are HeadRepo's branches.
	HeadRepo        string
	HeadRepoChoices []string
	HeadBranches    []service.BranchInfo
	// Preview is nil only when there is no base branch to compare with.
	Preview *PullCompareData
}

// PullLabelSidebarData holds template data for the PR label sidebar HTMX fragment.
type PullLabelSidebarData struct {
	Owner      string
	RepoName   string
	PullNumber int
	Labels     []model.Label
	AllLabels  []model.Label
	CanWrite   bool
}

// PullAssigneeSidebarData holds template data for the PR assignee sidebar HTMX fragment.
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

func ThreadKeyOf(t model.PullReviewThread) LineCommentKey {
	return LineCommentKey{Side: t.DiffSide, Path: t.Path, Line: t.Line}
}

// PlacedThreads is where each thread of a pull request renders on the Files tab.
type PlacedThreads struct {
	OnLine   map[LineCommentKey][]RenderedThread
	OnFile   map[string][]RenderedThread
	Detached []RenderedThread
}

// PlaceThreads puts a thread on its line when that line is in a hunk of the file's diff and it isn't Outdated, else
// above its file's first hunk, else above the first file. Threads keep their order within each place.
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

// ThreadFragData holds template data for one review thread's HTMX fragment.
type ThreadFragData struct {
	Owner        string
	RepoName     string
	PullNumber   int
	PullAuthorID int64
	Thread       RenderedThread
	ViewerID     int64
	CanWrite     bool
	// CanResolve is true for the thread's starter, the pull request's author and writers.
	CanResolve bool
	// CanReply is true for a signed-in viewer on an open pull request.
	CanReply bool
	// PullOpen gates Apply suggestion: a suggestion can only be committed to an open PR's head branch.
	PullOpen bool
	// Expanded shows a resolved thread open, as after a reply or edit in it.
	Expanded bool
	// CanReview is true when the viewer may hold comments in a pending review.
	CanReview bool
	// PendingCount is how many comments the viewer holds in their pending review; above zero the reply's primary
	// button reads "Add review comment".
	PendingCount int
}

// WithPending sets the viewer's pending comment count.
func (d ThreadFragData) WithPending(n int) ThreadFragData {
	d.PendingCount = n
	return d
}

// CanReviewPull is the Review changes button's rule: a signed-in writer, on an open pull request that is not a draft.
func CanReviewPull(pr *model.PullRequest, viewerID int64, canWrite bool) bool {
	return viewerID != 0 && canWrite && pr.State == model.PRStateOpen && !pr.IsDraft
}

// NewThreadFragData fills a thread's fragment for a viewer; viewerID is zero when signed out.
func NewThreadFragData(owner, repoName string, pr *model.PullRequest, t RenderedThread, viewerID int64, canWrite bool) ThreadFragData {
	return ThreadFragData{
		Owner:        owner,
		RepoName:     repoName,
		PullNumber:   pr.Number,
		PullAuthorID: pr.AuthorID,
		Thread:       t,
		ViewerID:     viewerID,
		CanWrite:     canWrite,
		CanResolve:   viewerID != 0 && t.HasPublished() && (canWrite || t.StartedByID == viewerID || pr.AuthorID == viewerID),
		CanReply:     viewerID != 0,
		CanReview:    CanReviewPull(pr, viewerID, canWrite),
		PullOpen:     pr.State == model.PRStateOpen,
	}
}

// LineCommentFormFragData holds template data for the inline comment form HTMX fragment.
type LineCommentFormFragData struct {
	Owner      string
	RepoName   string
	PullNumber int
	Path       string
	Line       int
	// Side is the diff side the line number belongs to: "right" or "left" for a deleted line.
	Side string
	// CanReview offers "Start a review" beside "Add single comment"; PendingCount above zero makes it "Add review comment".
	CanReview    bool
	PendingCount int
}

// PullHeadLabel is the head as a reader names it: the branch for a same-repository PR, owner/name:branch for a fork's,
// and "a fork" when the viewer may not know which.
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

// PullCompareData is the comparison a new pull request would open with.
type PullCompareData struct {
	Owner    string
	RepoName string
	Base     string
	// BaseLabel and HeadLabel name the branches for display, each with its repository when the head is a fork's.
	BaseLabel string
	HeadLabel string
	// NoHead means no head branch is picked yet.
	NoHead bool
	// ListFailed means a repository's branches couldn't be listed, so no branch is claimed missing and no comparison is
	// attempted.
	ListFailed bool
	// Missing names the base or head branch the repository doesn't have; the comparison is then never attempted.
	Missing string
	// MissingIn is the fork ("owner/name") that lacks Missing, empty for the base repository.
	MissingIn string
	// MissingBase is true when Missing is the base branch, so the error and focus go to the Base picker.
	MissingBase bool
	// Comparison is nil when it couldn't be computed.
	Comparison *service.Comparison
}

// BranchListingMessage is shown when branches couldn't be listed.
const BranchListingMessage = "The branches couldn't be loaded."

// ReviewThreadItem is one line of a review's thread list on the Conversation tab.
type ReviewThreadItem struct {
	ID       int64
	Path     string
	Line     int
	Excerpt  string
	Replies  int
	Resolved bool
	Outdated bool
}

// reviewExcerptRunes fills the two lines a phone shows; the row clamps it to fit.
const reviewExcerptRunes = 160

// ReviewThreadsByReview groups threads under each review that published a comment in them. Both inputs must already be
// filtered for the viewer; pending comments are skipped so a reply count never includes unpublished ones.
func ReviewThreadsByReview(threads []model.PullReviewThread, comments []model.PullLineComment) map[int64][]ReviewThreadItem {
	byThread := map[int64][]model.PullLineComment{}
	for _, c := range comments {
		if !c.IsPending() {
			byThread[c.ThreadID] = append(byThread[c.ThreadID], c)
		}
	}
	out := map[int64][]ReviewThreadItem{}
	for _, t := range threads {
		cs := byThread[t.ID]
		if len(cs) == 0 {
			continue
		}
		item := ReviewThreadItem{
			ID: t.ID, Path: t.Path, Line: t.Line, Excerpt: reviewExcerpt(cs[0].Body),
			Replies: len(cs) - 1, Resolved: t.Resolved(), Outdated: t.OutdatedAt != nil,
		}
		seen := map[int64]bool{}
		for _, c := range cs {
			if c.ReviewID != nil && !seen[*c.ReviewID] {
				seen[*c.ReviewID] = true
				out[*c.ReviewID] = append(out[*c.ReviewID], item)
			}
		}
	}
	return out
}

// UnresolvedThreadItem is one row of the Conversation tab's list of open threads.
type UnresolvedThreadItem struct {
	ReviewThreadItem
	Author     string
	CanResolve bool
	// Comments is the whole thread, read in place before it is resolved.
	Comments []RenderedLineComment
}

// ThreadResolvers says who is viewing, against the rule the resolve endpoint applies: the thread's starter, the pull
// request's author and writers.
type ThreadResolvers struct {
	ViewerID     int64 // zero for an anonymous viewer
	PullAuthorID int64
	CanWrite     bool
}

func (r ThreadResolvers) canResolve(t model.PullReviewThread) bool {
	return r.ViewerID != 0 && (r.CanWrite || t.StartedByID == r.ViewerID || r.PullAuthorID == r.ViewerID)
}

// UnresolvedThreads lists the open threads that hold a published comment, in the order given, which is the count
// CountUnresolved makes. Both inputs must already be filtered for the viewer. render turns the listed threads' comments
// into their views.
func UnresolvedThreads(threads []model.PullReviewThread, comments []model.PullLineComment, render func([]model.PullLineComment) []RenderedLineComment, who ThreadResolvers) []UnresolvedThreadItem {
	byThread := map[int64][]model.PullLineComment{}
	for _, c := range comments {
		if !c.IsPending() {
			byThread[c.ThreadID] = append(byThread[c.ThreadID], c)
		}
	}
	var out []UnresolvedThreadItem
	var listed []model.PullLineComment
	for _, t := range threads {
		cs := byThread[t.ID]
		if t.Resolved() || len(cs) == 0 {
			continue
		}
		out = append(out, UnresolvedThreadItem{
			ReviewThreadItem: ReviewThreadItem{
				ID: t.ID, Path: t.Path, Line: t.Line, Excerpt: reviewExcerpt(cs[0].Body),
				Replies: len(cs) - 1, Outdated: t.OutdatedAt != nil,
			},
			Author:     cs[0].AuthorName,
			CanResolve: who.canResolve(t),
		})
		listed = append(listed, cs...)
	}
	rendered := map[int64][]RenderedLineComment{}
	for _, c := range render(listed) {
		rendered[c.ThreadID] = append(rendered[c.ThreadID], c)
	}
	for i := range out {
		out[i].Comments = rendered[out[i].ID]
	}
	return out
}

func reviewExcerpt(body string) string {
	text := strings.Join(strings.Fields(service.WithoutSuggestion(body)), " ")
	if text == "" {
		return "Suggested change"
	}
	if utf8.RuneCountInString(text) <= reviewExcerptRunes {
		return text
	}
	return string([]rune(text)[:reviewExcerptRunes]) + "…"
}

// DiffExpandStep is how many hidden lines one up or down click reveals; a smaller gap expands whole.
const DiffExpandStep = 20

// DiffGap is a run of unchanged lines a pull request's diff leaves out, by new-side line number. Unchanged lines number
// New-Delta on the old side.
type DiffGap struct{ From, To, Delta int }

func (g DiffGap) Len() int { return max(0, g.To-g.From+1) }

// Split is the part of g one click in dir reveals and the part still hidden.
func (g DiffGap) Split(dir string) (shown, rest DiffGap) {
	if g.Len() <= DiffExpandStep || dir == "all" {
		return g, DiffGap{From: 1, To: 0, Delta: g.Delta}
	}
	if dir == "up" {
		return DiffGap{g.To - DiffExpandStep + 1, g.To, g.Delta}, DiffGap{g.From, g.To - DiffExpandStep, g.Delta}
	}
	return DiffGap{g.From, g.From + DiffExpandStep - 1, g.Delta}, DiffGap{g.From + DiffExpandStep, g.To, g.Delta}
}

// DiffExpander is the row standing where a pull request's diff hides lines: the gap above a hunk, carrying the hunk's
// header, or the gap after the last hunk, with no header.
type DiffExpander struct {
	Endpoint string
	Layout   string // "unified" or "split"
	Path     string
	Blob     string
	Header   string
	Gap      DiffGap
	// Detached marks a row with revealed lines between it and its hunk, so the hunk's header, which names a start line
	// now on screen below the row, is left out of it.
	Detached bool
	// FocusDir names the button this row's single "all" button stands in for, when a partial click left a gap small
	// enough to expand whole: the keyboard user pressed Up or Down, and focus-restore.js looks that key up.
	FocusDir string
}

// CanUp reports whether lines can be revealed upward from the hunk below the gap.
func (e DiffExpander) CanUp() bool { return e.Header != "" }

// CanDown reports whether lines can be revealed downward from the hunk above the gap.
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

// DiffExpansion is what one expand click swaps in for its row: the lines it reveals, with the rest of the gap's row
// above them (expanding up) or below them (expanding down).
type DiffExpansion struct {
	Layout string
	Above  *DiffExpander
	Lines  []service.DiffLine
	Below  *DiffExpander
	// FocusKey goes on the first revealed row when the click left no expander row, so focus-restore.js lands there
	// instead of on <body>.
	FocusKey string
}

// PullDiffExpandEndpoint is where a pull request's diff loads hidden lines from.
func PullDiffExpandEndpoint(owner, repo string, number int) string {
	return "/fragments/" + owner + "/" + repo + "/pulls/" + strconv.Itoa(number) + "/expand"
}

// HunkGapAbove is the hidden run between hunk i and the one before it (or the file's start). It is empty when the
// hunk starts at line 1, the only case where a hunk doesn't open with a context line.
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

// GapAfterHunks is the hidden run between the last hunk and the end of the file. A last hunk that doesn't close with a
// context line ends at the end of the file.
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
