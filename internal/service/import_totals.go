package service

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

const (
	importTotalsTime = 30 * time.Second
	importMaxTotal   = 1_000_000_000
)

type importTotals = map[model.ImportKind]int

var errNoTotal = errors.New("the source names no total")

func (s *ImportService) sourceTotals(ctx context.Context, run *importRun) importTotals {
	out := importTotals{}
	src, err := s.source(run)
	if err != nil {
		return out
	}
	c := src.api()
	c.tries = 1
	c.wait = func(context.Context, time.Time) error { return errNoTotal }
	ctx, cancel := context.WithTimeout(ctx, importTotalsTime)
	defer cancel()
	if err := src.totals(ctx, run.job, out); err != nil {
		slog.Debug("import: totals", "job_id", run.job.ID, "error", err)
	}
	for kind, n := range out {
		if n < 0 || n > importMaxTotal {
			delete(out, kind)
		}
	}
	return out
}

func (g *githubSource) totals(ctx context.Context, job model.Import, out importTotals) error {
	var fields strings.Builder
	var asked []model.ImportKind
	for _, f := range []struct {
		kind   model.ImportKind
		field  string
		wanted bool
	}{
		{model.ImportLabel, "labels", wantsThings(job) || job.Discussions},
		{model.ImportMilestone, "milestones", wantsThings(job)},
		{model.ImportIssue, "issues", job.Issues},
		{model.ImportPull, "pullRequests", job.Pulls},
		{model.ImportDiscussion, "discussions", job.Discussions},
		{model.ImportRelease, "releases", job.Releases},
	} {
		if f.wanted {
			asked = append(asked, f.kind)
			fields.WriteString(string(f.kind) + ":" + f.field + "{totalCount}")
		}
	}
	if len(asked) == 0 {
		return nil
	}
	var data struct {
		Repository map[model.ImportKind]*struct {
			Total *int `json:"totalCount"`
		} `json:"repository"`
	}
	err := g.graphQL(ctx, `query($owner:String!,$repo:String!){repository(owner:$owner,name:$repo){`+fields.String()+`}}`, map[string]any{}, &data)
	if errors.Is(err, errSourceUnreadable) {
		return err
	}
	for _, kind := range asked {
		if list := data.Repository[kind]; list != nil && list.Total != nil {
			out[kind] = *list.Total
		}
	}
	return err
}

func (g *gitlabSource) totals(ctx context.Context, job model.Import, out importTotals) error {
	var failed error
	for _, l := range []struct {
		kind   model.ImportKind
		list   string
		query  url.Values
		wanted bool
	}{
		{model.ImportLabel, "/labels", gitlabAllLabels(), wantsThings(job)},
		{model.ImportMilestone, "/milestones", gitlabAllMilestones(), wantsThings(job)},
		{model.ImportIssue, "/issues", gitlabOldestFirst(), job.Issues},
		{model.ImportPull, "/merge_requests", gitlabOldestFirst(), job.Pulls},
		{model.ImportRelease, "/releases", url.Values{}, job.Releases},
	} {
		if !l.wanted {
			continue
		}
		l.query.Set("per_page", "1")
		n, err := g.total(ctx, g.endpoint(g.path(l.list), l.query))
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		out[l.kind] = n
	}
	if job.Packages {
		n, err := g.tagTotal(ctx)
		if err != nil {
			return errors.Join(failed, err)
		}
		out[model.ImportImageTag] = n
	}
	return failed
}

func (g *gitlabSource) total(ctx context.Context, address string) (int, error) {
	resp, err := g.open(ctx, http.MethodGet, address, "", nil)
	if err != nil {
		return 0, err
	}
	closeResponse(resp)
	n, err := strconv.Atoi(resp.Header.Get("X-Total"))
	if err != nil {
		return 0, errNoTotal
	}
	return n, nil
}

func (g *gitlabSource) tagTotal(ctx context.Context) (int, error) {
	type image struct {
		Tags *int `json:"tags_count"`
	}
	images, err := allPages(g.sourceClient, func(cursor string) (page []image, next string, err error) {
		next, err = g.get(ctx, g.page(cursor, gitlabImages, url.Values{"tags_count": {"true"}}), &page)
		return page, next, err
	})
	if err != nil {
		return 0, err
	}
	n := 0
	for _, img := range images {
		if img.Tags == nil || *img.Tags < 0 || *img.Tags > importMaxTotal {
			return 0, errNoTotal
		}
		n += *img.Tags
	}
	return n, nil
}
