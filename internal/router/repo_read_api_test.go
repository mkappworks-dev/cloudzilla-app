package router_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

var readAPIAuthor = service.GitAuthor{Name: "Ada", Email: "ada@example.test"}

// repoAPI is path without the format verbs, for suffixes that hold a literal %.
func (e metaEnv) repoAPI(suffix string) string { return e.path("%s", suffix) }

func (e metaEnv) get(t *testing.T, target, token string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rr := httptest.NewRecorder()
	e.h.ServeHTTP(rr, req)
	return rr
}

func decodeBody[T any](t *testing.T, rr *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rr.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %s: %v", rr.Body.String(), err)
	}
	return v
}

func (e metaEnv) defaultBranch(t *testing.T) string {
	t.Helper()
	repo, err := e.svc.Repo.Get(context.Background(), e.owner.name, e.repoName)
	if err != nil {
		t.Fatalf("get repo: %v", err)
	}
	return repo.DefaultBranch
}

func (e metaEnv) commit(t *testing.T, branch, path, content, message string) {
	t.Helper()
	if _, err := e.svc.Code.CommitFile(context.Background(), service.FullViewOf(e.owner.name, e.repoName), branch, path, []byte(content), readAPIAuthor, message); err != nil {
		t.Fatalf("commit %s: %v", path, err)
	}
}

func TestRepoReadAPI_BranchesAndTags(t *testing.T) {
	e := newGitMetaEnv(t)
	def := e.defaultBranch(t)
	if err := e.svc.Code.CreateBranch(context.Background(), service.FullViewOf(e.owner.name, e.repoName), "feature/x", def); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Code.CreateTag(context.Background(), service.FullViewOf(e.owner.name, e.repoName), "v1", def); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, e.db, `INSERT INTO branch_protections (repo_id, pattern, require_pull_request) VALUES ($1, $2, true)`, e.repoID, def)

	type branch struct {
		Name      string
		SHA       string
		Default   bool
		Protected bool
	}
	rr := e.get(t, e.repoAPI("/branches"), "")
	wantStatus(t, rr, http.StatusOK)
	got := decodeBody[[]branch](t, rr)
	if len(got) != 2 || got[0].Name != "feature/x" || got[1].Name != def {
		t.Fatalf("branches = %+v", got)
	}
	if len(got[1].SHA) != 40 || got[1].SHA != got[0].SHA {
		t.Errorf("shas = %q, %q; want the same 40-character commit", got[0].SHA, got[1].SHA)
	}
	if !got[1].Default || got[0].Default || !got[1].Protected || got[0].Protected {
		t.Errorf("default/protected flags = %+v", got)
	}
	if rr.Header().Get("X-Total-Count") != "2" {
		t.Errorf("X-Total-Count = %q", rr.Header().Get("X-Total-Count"))
	}

	rr = e.get(t, e.repoAPI("/branches/feature/x"), "")
	wantStatus(t, rr, http.StatusOK)
	if b := decodeBody[branch](t, rr); b.Name != "feature/x" || b.Protected {
		t.Errorf("branch = %+v", b)
	}
	wantStatus(t, e.get(t, e.repoAPI("/branches/nope"), ""), http.StatusNotFound)

	rr = e.get(t, e.repoAPI("/tags"), "")
	wantStatus(t, rr, http.StatusOK)
	tags := decodeBody[[]struct{ Name, SHA string }](t, rr)
	if len(tags) != 1 || tags[0].Name != "v1" || tags[0].SHA != got[0].SHA {
		t.Errorf("tags = %+v", tags)
	}
}

func TestRepoReadAPI_Paging(t *testing.T) {
	e := newGitMetaEnv(t)
	def := e.defaultBranch(t)
	for _, b := range []string{"a", "b", "c"} {
		if err := e.svc.Code.CreateBranch(context.Background(), service.FullViewOf(e.owner.name, e.repoName), b, def); err != nil {
			t.Fatal(err)
		}
	}
	rr := e.get(t, e.repoAPI("/branches?per_page=2"), "")
	wantStatus(t, rr, http.StatusOK)
	if n := len(decodeBody[[]struct{ Name string }](t, rr)); n != 2 {
		t.Errorf("first page has %d branches", n)
	}
	link := rr.Header().Get("Link")
	for _, want := range []string{`rel="next"`, `rel="last"`, "page=2", "per_page=2"} {
		if !strings.Contains(link, want) {
			t.Errorf("Link %q lacks %q", link, want)
		}
	}
	if strings.Contains(link, `rel="prev"`) {
		t.Errorf("first page links prev: %q", link)
	}

	rr = e.get(t, e.repoAPI("/branches?per_page=2&page=2"), "")
	if n := len(decodeBody[[]struct{ Name string }](t, rr)); n != 2 {
		t.Errorf("second page has %d branches, want the last 2 of 4", n)
	}
	link = rr.Header().Get("Link")
	if !strings.Contains(link, `rel="prev"`) || strings.Contains(link, `rel="next"`) {
		t.Errorf("last page Link = %q, want prev only", link)
	}

	rr = e.get(t, e.repoAPI("/branches?per_page=1000&page=2"), "")
	wantStatus(t, rr, http.StatusOK)
	if got := rr.Header().Get("Link"); !strings.Contains(got, "per_page=100") {
		t.Errorf("per_page=1000 Link = %q, want it capped to 100", got)
	}
}

func TestRepoReadAPI_Commits(t *testing.T) {
	e := newGitMetaEnv(t)
	def := e.defaultBranch(t)
	e.commit(t, def, "docs/a.txt", "a\n", "Add a")
	e.commit(t, def, "b.txt", "b\n", "Add b\n\nlonger body")

	type commit struct {
		SHA, Message string
		Author       struct{ Name, Email string }
		Committer    struct{ Name string }
		Parents      []string
	}
	rr := e.get(t, e.repoAPI("/commits"), "")
	wantStatus(t, rr, http.StatusOK)
	list := decodeBody[[]commit](t, rr)
	if len(list) != 3 || !strings.HasPrefix(list[0].Message, "Add b") || list[0].Author.Name != "Ada" || len(list[0].Parents) != 1 || len(list[0].SHA) != 40 {
		t.Fatalf("commits = %+v", list)
	}
	if rr.Header().Get("Link") != "" {
		t.Errorf("one page of commits has Link %q", rr.Header().Get("Link"))
	}

	rr = e.get(t, e.repoAPI("/commits?per_page=2"), "")
	if n := len(decodeBody[[]commit](t, rr)); n != 2 || !strings.Contains(rr.Header().Get("Link"), `rel="next"`) {
		t.Errorf("per_page=2 gave %d commits, Link %q", n, rr.Header().Get("Link"))
	}
	rr = e.get(t, e.repoAPI("/commits?per_page=2&page=2"), "")
	if n := len(decodeBody[[]commit](t, rr)); n != 1 || strings.Contains(rr.Header().Get("Link"), `rel="next"`) {
		t.Errorf("page 2 gave %d commits, Link %q", n, rr.Header().Get("Link"))
	}
	rr = e.get(t, e.repoAPI("/commits?path=docs"), "")
	if got := decodeBody[[]commit](t, rr); len(got) != 1 || got[0].Message != "Add a" {
		t.Errorf("path=docs = %+v", got)
	}

	rr = e.get(t, e.repoAPI("/commits/"+list[0].SHA), "")
	wantStatus(t, rr, http.StatusOK)
	detail := decodeBody[struct {
		SHA       string
		Additions int
		Files     []struct {
			Filename, Status string
			Additions        int
		}
	}](t, rr)
	if detail.SHA != list[0].SHA || detail.Additions != 1 || len(detail.Files) != 1 || detail.Files[0].Filename != "b.txt" || detail.Files[0].Status != "added" {
		t.Errorf("commit detail = %+v", detail)
	}
	wantStatus(t, e.get(t, e.repoAPI("/commits/"+strings.Repeat("a", 40)), ""), http.StatusNotFound)
	wantStatus(t, e.get(t, e.repoAPI("/commits?sha=nope"), ""), http.StatusNotFound)
}

func TestRepoReadAPI_Contents(t *testing.T) {
	e := newGitMetaEnv(t)
	def := e.defaultBranch(t)
	e.commit(t, def, "docs/a.txt", "hello\n", "Add a")
	e.commit(t, def, "lib/b.bin", "b", "Add b")

	rr := e.get(t, e.repoAPI("/contents/docs/a.txt"), "")
	wantStatus(t, rr, http.StatusOK)
	file := decodeBody[struct {
		Type, Name, Path, SHA, Encoding, Content string
		Size                                     int
	}](t, rr)
	raw, err := base64.StdEncoding.DecodeString(file.Content)
	if err != nil || string(raw) != "hello\n" || file.Type != "file" || file.Size != 6 || file.Encoding != "base64" || file.Name != "a.txt" || len(file.SHA) != 40 {
		t.Errorf("file = %+v (%v)", file, err)
	}

	for _, target := range []string{"/contents", "/contents/"} {
		rr = e.get(t, e.repoAPI(target), "")
		wantStatus(t, rr, http.StatusOK)
		dir := decodeBody[struct {
			Type    string
			Entries []struct {
				Type, Name, Path string
				Size             int
			}
		}](t, rr)
		if dir.Type != "dir" || len(dir.Entries) != 3 || dir.Entries[0].Name != "docs" || dir.Entries[0].Type != "dir" || dir.Entries[2].Name != "README.md" || dir.Entries[2].Size == 0 {
			t.Errorf("root %s = %+v", target, dir)
		}
	}
	rr = e.get(t, e.repoAPI("/contents/docs"), "")
	if dir := decodeBody[struct{ Entries []struct{ Path string } }](t, rr); len(dir.Entries) != 1 || dir.Entries[0].Path != "docs/a.txt" {
		t.Errorf("docs = %s", rr.Body.String())
	}

	wantStatus(t, e.get(t, e.repoAPI("/contents/docs/missing.txt"), ""), http.StatusNotFound)
	wantStatus(t, e.get(t, e.repoAPI("/contents/docs/a.txt?ref=nope"), ""), http.StatusNotFound)
	wantStatus(t, e.get(t, e.repoAPI("/contents/docs/a.txt?ref="+def), ""), http.StatusOK)
	wantStatus(t, e.get(t, e.repoAPI("/contents/docs/../README.md"), ""), http.StatusNotFound)
}

func TestRepoReadAPI_ContentsOmitsAFileOverTheInlineCap(t *testing.T) {
	e := newGitMetaEnv(t)
	def := e.defaultBranch(t)
	const cap = 1 << 20
	e.commit(t, def, "data/at cap.bin", strings.Repeat("x", cap), "At the cap")
	e.commit(t, def, "data/over.bin", strings.Repeat("x", cap+1), "Over the cap")

	type contents struct {
		Type, Name, Path, SHA, Encoding, Content string
		Size                                     int
		DownloadURL                              string `json:"download_url"`
	}
	rr := e.get(t, e.repoAPI("/contents/data/at%20cap.bin"), "")
	wantStatus(t, rr, http.StatusOK)
	if f := decodeBody[contents](t, rr); f.Encoding != "base64" || len(f.Content) == 0 || f.DownloadURL != "" {
		t.Errorf("file at the cap = %q, %d bytes of content, download_url %q", f.Encoding, len(f.Content), f.DownloadURL)
	}

	rr = e.get(t, e.repoAPI("/contents/data/over.bin"), "")
	wantStatus(t, rr, http.StatusOK)
	f := decodeBody[contents](t, rr)
	wantURL := "/" + e.owner.name + "/" + e.repoName + "/raw/" + def + "/data/over.bin"
	if f.Type != "file" || f.Name != "over.bin" || f.Path != "data/over.bin" || len(f.SHA) != 40 || f.Size != cap+1 {
		t.Errorf("metadata = %+v", f)
	}
	if f.Encoding != "none" || f.Content != "" || !strings.HasSuffix(f.DownloadURL, wantURL) {
		t.Errorf("encoding %q, content %d bytes, download_url %q; want none, empty, ...%s", f.Encoding, len(f.Content), f.DownloadURL, wantURL)
	}
}

func TestRepoReadAPI_Compare(t *testing.T) {
	e := newGitMetaEnv(t)
	def := e.defaultBranch(t)
	if err := e.svc.Code.CreateBranch(context.Background(), service.FullViewOf(e.owner.name, e.repoName), "topic", def); err != nil {
		t.Fatal(err)
	}
	e.commit(t, "topic", "new.txt", "one\ntwo\n", "Topic work")
	e.commit(t, def, "main.txt", "m\n", "Main work")

	type cmp struct {
		Status       string
		AheadBy      int `json:"ahead_by"`
		BehindBy     int `json:"behind_by"`
		TotalCommits int `json:"total_commits"`
		Additions    int
		TotalFiles   int    `json:"total_files"`
		MergeBaseSHA string `json:"merge_base_sha"`
		Commits      []struct{ Message string }
		Files        []struct{ Filename, Status string }
	}
	rr := e.get(t, e.repoAPI("/compare/"+def+"...topic"), "")
	wantStatus(t, rr, http.StatusOK)
	got := decodeBody[cmp](t, rr)
	if got.Status != "diverged" || got.AheadBy != 1 || got.BehindBy != 1 || got.TotalCommits != 1 || len(got.Commits) != 1 || got.Commits[0].Message != "Topic work" ||
		got.TotalFiles != 1 || got.Additions != 2 || len(got.Files) != 1 || got.Files[0].Filename != "new.txt" || len(got.MergeBaseSHA) != 40 {
		t.Errorf("compare = %+v", got)
	}
	if got := decodeBody[cmp](t, e.get(t, e.repoAPI("/compare/"+def+"..."+def), "")); got.Status != "identical" {
		t.Errorf("same ref status = %q", got.Status)
	}

	wantStatus(t, e.get(t, e.repoAPI("/compare/topic"), ""), http.StatusBadRequest)
	wantStatus(t, e.get(t, e.repoAPI("/compare/...topic"), ""), http.StatusBadRequest)
	wantStatus(t, e.get(t, e.repoAPI("/compare/"+def+"...nope"), ""), http.StatusNotFound)
}

func TestRepoReadAPI_EmptyRepo(t *testing.T) {
	e := newGitMetaEnv(t)
	if _, err := e.svc.Repo.Create(context.Background(), e.owner.id, e.owner.name, "empty", "", false, service.RepoInitOptions{}); err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/repos/" + e.owner.name + "/empty"

	for _, target := range []string{"/commits", "/commits/" + strings.Repeat("a", 40), "/contents", "/contents/x.txt", "/compare/main...topic"} {
		rr := e.get(t, base+target, "")
		if rr.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d %s, want 404", target, rr.Code, rr.Body.String())
		}
	}
	for _, target := range []string{"/branches", "/tags"} {
		rr := e.get(t, base+target, "")
		wantStatus(t, rr, http.StatusOK)
		if strings.TrimSpace(rr.Body.String()) != "[]" {
			t.Errorf("GET %s = %s, want []", target, rr.Body.String())
		}
	}
}

func TestRepoReadAPI_PrivateRepoLooksMissing(t *testing.T) {
	e := newGitMetaEnv(t)
	def := e.defaultBranch(t)
	e.makePrivate(t)
	sha := strings.Repeat("a", 40)
	targets := []string{"/branches", "/branches/" + def, "/tags", "/commits", "/commits/" + sha, "/contents", "/contents/README.md", "/compare/" + def + "..." + def}

	missing := e.get(t, "/api/v1/repos/"+e.owner.name+"/nope/branches", e.outsider.token)
	for _, target := range targets {
		for who, token := range map[string]string{"outsider": e.outsider.token, "anonymous": ""} {
			rr := e.get(t, e.repoAPI(target), token)
			if rr.Code != http.StatusNotFound || rr.Body.String() != missing.Body.String() {
				t.Errorf("%s GET %s = %d %s, want the missing-repo 404", who, target, rr.Code, rr.Body.String())
			}
		}
		if rr := e.get(t, e.repoAPI(target), e.owner.token); rr.Code == http.StatusNotFound && strings.Contains(rr.Body.String(), "repo not found") {
			t.Errorf("owner GET %s = %d %s", target, rr.Code, rr.Body.String())
		}
	}
}

func TestRepoReadAPI_TokenScopes(t *testing.T) {
	e := newGitMetaEnv(t)
	def := e.defaultBranch(t)
	targets := []string{"/branches", "/branches/" + def, "/tags", "/commits", "/contents", "/contents/README.md", "/compare/" + def + "..." + def}

	for _, tc := range []struct {
		scope string
		want  int
	}{
		{model.ScopeRepoRead, http.StatusOK},
		{model.ScopeIssuesWrite, http.StatusOK},
		{model.ScopePackagesRead, http.StatusForbidden},
	} {
		tok := mintPAT(t, e.svc, e.owner.id, tc.scope)
		for _, target := range targets {
			rr := e.get(t, e.repoAPI(target), tok)
			if rr.Code != tc.want {
				t.Errorf("%s GET %s = %d %s, want %d", tc.scope, target, rr.Code, rr.Body.String(), tc.want)
			}
			if tc.want == http.StatusForbidden && !strings.Contains(rr.Header().Get("WWW-Authenticate"), "insufficient_scope") {
				t.Errorf("%s GET %s lacks the insufficient_scope challenge", tc.scope, target)
			}
		}
	}
}

func TestIssuePullLists_StatePagingAndErrors(t *testing.T) {
	e := newGitMetaEnv(t)
	for i := range 3 {
		e.seedIssue(t, "open "+strconv.Itoa(i), "open")
		e.seedPull(t, "pull "+strconv.Itoa(i), "open")
	}
	e.seedIssue(t, "closed one", "closed")
	e.seedPull(t, "merged one", "merged")
	e.seedPull(t, "closed one", "closed")

	count := func(target string) (n int, rr *httptest.ResponseRecorder) {
		rr = e.get(t, e.repoAPI(target), "")
		wantStatus(t, rr, http.StatusOK)
		return len(decodeBody[[]struct{ Number int }](t, rr)), rr
	}
	for _, tc := range []struct {
		target string
		want   int
		total  string
	}{
		{"/issues", 4, "4"},
		{"/issues?state=all", 4, "4"},
		{"/issues?state=open", 3, "3"},
		{"/issues?state=closed", 1, "1"},
		{"/issues?per_page=3", 3, "4"},
		{"/issues?per_page=3&page=2", 1, "4"},
		{"/issues?per_page=3&page=9", 0, "4"},
		{"/pulls", 5, "5"},
		{"/pulls?state=open", 3, "3"},
		{"/pulls?state=closed", 1, "1"},
		{"/pulls?state=merged", 1, "1"},
		{"/pulls?per_page=2&page=3", 1, "5"},
	} {
		n, rr := count(tc.target)
		if n != tc.want || rr.Header().Get("X-Total-Count") != tc.total {
			t.Errorf("GET %s = %d items, total %q; want %d, %s", tc.target, n, rr.Header().Get("X-Total-Count"), tc.want, tc.total)
		}
	}
	_, rr := count("/issues?per_page=3")
	if link := rr.Header().Get("Link"); !strings.Contains(link, `rel="next"`) || !strings.Contains(link, "page=2") || !strings.Contains(link, "per_page=3") {
		t.Errorf("first issues page Link = %q", link)
	}
	_, rr = count("/pulls?per_page=2&page=2")
	if link := rr.Header().Get("Link"); !strings.Contains(link, `rel="next"`) || !strings.Contains(link, `rel="prev"`) {
		t.Errorf("middle pulls page Link = %q", link)
	}
	if _, rr = count("/issues?per_page=500&page=2"); !strings.Contains(rr.Header().Get("Link"), "per_page=100") {
		t.Errorf("per_page=500 Link = %q, want it capped to 100", rr.Header().Get("Link"))
	}

	for _, target := range []string{
		"/issues?page=0", "/issues?page=x", "/issues?per_page=0", "/issues?per_page=-1", "/issues?per_page=x", "/issues?state=merged", "/issues?state=bogus",
		"/pulls?page=0", "/pulls?per_page=x", "/pulls?state=bogus",
		"/branches?page=0", "/tags?per_page=x", "/commits?page=x",
	} {
		if rr := e.get(t, e.repoAPI(target), ""); rr.Code != http.StatusBadRequest {
			t.Errorf("GET %s = %d, want 400", target, rr.Code)
		}
	}
	for _, target := range []string{"/issues", "/pulls"} {
		if rr := e.get(t, "/api/v1/repos/"+e.owner.name+"/nope"+target, ""); rr.Code != http.StatusNotFound {
			t.Errorf("GET missing repo %s = %d, want 404", target, rr.Code)
		}
	}
}

func TestCreateRepo_AnswersTheStoredFeatures(t *testing.T) {
	e := newMetaEnv(t)
	rr := e.do(t, metaReq{method: "POST", target: "/api/v1/repos", token: e.owner.token, json: `{"name":"fresh"}`})
	wantStatus(t, rr, http.StatusCreated)
	var got map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"allow_issues", "allow_discussions", "allow_projects", "allow_wiki", "allow_code_navigation"} {
		if got[f] != true {
			t.Errorf("%s = %v, want true", f, got[f])
		}
	}
}
