package router_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const (
	// hiddenMarker is in the hidden commit's message, its file's name and its file's text, and nowhere else.
	hiddenMarker = "zqhiddenzq"
	hiddenBranch = "secret-plan"
	// The same length as hiddenBranch, so a page that measures a name renders alike.
	absentBranch = "absent-plan"
	absentSHA    = "1234567890abcdef1234567890abcdef12345678"
)

type privateRepo struct {
	t                        *testing.T
	h                        http.Handler
	svc                      *service.Services
	db                       *sql.DB
	repo                     *model.Repository
	list                     *model.InviteList
	path                     string
	hidden, visible          string
	owner, invited, stranger *http.Cookie
	invitedID, strangerID    int64
}

// newPrivateRepo is a public repository with a private branch one commit ahead of main. stranger is a writer nobody
// invited.
func newPrivateRepo(t *testing.T) *privateRepo {
	t.Helper()
	h, svc, db := newVerificationRouter(t, config.SMTPConfig{})
	ctx := context.Background()
	user := func(kind string) (int64, string, *http.Cookie) {
		suffix := kind + testutil.UniqueSuffix(t)
		id := testutil.SeedUser(t, db, suffix)
		name := "testuser_" + suffix
		return id, name, &http.Cookie{Name: "cz_token", Value: makeJWT(t, id, name)}
	}
	ownerID, owner, ownerCookie := user("o")
	invitedID, _, invited := user("i")
	strangerID, _, stranger := user("s")

	p := &privateRepo{t: t, h: h, svc: svc, db: db, path: "/" + owner + "/src", owner: ownerCookie, invited: invited, stranger: stranger, invitedID: invitedID, strangerID: strangerID}
	repo, err := svc.Repo.Create(ctx, ownerID, owner, "src", "", false, service.RepoInitOptions{AddREADME: true})
	if err != nil {
		t.Fatal(err)
	}
	p.repo = repo
	for _, id := range []int64{invitedID, strangerID} {
		if err := store.NewRepoStore(db).AddPermission(ctx, repo.ID, id, string(model.RoleWriter)); err != nil {
			t.Fatal(err)
		}
	}
	lists := store.NewInviteListStore(db)
	if p.list, err = lists.Create(ctx, repo.ID, invitedID); err != nil {
		t.Fatal(err)
	}
	if _, err := lists.AddBranch(ctx, repo.ID, hiddenBranch, p.list.ID, &invitedID); err != nil {
		t.Fatal(err)
	}
	author := service.GitAuthor{Name: "Tester", Email: "tester@example.com"}
	upd, err := svc.Code.CommitFileOnNewBranch(ctx, service.FullView(repo), "main", hiddenBranch, hiddenMarker+".txt", []byte(hiddenMarker+"\n"), author, hiddenMarker)
	if err != nil {
		t.Fatal(err)
	}
	p.hidden = upd.New.String()
	p.visible = svc.Code.RefHash(ctx, service.FullView(repo), plumbing.NewBranchReferenceName("main"))
	return p
}

func (p *privateRepo) blob(sha, path string) string {
	p.t.Helper()
	blob, err := p.svc.Code.CommitFileBlob(context.Background(), service.FullView(p.repo), sha, path)
	if err != nil {
		p.t.Fatalf("blob of %s: %v", path, err)
	}
	return blob
}

func (p *privateRepo) get(path string, who *http.Cookie) *httptest.ResponseRecorder {
	p.t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	cookies := []*http.Cookie{{Name: "csrf_token", Value: testCSRF}}
	if who != nil {
		cookies = append(cookies, who)
	}
	return serve(p.h, req, cookies...)
}

var perResponse = regexp.MustCompile(`nonce(-|=")[A-Za-z0-9+/=_-]+`)

// answer is the response with the asked-for name taken out, so that two of them can be compared.
func answer(rr *httptest.ResponseRecorder, asked ...string) string {
	out := rr.Result().Status + "\n" + rr.Header().Get("Content-Type") + "\n" + rr.Header().Get("Location") + "\n" + rr.Body.String()
	for _, a := range asked {
		out = strings.ReplaceAll(out, a, "NAME")
	}
	return perResponse.ReplaceAllString(out, "nonce")
}

func TestPrivateBranch_ReadsAnswerAsIfItDidNotExist(t *testing.T) {
	testutil.Parallel(t)
	p := newPrivateRepo(t)
	api := "/api/v1/repos" + p.path
	file := "/" + hiddenMarker + ".txt"

	// REF is a branch name or a SHA.
	paths := []string{
		p.path + "/tree/REF", p.path + "/blob/REF" + file, p.path + "/blob/REF/README.md", p.path + "/blame/REF" + file,
		p.path + "/raw/REF" + file, p.path + "/raw/REF/README.md", p.path + "/archive/REF.zip",
		p.path + "/commits/REF", p.path + "/commits/REF" + file, p.path + "/compare/main...REF", p.path + "/compare/REF...main",
		p.path + "/new/REF", p.path + "/upload/REF", p.path + "/edit/REF" + file, p.path + "/edit/REF/README.md",
		p.path + "/pulls/new?head=REF", p.path + "/pulls/new?base=REF", p.path + "/pulls/new/compare?base_branch=main&head_branch=REF",
		p.path + "/graphs/contributors?ref=REF",
		"/fragments" + p.path + "/tree/REF/?expand=all",
		api + "/branches/REF", api + "/commits?sha=REF", api + "/contents?ref=REF", api + "/contents" + file + "?ref=REF",
		api + "/compare/main...REF", api + "/compare/REF...main",
	}
	bySHA := []string{
		p.path + "/commit/REF", p.path + "/commit/REF.patch", p.path + "/commit/REF.diff", api + "/commits/REF",
		api + "/commits/REF/status", api + "/statuses/REF",
		"/fragments" + p.path + "/commit/REF/expand?layout=unified&dir=all&from=1&to=1&delta=0&path=README.md&blob=" + p.blob(p.hidden, "README.md"),
	}
	viewers := map[string]*http.Cookie{"signed out": nil, "uninvited writer": p.stranger}

	check := func(path, hidden, absent string, opens bool) {
		t.Helper()
		for who, cookie := range viewers {
			got := answer(p.get(strings.ReplaceAll(path, "REF", hidden), cookie), hidden, hidden[:7])
			want := answer(p.get(strings.ReplaceAll(path, "REF", absent), cookie), absent, absent[:7])
			if got != want {
				t.Errorf("%s, %s as %s: hidden and absent differ:\n%s", path, hidden, who, firstDifference(got, want))
			}
			// The path itself carries the marker, so a page may echo it.
			if body := strings.ReplaceAll(got, hiddenMarker+".txt", ""); strings.Contains(body, hiddenMarker) {
				t.Errorf("%s, %s as %s shows hidden content", path, hidden, who)
			}
		}
		if code := p.get(strings.ReplaceAll(path, "REF", hidden), p.invited).Code; opens && code != http.StatusOK {
			t.Errorf("%s, %s as invited: %d, so the refusals above prove nothing", path, hidden, code)
		}
	}
	for _, path := range paths {
		check(path, hiddenBranch, absentBranch, true)
		check(path, p.hidden, absentSHA, false)
	}
	for _, path := range bySHA {
		check(path, p.hidden, absentSHA, true)
	}
}

func firstDifference(a, b string) string {
	al, bl := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := range min(len(al), len(bl)) {
		if al[i] != bl[i] {
			return "hidden: " + clip(al[i]) + "\nabsent: " + clip(bl[i])
		}
	}
	return "one answer is longer"
}

func clip(s string) string { return s[:min(len(s), 400)] }

func TestPrivateBranch_PagesOfTheRepositoryLeaveItOut(t *testing.T) {
	p := newPrivateRepo(t)
	api := "/api/v1/repos" + p.path
	for _, path := range []string{
		p.path, p.path + "/refs", p.path + "/refs?q=secret", p.path + "/tree/main", p.path + "/commits/main", p.path + "/compare",
		p.path + "/pulls/new", p.path + "/releases/new", p.path + "/actions", p.path + "/pulse", p.path + "/graphs/contributors",
		api + "/branches", api, "/",
	} {
		for who, cookie := range map[string]*http.Cookie{"signed out": nil, "uninvited writer": p.stranger} {
			rr := p.get(path, cookie)
			if body := rr.Body.String(); strings.Contains(body, hiddenBranch) || strings.Contains(body, hiddenMarker) || strings.Contains(body, p.hidden[:7]) {
				t.Errorf("%s as %s mentions the private branch", path, who)
			}
		}
	}
	for _, who := range []*http.Cookie{p.invited, p.owner} {
		if body := p.get(p.path+"/refs", who).Body.String(); !strings.Contains(body, hiddenBranch) {
			t.Error("the Branches page hides the branch from somebody who may see it")
		}
	}
}

func (p *privateRepo) post(path string, form url.Values, who *http.Cookie) *httptest.ResponseRecorder {
	p.t.Helper()
	return postForm(p.h, path, form, who)
}

func TestPrivateBranch_WritesCannotReachItsCommits(t *testing.T) {
	p := newPrivateRepo(t)
	api := "/api/v1/repos" + p.path
	for _, tc := range []struct {
		name, path     string
		hidden, absent string
		form           func(ref string) url.Values
	}{
		{"branch from a hidden commit", api + "/branches", p.hidden, absentSHA, func(ref string) url.Values { return url.Values{"name": {"mine"}, "from": {ref}} }},
		{"branch from a hidden branch", api + "/branches", hiddenBranch, absentBranch, func(ref string) url.Values { return url.Values{"name": {"mine"}, "from": {ref}} }},
		{"tag on a hidden commit", api + "/tags", p.hidden, absentSHA, func(ref string) url.Values { return url.Values{"name": {"mine"}, "from": {ref}} }},
		{"tag on a hidden branch", api + "/tags", hiddenBranch, absentBranch, func(ref string) url.Values { return url.Values{"name": {"mine"}, "from": {ref}} }},
	} {
		got, want := p.post(tc.path, tc.form(tc.hidden), p.stranger), p.post(tc.path, tc.form(tc.absent), p.stranger)
		if got.Code < 400 || answer(got, tc.hidden) != answer(want, tc.absent) {
			t.Errorf("%s: %d %s, want the answer for an absent ref: %d %s", tc.name, got.Code, got.Body, want.Code, want.Body)
		}
	}
	for _, target := range []string{p.hidden, hiddenBranch} {
		req := httptest.NewRequest(http.MethodPost, api+"/releases/", strings.NewReader(`{"tag_name":"v1","target":"`+target+`","name":"v1"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", testCSRF)
		rr := serve(p.h, req, p.stranger, &http.Cookie{Name: "csrf_token", Value: testCSRF})
		if tag := p.svc.Code.RefHash(context.Background(), service.FullView(p.repo), plumbing.NewTagReferenceName("v1")); rr.Code < 400 || tag != "" {
			t.Errorf("release on %s: %d %s, tag %q", target, rr.Code, rr.Body, tag)
		}
	}
	rr := p.post(api+"/branches", url.Values{"name": {hiddenBranch}, "from": {"main"}}, p.stranger)
	if rr.Code < 400 || !strings.Contains(rr.Body.String(), "this name isn't available") {
		t.Errorf("taking a hidden branch's name: %d %s", rr.Code, rr.Body)
	}
	if at := p.svc.Code.RefHash(context.Background(), service.FullView(p.repo), plumbing.NewBranchReferenceName(hiddenBranch)); at != p.hidden {
		t.Errorf("the private branch moved to %s", at)
	}
}
