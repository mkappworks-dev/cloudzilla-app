package service

import (
	"io"
	"maps"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const totalRows = `SELECT key, value FROM imports, jsonb_each_text(totals) WHERE imports.id = $1 ORDER BY key`

func countingGraphQL(t *testing.T, src *testutil.FakeSource, answer *atomic.Value) *atomic.Value {
	t.Helper()
	var asked atomic.Value
	src.Handle("/api/graphql", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "totalCount") {
			_, _ = w.Write([]byte(`{"data":{"repository":{"pinnedIssues":{"nodes":[]}}}}`))
			return
		}
		asked.Store(string(body))
		if strings.HasPrefix(answer.Load().(string), "status ") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(answer.Load().(string)))
	}))
	return &asked
}

func TestImport_TotalsFromGitHub(t *testing.T) {
	f := newImportFixture(t, localImports)
	for name, tc := range map[string]struct {
		answer string
		want   []string
	}{
		"only what was asked": {`{"data":{"repository":{"label":{"totalCount":2},"milestone":{"totalCount":0},"issue":{"totalCount":6},"pull":{"totalCount":9}}}}`,
			[]string{"issue | 6", "label | 2", "milestone | 0"}},
		"partly refused":   {`{"data":{"repository":{"label":null,"issue":{"totalCount":6}}},"errors":[{"type":"FORBIDDEN"}]}`, []string{"issue | 6"}},
		"no sense":         {`{"data":{"repository":{"label":{"totalCount":-1},"issue":{"totalCount":99999999999}}}}`, nil},
		"not a count":      {`{"data":{"repository":{"issue":{"totalCount":"many"}}}}`, nil},
		"limited":          {`{"data":null,"errors":[{"type":"RATE_LIMITED"}]}`, nil},
		"token is refused": {"status 401", nil},
	} {
		t.Run(name, func(t *testing.T) {
			src := githubThings(t)
			var answer atomic.Value
			answer.Store(tc.answer)
			asked := countingGraphQL(t, src, &answer)
			job := f.finish(t, f.start(t, src, model.ImportProviderGitHub, func(r *ImportRequest) { r.Name = "totals-" + testutil.UniqueSuffix(t) }).ID)
			if job.Status != ImportDone {
				t.Fatalf("%s: %s", job.Status, job.Error)
			}
			wantRows(t, "totals", rows(t, f.db, totalRows, job.ID), tc.want...)
			if q, _ := asked.Load().(string); strings.Contains(q, "pullRequests") || strings.Contains(q, "releases") || !strings.Contains(q, "issues{totalCount}") {
				t.Errorf("asked %s", q)
			}
		})
	}
}

func TestImport_TotalsFromGitLab(t *testing.T) {
	f := newImportFixture(t, localImports)
	src := gitlabThings(t)
	var fixed atomic.Bool
	src.Before(func(w http.ResponseWriter, r *http.Request) bool {
		switch {
		case fixed.Load():
			return false
		case strings.HasSuffix(r.URL.Path, "/labels") && r.URL.Query().Get("per_page") == "1":
			_, _ = w.Write([]byte(`[]`))
			return true
		case strings.HasSuffix(r.URL.Path, "/issues/3/notes"):
			w.WriteHeader(http.StatusForbidden)
			return true
		}
		return false
	})
	job := f.finish(t, f.start(t, src, model.ImportProviderGitLab, nil).ID)
	if job.Status != ImportDone {
		t.Fatalf("%s: %s", job.Status, job.Error)
	}
	wantRows(t, "totals without X-Total for labels", rows(t, f.db, totalRows, job.ID), "issue | 2", "milestone | 2")

	fixed.Store(true)
	f.retry(t, job.ID, RetryRequest{AuthToken: "s3cret"})
	wantRows(t, "totals of the retry", rows(t, f.db, totalRows, job.ID), "issue | 2", "label | 2", "milestone | 2")
}

func TestGitLabSource_ImageTagTotal(t *testing.T) {
	for name, tc := range map[string]struct {
		images []obj
		want   importTotals
	}{
		"summed over pages": {[]obj{{"tags_count": 2}, {"tags_count": 0}, {"tags_count": 5}}, importTotals{model.ImportImageTag: 7}},
		"one without":       {[]obj{{"tags_count": 2}, {}}, importTotals{}},
	} {
		t.Run(name, func(t *testing.T) {
			src := testutil.NewFakeSource(t, "s3cret")
			src.Set(glImages, tc.images)
			c, _, ctx := testSourceClient(t, src.URL+"/octo/rocket.git", model.ImportProviderGitLab)
			g, got := &gitlabSource{sourceClient: c, project: "octo/rocket"}, importTotals{}
			if err := g.totals(ctx, model.Import{Packages: true}, got); (err == nil) != (len(tc.want) > 0) {
				t.Errorf("error %v", err)
			}
			if !maps.Equal(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}
