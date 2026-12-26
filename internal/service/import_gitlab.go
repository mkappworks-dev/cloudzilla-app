package service

import (
	"context"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type gitlabSource struct {
	*sourceClient
	project string
	webURL  *url.URL
	id      int64
	// fullPath is the project's path today, which the clone URL of a moved project doesn't have.
	fullPath string
	// public holds what was asked so far: whether anyone gets this list of packages.
	public map[string]bool
}

func (g *gitlabSource) projectID(ctx context.Context) (int64, error) {
	if g.id != 0 {
		return g.id, nil
	}
	var project struct {
		ID   int64  `json:"id"`
		Path string `json:"path_with_namespace"`
	}
	if _, err := g.get(ctx, g.endpoint(g.path(""), nil), &project); err != nil && !sourceRefused(err) {
		return 0, err
	}
	g.id, g.fullPath = project.ID, project.Path
	return g.id, nil
}

func (g *gitlabSource) releaseFile(f importFile, u *url.URL, projectID int64) importFile {
	if strings.Contains(u.Path, "%") || path.Clean(u.Path) != u.Path {
		return f
	}
	rest, ok := strings.CutPrefix(u.Path, "/"+g.project)
	if ok && gitlabUploadRe.MatchString(rest) {
		f.address, f.trusted = g.endpoint(g.path(escapePath(rest)), nil), true
		return f
	}
	api := g.base.Path + "/projects/"
	for _, project := range []string{strconv.FormatInt(projectID, 10), g.project} {
		if rest, ok := strings.CutPrefix(u.Path, api+project); ok && projectID != 0 && strings.HasPrefix(rest, "/packages/generic/") {
			f.address, f.trusted = g.endpoint(g.path(escapePath(rest)), nil), true
		}
	}
	return f
}

func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return strings.Join(parts, "/")
}

type gitlabUser struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	PublicEmail string `json:"public_email"`
}

func (u *gitlabUser) person() sourcePerson {
	if u == nil || u.Username == "" {
		return sourceNobody
	}
	return sourcePerson{id: strconv.FormatInt(u.ID, 10), login: u.Username}
}

func (g *gitlabSource) path(suffix string) string {
	return "/projects/" + url.PathEscape(g.project) + suffix
}

func (g *gitlabSource) page(cursor, suffix string, query url.Values) string {
	if cursor != "" {
		return cursor
	}
	if query == nil {
		query = url.Values{}
	}
	query.Set("per_page", "100")
	return g.endpoint(g.path(suffix), query)
}

func (g *gitlabSource) check(ctx context.Context, job model.Import) (sourceInfo, error) {
	var project struct {
		Visibility string   `json:"visibility"`
		About      string   `json:"description"`
		Topics     []string `json:"topics"`
		Code       string   `json:"repository_access_level"`
		Issues     string   `json:"issues_access_level"`
		Pulls      string   `json:"merge_requests_access_level"`
		Wiki       string   `json:"wiki_access_level"`
		Releases   string   `json:"releases_access_level"`
		Packages   string   `json:"package_registry_access_level"`
	}
	if _, err := g.get(ctx, g.endpoint(g.path(""), nil), &project); err != nil {
		return sourceInfo{}, err
	}
	info := sourceInfo{private: project.Visibility != "public" || project.Code == "private" || job.Issues && project.Issues == "private" ||
		job.Pulls && project.Pulls == "private" || job.Wiki && project.Wiki == "private" || job.Releases && (project.Releases == "private" || project.Packages == "private")}
	info.about = sourceAbout(project.About, "", "", project.Topics)
	for _, list := range []string{"/issues", "/merge_requests"} {
		var newest []struct {
			IID int `json:"iid"`
		}
		q := url.Values{"scope": {"all"}, "order_by": {"created_at"}, "sort": {"desc"}, "per_page": {"1"}}
		if _, err := g.get(ctx, g.endpoint(g.path(list), q), &newest); err != nil && !sourceRefused(err) {
			return sourceInfo{}, err
		}
		if len(newest) > 0 {
			info.floor = max(info.floor, newest[0].IID)
		}
	}
	var me gitlabUser
	if _, err := g.get(ctx, g.endpoint("/user", nil), &me); err != nil && !sourceRefused(err) {
		return sourceInfo{}, err
	}
	if me.ID != 0 {
		info.account = strconv.FormatInt(me.ID, 10)
	}
	return info, nil
}

func (g *gitlabSource) labels(ctx context.Context, cursor string) ([]importLabel, string, error) {
	var raw []struct{ Name, Color, Description string }
	next, err := g.get(ctx, g.page(cursor, "/labels", url.Values{"include_ancestor_groups": {"true"}}), &raw)
	out := make([]importLabel, len(raw))
	for i, l := range raw {
		out[i] = importLabel{name: l.Name, color: strings.TrimPrefix(l.Color, "#"), description: l.Description}
	}
	return out, next, err
}

type gitlabMilestone struct {
	ID          int64     `json:"id"`
	IID         int       `json:"iid"`
	GroupID     int64     `json:"group_id"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	State       string    `json:"state"`
	DueDate     string    `json:"due_date"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	WebURL      string    `json:"web_url"`
}

func (g *gitlabSource) milestones(ctx context.Context) ([]sourceMilestone, error) {
	raw, err := allPages(g.sourceClient, func(cursor string) (out []gitlabMilestone, next string, err error) {
		next, err = g.get(ctx, g.page(cursor, "/milestones", url.Values{"include_ancestors": {"true"}}), &out)
		return out, next, err
	})
	out := make([]sourceMilestone, len(raw))
	for i, m := range raw {
		ms := sourceMilestone{
			key: strconv.FormatInt(m.ID, 10), number: m.IID, title: m.Title, description: m.Description, closed: m.State == "closed",
			created: m.CreatedAt, updated: m.UpdatedAt, url: m.WebURL,
		}
		if m.GroupID != 0 {
			ms.number = 0
		}
		if ms.closed {
			ms.closedAt = &raw[i].UpdatedAt
		}
		if due, err := time.Parse(time.DateOnly, m.DueDate); err == nil {
			ms.due = &due
		}
		out[i] = ms
	}
	return out, err
}

type gitlabIssue struct {
	IID          int         `json:"iid"`
	Title        string      `json:"title"`
	Description  string      `json:"description"`
	State        string      `json:"state"`
	Author       *gitlabUser `json:"author"`
	ClosedBy     *gitlabUser `json:"closed_by"`
	Labels       []string    `json:"labels"`
	Confidential bool        `json:"confidential"`
	Locked       bool        `json:"discussion_locked"`
	CreatedAt    time.Time   `json:"created_at"`
	UpdatedAt    time.Time   `json:"updated_at"`
	ClosedAt     *time.Time  `json:"closed_at"`
	WebURL       string      `json:"web_url"`
	Milestone    *struct {
		ID int64 `json:"id"`
	} `json:"milestone"`
}

func (i gitlabIssue) issue() sourceIssue {
	out := sourceIssue{
		number: i.IID, title: i.Title, body: i.Description, author: i.Author.person(), closed: i.State == "closed",
		created: i.CreatedAt, updated: i.UpdatedAt, closedAt: i.ClosedAt, closedBy: i.ClosedBy.person(), labels: i.Labels,
		locked: i.Locked, private: i.Confidential, url: i.WebURL,
	}
	if i.Milestone != nil {
		out.milestone = strconv.FormatInt(i.Milestone.ID, 10)
	}
	return out
}

func gitlabOldestFirst() url.Values {
	return url.Values{"scope": {"all"}, "order_by": {"created_at"}, "sort": {"asc"}}
}

func (g *gitlabSource) issues(ctx context.Context, cursor string) ([]sourceIssue, string, error) {
	var raw []gitlabIssue
	next, err := g.get(ctx, g.page(cursor, "/issues", gitlabOldestFirst()), &raw)
	out := make([]sourceIssue, len(raw))
	for i := range raw {
		out[i] = raw[i].issue()
	}
	return out, next, err
}

func (g *gitlabSource) pinned(context.Context) ([]int, error) { return nil, nil }

type gitlabNote struct {
	ID         int64       `json:"id"`
	Type       string      `json:"type"`
	Body       string      `json:"body"`
	Author     *gitlabUser `json:"author"`
	CreatedAt  time.Time   `json:"created_at"`
	UpdatedAt  time.Time   `json:"updated_at"`
	System     bool        `json:"system"`
	Internal   bool        `json:"internal"`
	Confiden   bool        `json:"confidential"`
	Resolvable bool        `json:"resolvable"`
	Resolved   bool        `json:"resolved"`
	ResolvedBy *gitlabUser `json:"resolved_by"`
	ResolvedAt *time.Time  `json:"resolved_at"`
	Position   *struct {
		HeadSHA   string `json:"head_sha"`
		BaseSHA   string `json:"base_sha"`
		OldPath   string `json:"old_path"`
		NewPath   string `json:"new_path"`
		OldLine   int    `json:"old_line"`
		NewLine   int    `json:"new_line"`
		LineRange *struct {
			Start struct {
				OldLine int `json:"old_line"`
				NewLine int `json:"new_line"`
			} `json:"start"`
		} `json:"line_range"`
	} `json:"position"`
}

func (g *gitlabSource) note(n gitlabNote, kind string, number int) sourceComment {
	return sourceComment{
		key: strconv.FormatInt(n.ID, 10), number: number, onPull: kind == "merge_requests", internal: n.Internal || n.Confiden,
		author: n.Author.person(), body: n.Body, created: n.CreatedAt, updated: n.UpdatedAt,
		url: g.webURL.JoinPath("-", kind, strconv.Itoa(number)).String() + "#note_" + strconv.FormatInt(n.ID, 10),
	}
}

func (g *gitlabSource) issueComments(ctx context.Context, number int) ([]sourceComment, error) {
	notes, err := allPages(g.sourceClient, func(cursor string) (out []gitlabNote, next string, err error) {
		next, err = g.get(ctx, g.page(cursor, "/issues/"+strconv.Itoa(number)+"/notes", url.Values{"order_by": {"created_at"}, "sort": {"asc"}}), &out)
		return out, next, err
	})
	var out []sourceComment
	for _, n := range notes {
		if !n.System {
			out = append(out, g.note(n, "issues", number))
		}
	}
	return out, err
}

type gitlabMergeRequest struct {
	gitlabIssue
	Draft           bool        `json:"draft"`
	MergedAt        *time.Time  `json:"merged_at"`
	MergeUser       *gitlabUser `json:"merge_user"`
	MergedBy        *gitlabUser `json:"merged_by"`
	MergeCommit     string      `json:"merge_commit_sha"`
	SquashCommit    string      `json:"squash_commit_sha"`
	SHA             string      `json:"sha"`
	SourceBranch    string      `json:"source_branch"`
	TargetBranch    string      `json:"target_branch"`
	SourceProjectID int64       `json:"source_project_id"`
	TargetProjectID int64       `json:"target_project_id"`
	DiffRefs        *struct {
		BaseSHA string `json:"base_sha"`
	} `json:"diff_refs"`
}

func (g *gitlabSource) pulls(ctx context.Context, cursor string) ([]sourcePull, string, error) {
	var raw []gitlabMergeRequest
	next, err := g.get(ctx, g.page(cursor, "/merge_requests", gitlabOldestFirst()), &raw)
	out := make([]sourcePull, len(raw))
	for i, m := range raw {
		p := sourcePull{
			sourceIssue: m.issue(), draft: m.Draft, merged: m.State == "merged", mergedAt: m.MergedAt, mergeCommit: m.MergeCommit,
			head: m.SourceBranch, base: m.TargetBranch, headSHA: m.SHA, fromFork: m.SourceProjectID != m.TargetProjectID,
		}
		if p.mergeCommit == "" {
			p.mergeCommit = m.SquashCommit
		}
		p.closed = m.State == "closed" || p.merged
		if p.mergedBy = m.MergeUser.person(); m.MergeUser == nil {
			p.mergedBy = m.MergedBy.person()
		}
		if p.closedAt == nil && p.closed {
			p.closedAt = &raw[i].UpdatedAt
		}
		out[i] = p
	}
	return out, next, err
}

func (g *gitlabSource) pullDetails(ctx context.Context, p *sourcePull) error {
	if !p.merged {
		return nil
	}
	var full gitlabMergeRequest
	if _, err := g.get(ctx, g.endpoint(g.path("/merge_requests/"+strconv.Itoa(p.number)), nil), &full); err != nil {
		return err
	}
	if full.DiffRefs != nil {
		p.baseSHA = full.DiffRefs.BaseSHA
	}
	return nil
}

func (g *gitlabSource) pullTalk(ctx context.Context, number int) (sourceTalk, error) {
	base := "/merge_requests/" + strconv.Itoa(number)
	var talk sourceTalk
	var approvals struct {
		ApprovedBy []struct {
			User       *gitlabUser `json:"user"`
			ApprovedAt time.Time   `json:"approved_at"`
		} `json:"approved_by"`
	}
	if _, err := g.get(ctx, g.endpoint(g.path(base+"/approvals"), nil), &approvals); err != nil && !sourceRefused(err) {
		return talk, err
	}
	for _, a := range approvals.ApprovedBy {
		p := a.User.person()
		talk.reviews = append(talk.reviews, sourceReview{
			key: strconv.Itoa(number) + ":" + p.id, author: p, state: model.PRReviewApproved, submitted: a.ApprovedAt,
			url: g.webURL.JoinPath("-", "merge_requests", strconv.Itoa(number)).String(),
		})
	}
	type discussion struct {
		ID    string       `json:"id"`
		Notes []gitlabNote `json:"notes"`
	}
	discussions, err := allPages(g.sourceClient, func(cursor string) (out []discussion, next string, err error) {
		next, err = g.get(ctx, g.page(cursor, base+"/discussions", nil), &out)
		return out, next, err
	})
	if err != nil {
		return talk, err
	}
	for _, d := range discussions {
		var thread *sourceThread
		for i, n := range d.Notes {
			if n.System {
				continue
			}
			c := g.note(n, "merge_requests", number)
			if i == 0 && n.Position != nil && !c.internal {
				t := gitlabThread(d.ID, n)
				thread = &t
			}
			if thread == nil {
				talk.comments = append(talk.comments, c)
				continue
			}
			thread.comments = append(thread.comments, sourceLineComment{sourceComment: c})
		}
		if thread != nil {
			talk.threads = append(talk.threads, *thread)
		}
	}
	return talk, nil
}

func gitlabThread(id string, n gitlabNote) sourceThread {
	p := n.Position
	t := sourceThread{key: id, path: p.NewPath, side: "right", line: p.NewLine, commit: p.HeadSHA, resolved: n.Resolved, resolvedBy: n.ResolvedBy.person()}
	if n.ResolvedAt != nil {
		t.resolvedAt = *n.ResolvedAt
	}
	if p.NewLine == 0 && p.OldLine == 0 {
		t.line = importFileLine
		return t
	}
	left := p.NewLine == 0
	if left {
		t.oldPath, t.side, t.line, t.commit = p.OldPath, "left", p.OldLine, p.BaseSHA
	}
	if r := p.LineRange; r != nil {
		start := r.Start.NewLine
		if left {
			start = r.Start.OldLine
		}
		if start > 0 && start < t.line {
			t.startLine = start
		}
	}
	return t
}

func (g *gitlabSource) releases(ctx context.Context, cursor string) ([]sourceRelease, string, error) {
	var raw []struct {
		TagName     string      `json:"tag_name"`
		Name        string      `json:"name"`
		Description string      `json:"description"`
		CreatedAt   time.Time   `json:"created_at"`
		ReleasedAt  *time.Time  `json:"released_at"`
		Author      *gitlabUser `json:"author"`
		Assets      struct {
			Links []struct {
				ID   int64  `json:"id"`
				Name string `json:"name"`
				URL  string `json:"url"`
			} `json:"links"`
		} `json:"assets"`
	}
	next, err := g.get(ctx, g.page(cursor, "/releases", url.Values{"sort": {"asc"}}), &raw)
	if err != nil {
		return nil, "", err
	}
	id, err := g.projectID(ctx)
	if err != nil {
		return nil, "", err
	}
	out := make([]sourceRelease, len(raw))
	for i, r := range raw {
		out[i] = sourceRelease{
			key: r.TagName, tag: r.TagName, name: r.Name, body: r.Description, created: r.CreatedAt, published: r.ReleasedAt,
			author: r.Author.person(), url: g.webURL.JoinPath("-", "releases", r.TagName).String(),
		}
		for _, l := range r.Assets.Links {
			f := importFile{key: strconv.FormatInt(l.ID, 10), name: l.Name, address: l.URL}
			if u, err := url.Parse(l.URL); err == nil && sameOrigin(u, g.base) {
				out[i].files = append(out[i].files, g.releaseFile(f, u, id))
			} else {
				out[i].externalLinks = append(out[i].externalLinks, f)
			}
		}
	}
	return out, next, nil
}

func (g *gitlabSource) publicEmail(ctx context.Context, p sourcePerson) (string, error) {
	var u gitlabUser
	_, err := g.get(ctx, g.endpoint("/users/"+p.id, nil), &u)
	return u.PublicEmail, err
}
