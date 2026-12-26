package service

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type githubSource struct {
	*sourceClient
	owner, repo string
	registry    registryAccess
	home        *githubHome
}

type githubUser struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
	Email string `json:"email"`
}

func (u *githubUser) person() sourcePerson {
	if u == nil || u.Login == "" {
		return sourceNobody
	}
	return sourcePerson{id: strconv.FormatInt(u.ID, 10), login: u.Login}
}

func (g *githubSource) path(suffix string) string {
	return "/repos/" + url.PathEscape(g.owner) + "/" + url.PathEscape(g.repo) + suffix
}

func (g *githubSource) page(cursor, suffix string, query url.Values) string {
	if cursor != "" {
		return cursor
	}
	if query == nil {
		query = url.Values{}
	}
	query.Set("per_page", "100")
	return g.endpoint(g.path(suffix), query)
}

func (g *githubSource) check(ctx context.Context, job model.Import) (sourceInfo, error) {
	var repo struct {
		Private     bool     `json:"private"`
		Description string   `json:"description"`
		Homepage    string   `json:"homepage"`
		Topics      []string `json:"topics"`
		License     struct {
			ID string `json:"spdx_id"`
		} `json:"license"`
	}
	if _, err := g.get(ctx, g.endpoint(g.path(""), nil), &repo); err != nil {
		return sourceInfo{}, err
	}
	info := sourceInfo{private: repo.Private, about: sourceAbout(repo.Description, repo.Homepage, repo.License.ID, repo.Topics)}
	for _, list := range []string{"/issues", "/pulls"} {
		var newest []struct {
			Number int `json:"number"`
		}
		q := url.Values{"state": {"all"}, "sort": {"created"}, "direction": {"desc"}, "per_page": {"1"}}
		if _, err := g.get(ctx, g.endpoint(g.path(list), q), &newest); err != nil && !sourceRefused(err) {
			return sourceInfo{}, err
		}
		if len(newest) > 0 {
			info.floor = max(info.floor, newest[0].Number)
		}
	}
	newest, err := g.newestDiscussion(ctx)
	var status *sourceStatusError
	switch {
	case job.Discussions && errors.As(err, &status):
		return sourceInfo{}, errImportDiscussionsRefused
	case err != nil && !sourceRefused(err):
		return sourceInfo{}, err
	}
	info.floor = max(info.floor, newest)
	if job.Packages {
		if err := g.checkPackages(ctx); err != nil {
			return sourceInfo{}, err
		}
	}
	var me githubUser
	if _, err := g.get(ctx, g.endpoint("/user", nil), &me); err != nil && !sourceRefused(err) {
		return sourceInfo{}, err
	}
	if me.ID != 0 {
		info.account = strconv.FormatInt(me.ID, 10)
	}
	return info, nil
}

func sourceRefused(err error) bool {
	var status *sourceStatusError
	return errors.Is(err, errSourceGone) || errors.As(err, &status)
}

func (g *githubSource) labels(ctx context.Context, cursor string) ([]importLabel, string, error) {
	var raw []struct{ Name, Color, Description string }
	next, err := g.get(ctx, g.page(cursor, "/labels", nil), &raw)
	out := make([]importLabel, len(raw))
	for i, l := range raw {
		out[i] = importLabel{name: l.Name, color: l.Color, description: l.Description}
	}
	return out, next, err
}

type githubMilestone struct {
	Number      int        `json:"number"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	State       string     `json:"state"`
	DueOn       *time.Time `json:"due_on"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	ClosedAt    *time.Time `json:"closed_at"`
	URL         string     `json:"html_url"`
}

func (g *githubSource) milestones(ctx context.Context) ([]sourceMilestone, error) {
	raw, err := allPages(g.sourceClient, func(cursor string) (out []githubMilestone, next string, err error) {
		next, err = g.get(ctx, g.page(cursor, "/milestones", url.Values{"state": {"all"}}), &out)
		return out, next, err
	})
	out := make([]sourceMilestone, len(raw))
	for i, m := range raw {
		out[i] = sourceMilestone{
			key: strconv.Itoa(m.Number), number: m.Number, title: m.Title, description: m.Description, closed: m.State == "closed",
			due: m.DueOn, created: m.CreatedAt, updated: m.UpdatedAt, closedAt: m.ClosedAt, url: m.URL,
		}
	}
	return out, err
}

type githubIssue struct {
	Number      int         `json:"number"`
	Title       string      `json:"title"`
	Body        string      `json:"body"`
	State       string      `json:"state"`
	StateReason string      `json:"state_reason"`
	User        *githubUser `json:"user"`
	ClosedBy    *githubUser `json:"closed_by"`
	Locked      bool        `json:"locked"`
	CreatedAt   time.Time   `json:"created_at"`
	UpdatedAt   time.Time   `json:"updated_at"`
	ClosedAt    *time.Time  `json:"closed_at"`
	HTMLURL     string      `json:"html_url"`
	URL         string      `json:"url"`
	Labels      []struct {
		Name string `json:"name"`
	} `json:"labels"`
	Milestone *struct {
		Number int `json:"number"`
	} `json:"milestone"`
	PullRequest *struct{} `json:"pull_request"`
}

func (i githubIssue) issue() sourceIssue {
	out := sourceIssue{
		number: i.Number, title: i.Title, body: i.Body, author: i.User.person(), closed: i.State == "closed",
		notPlanned: i.StateReason == "not_planned" || i.StateReason == "duplicate",
		created:    i.CreatedAt, updated: i.UpdatedAt, closedAt: i.ClosedAt, closedBy: i.ClosedBy.person(),
		locked: i.Locked, url: i.HTMLURL, apiURL: i.URL,
	}
	for _, l := range i.Labels {
		out.labels = append(out.labels, l.Name)
	}
	if i.Milestone != nil {
		out.milestone = strconv.Itoa(i.Milestone.Number)
	}
	return out
}

var githubOldestFirst = url.Values{"state": {"all"}, "sort": {"created"}, "direction": {"asc"}}

func oldestFirst() url.Values {
	q := url.Values{}
	for k, v := range githubOldestFirst {
		q[k] = v
	}
	return q
}

func (g *githubSource) issues(ctx context.Context, cursor string) ([]sourceIssue, string, error) {
	var raw []githubIssue
	next, err := g.get(ctx, g.page(cursor, "/issues", oldestFirst()), &raw)
	var out []sourceIssue
	for _, i := range raw {
		if i.PullRequest == nil {
			out = append(out, i.issue())
		}
	}
	return out, next, err
}

func (g *githubSource) graphQL(ctx context.Context, query string, vars map[string]any, data any) error {
	address := *g.base
	address.Path = "/graphql"
	if strings.HasSuffix(g.base.Path, "/api/v3") {
		address.Path = "/api/graphql"
	}
	var out struct {
		Data   any `json:"data"`
		Errors []struct {
			Type string `json:"type"`
		} `json:"errors"`
	}
	vars["owner"], vars["repo"] = g.owner, g.repo
	for limited := 0; ; limited++ {
		out.Data, out.Errors = data, nil
		if _, err := g.request(ctx, http.MethodPost, address.String(), "", map[string]any{"query": query, "variables": vars}, &out); err != nil {
			return err
		}
		if len(out.Errors) == 0 {
			return nil
		}
		if out.Errors[0].Type != "RATE_LIMITED" {
			return &sourceStatusError{http.StatusUnprocessableEntity}
		}
		if err := g.pauseUntil(ctx, g.now().Add(importUnnamedWait<<min(limited, 10)), limited+1); err != nil {
			return err
		}
	}
}

func (g *githubSource) pinned(ctx context.Context) ([]int, error) {
	var data struct {
		Repository struct {
			PinnedIssues struct {
				Nodes []struct {
					Issue struct {
						Number int `json:"number"`
					} `json:"issue"`
				} `json:"nodes"`
			} `json:"pinnedIssues"`
		} `json:"repository"`
	}
	err := g.graphQL(ctx, `query($owner:String!,$repo:String!){repository(owner:$owner,name:$repo){pinnedIssues(first:10){nodes{issue{number}}}}}`,
		map[string]any{}, &data)
	var out []int
	for _, n := range data.Repository.PinnedIssues.Nodes {
		out = append(out, n.Issue.Number)
	}
	return out, err
}

type githubComment struct {
	ID        int64       `json:"id"`
	Body      string      `json:"body"`
	User      *githubUser `json:"user"`
	CreatedAt time.Time   `json:"created_at"`
	UpdatedAt time.Time   `json:"updated_at"`
	HTMLURL   string      `json:"html_url"`
	URL       string      `json:"url"`
	IssueURL  string      `json:"issue_url"`

	ReviewID          int64  `json:"pull_request_review_id"`
	InReplyTo         int64  `json:"in_reply_to_id"`
	Path              string `json:"path"`
	Side              string `json:"side"`
	Line              int    `json:"line"`
	StartLine         int    `json:"start_line"`
	OriginalLine      int    `json:"original_line"`
	OriginalStartLine int    `json:"original_start_line"`
	CommitID          string `json:"commit_id"`
	OriginalCommitID  string `json:"original_commit_id"`
	SubjectType       string `json:"subject_type"`
}

func (c githubComment) comment() sourceComment {
	return sourceComment{
		key: strconv.FormatInt(c.ID, 10), author: c.User.person(), body: c.Body, created: c.CreatedAt, updated: c.UpdatedAt,
		url: c.HTMLURL, apiURL: c.URL,
	}
}

var githubPullURLRe = regexp.MustCompile(`/pull/\d+#[^/]*$`)

func (g *githubSource) comments(ctx context.Context, cursor string) ([]sourceComment, string, error) {
	var raw []githubComment
	next, err := g.get(ctx, g.page(cursor, "/issues/comments", url.Values{"sort": {"created"}, "direction": {"asc"}}), &raw)
	out := make([]sourceComment, len(raw))
	for i, c := range raw {
		out[i] = c.comment()
		out[i].number, _ = strconv.Atoi(c.IssueURL[strings.LastIndexByte(c.IssueURL, '/')+1:])
		out[i].onPull = githubPullURLRe.MatchString(c.HTMLURL)
	}
	return out, next, err
}

type githubPull struct {
	githubIssue
	Draft       bool        `json:"draft"`
	MergedAt    *time.Time  `json:"merged_at"`
	MergedBy    *githubUser `json:"merged_by"`
	MergeCommit string      `json:"merge_commit_sha"`
	Head        githubEnd   `json:"head"`
	Base        githubEnd   `json:"base"`
}

type githubEnd struct {
	Ref  string `json:"ref"`
	SHA  string `json:"sha"`
	User *githubUser
	Repo *struct {
		FullName string `json:"full_name"`
	} `json:"repo"`
}

func (g *githubSource) pulls(ctx context.Context, cursor string) ([]sourcePull, string, error) {
	var raw []githubPull
	next, err := g.get(ctx, g.page(cursor, "/pulls", oldestFirst()), &raw)
	out := make([]sourcePull, len(raw))
	for i, p := range raw {
		pull := sourcePull{
			sourceIssue: p.issue(), draft: p.Draft, merged: p.MergedAt != nil, mergedAt: p.MergedAt, mergeCommit: p.MergeCommit,
			head: p.Head.Ref, base: p.Base.Ref, headSHA: p.Head.SHA, baseSHA: p.Base.SHA,
		}
		if p.Head.Repo == nil || p.Base.Repo == nil || !strings.EqualFold(p.Head.Repo.FullName, p.Base.Repo.FullName) {
			pull.fromFork = true
			if p.Head.Repo != nil {
				pull.headRepo = p.Head.Repo.FullName
			}
		}
		out[i] = pull
	}
	return out, next, err
}

func (g *githubSource) pullDetails(ctx context.Context, p *sourcePull) error {
	switch {
	case p.merged:
		var full githubPull
		if _, err := g.get(ctx, g.endpoint(g.path("/pulls/"+strconv.Itoa(p.number)), nil), &full); err != nil {
			return err
		}
		p.mergedBy, p.mergeCommit = full.MergedBy.person(), full.MergeCommit
	case p.closed:
		var issue githubIssue
		if _, err := g.get(ctx, g.endpoint(g.path("/issues/"+strconv.Itoa(p.number)), nil), &issue); err != nil {
			return err
		}
		p.closedBy = issue.ClosedBy.person()
	}
	return nil
}

func (g *githubSource) pullTalk(ctx context.Context, number int) (sourceTalk, error) {
	base := "/pulls/" + strconv.Itoa(number)
	var talk sourceTalk
	type review struct {
		ID          int64       `json:"id"`
		User        *githubUser `json:"user"`
		Body        string      `json:"body"`
		State       string      `json:"state"`
		SubmittedAt time.Time   `json:"submitted_at"`
		CommitID    string      `json:"commit_id"`
		HTMLURL     string      `json:"html_url"`
	}
	reviews, err := allPages(g.sourceClient, func(cursor string) (out []review, next string, err error) {
		next, err = g.get(ctx, g.page(cursor, base+"/reviews", nil), &out)
		return out, next, err
	})
	if err != nil {
		return talk, err
	}
	for _, r := range reviews {
		state, ok := githubReviewStates[r.State]
		if !ok {
			continue
		}
		id := strconv.FormatInt(r.ID, 10)
		talk.reviews = append(talk.reviews, sourceReview{
			key: id, author: r.User.person(), state: state, body: r.Body, submitted: r.SubmittedAt, commit: r.CommitID,
			url: r.HTMLURL, apiURL: g.endpoint(g.path(base+"/reviews/"+id), nil),
		})
	}
	comments, err := allPages(g.sourceClient, func(cursor string) (out []githubComment, next string, err error) {
		next, err = g.get(ctx, g.page(cursor, base+"/comments", nil), &out)
		return out, next, err
	})
	if err != nil || len(comments) == 0 {
		return talk, err
	}
	resolved, err := g.resolvedThreads(ctx, number)
	if err != nil && !sourceRefused(err) {
		return talk, err
	}
	talk.threads = githubThreads(comments, resolved)
	return talk, nil
}

var githubReviewStates = map[string]model.PRReviewState{
	"APPROVED": model.PRReviewApproved, "CHANGES_REQUESTED": model.PRReviewChangesRequested,
	"COMMENTED": model.PRReviewCommented, "DISMISSED": model.PRReviewDismissed,
}

func githubThreads(comments []githubComment, resolved map[int64]sourcePerson) []sourceThread {
	index := map[int64]int{}
	var threads []sourceThread
	for _, c := range comments {
		line := sourceLineComment{sourceComment: c.comment()}
		if c.ReviewID != 0 {
			line.review = strconv.FormatInt(c.ReviewID, 10)
		}
		if at, ok := index[c.InReplyTo]; ok && c.InReplyTo != 0 {
			threads[at].comments = append(threads[at].comments, line)
			index[c.ID] = at
			continue
		}
		t := sourceThread{key: line.key, path: c.Path, side: "right", startLine: c.StartLine, line: c.Line, commit: c.CommitID, comments: []sourceLineComment{line}}
		if c.Side == "LEFT" {
			t.side, t.beforeCommit = "left", true
		}
		switch {
		case c.SubjectType == "file":
			t.line = importFileLine
		case c.Line == 0:
			t.outdated, t.startLine, t.line, t.commit = true, c.OriginalStartLine, c.OriginalLine, c.OriginalCommitID
		}
		if by, ok := resolved[c.ID]; ok {
			t.resolved, t.resolvedBy = true, by
		}
		index[c.ID] = len(threads)
		threads = append(threads, t)
	}
	for i := range threads {
		threads[i].resolvedAt = threads[i].comments[len(threads[i].comments)-1].updated
	}
	return threads
}

func (g *githubSource) resolvedThreads(ctx context.Context, number int) (map[int64]sourcePerson, error) {
	const query = `query($owner:String!,$repo:String!,$number:Int!,$after:String){repository(owner:$owner,name:$repo){pullRequest(number:$number){reviewThreads(first:100,after:$after){pageInfo{hasNextPage endCursor}nodes{isResolved resolvedBy{login databaseId} comments(first:1){nodes{databaseId}}}}}}}`
	type thread struct {
		IsResolved bool `json:"isResolved"`
		ResolvedBy *struct {
			Login      string `json:"login"`
			DatabaseID int64  `json:"databaseId"`
		} `json:"resolvedBy"`
		Comments struct {
			Nodes []struct {
				DatabaseID int64 `json:"databaseId"`
			} `json:"nodes"`
		} `json:"comments"`
	}
	threads, err := allPages(g.sourceClient, func(cursor string) ([]thread, string, error) {
		var data struct {
			Repository struct {
				PullRequest struct {
					ReviewThreads struct {
						PageInfo struct {
							HasNextPage bool   `json:"hasNextPage"`
							EndCursor   string `json:"endCursor"`
						} `json:"pageInfo"`
						Nodes []thread `json:"nodes"`
					} `json:"reviewThreads"`
				} `json:"pullRequest"`
			} `json:"repository"`
		}
		vars := map[string]any{"number": number}
		if cursor != "" {
			vars["after"] = cursor
		}
		err := g.graphQL(ctx, query, vars, &data)
		page := data.Repository.PullRequest.ReviewThreads
		if !page.PageInfo.HasNextPage {
			page.PageInfo.EndCursor = ""
		}
		return page.Nodes, page.PageInfo.EndCursor, err
	})
	out := map[int64]sourcePerson{}
	for _, t := range threads {
		if !t.IsResolved || len(t.Comments.Nodes) == 0 {
			continue
		}
		by := sourceNobody
		if t.ResolvedBy != nil {
			by = (&githubUser{ID: t.ResolvedBy.DatabaseID, Login: t.ResolvedBy.Login}).person()
		}
		out[t.Comments.Nodes[0].DatabaseID] = by
	}
	return out, err
}

func (g *githubSource) releases(ctx context.Context, cursor string) ([]sourceRelease, string, error) {
	var raw []struct {
		ID          int64       `json:"id"`
		TagName     string      `json:"tag_name"`
		Name        string      `json:"name"`
		Body        string      `json:"body"`
		Draft       bool        `json:"draft"`
		Prerelease  bool        `json:"prerelease"`
		CreatedAt   time.Time   `json:"created_at"`
		PublishedAt *time.Time  `json:"published_at"`
		Author      *githubUser `json:"author"`
		HTMLURL     string      `json:"html_url"`
		URL         string      `json:"url"`
		Assets      []struct {
			ID    int64  `json:"id"`
			Name  string `json:"name"`
			Size  int64  `json:"size"`
			State string `json:"state"`
		} `json:"assets"`
	}
	next, err := g.get(ctx, g.page(cursor, "/releases", nil), &raw)
	out := make([]sourceRelease, len(raw))
	for i, r := range raw {
		out[i] = sourceRelease{
			key: strconv.FormatInt(r.ID, 10), tag: r.TagName, name: r.Name, body: r.Body, draft: r.Draft, prerelease: r.Prerelease,
			created: r.CreatedAt, published: r.PublishedAt, author: r.Author.person(), url: r.HTMLURL, apiURL: r.URL,
		}
		for _, a := range r.Assets {
			id := strconv.FormatInt(a.ID, 10)
			if a.State == "" || a.State == "uploaded" {
				out[i].files = append(out[i].files, importFile{key: id, name: a.Name, size: a.Size, trusted: true, address: g.endpoint(g.path("/releases/assets/"+id), nil)})
			}
		}
	}
	return out, next, err
}

func (g *githubSource) publicEmail(ctx context.Context, p sourcePerson) (string, error) {
	var u githubUser
	_, err := g.get(ctx, g.endpoint("/users/"+url.PathEscape(p.login), nil), &u)
	if err != nil || u.person().id != p.id {
		return "", err
	}
	return u.Email, nil
}
