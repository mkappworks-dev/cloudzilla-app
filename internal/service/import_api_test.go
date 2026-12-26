package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretbox"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type fakeClock struct {
	at     time.Time
	slept  []time.Duration
	waited []time.Time
}

func (c *fakeClock) now() time.Time { return c.at }

func (c *fakeClock) sleep(_ context.Context, d time.Duration) error {
	c.slept, c.at = append(c.slept, d), c.at.Add(d)
	return nil
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func testSourceClient(t *testing.T, address, provider string) (*sourceClient, *fakeClock, context.Context) {
	t.Helper()
	base, err := importAPIBase(address, provider)
	if err != nil {
		t.Fatal(err)
	}
	clock := &fakeClock{at: time.Unix(1_800_000_000, 0)}
	c := &sourceClient{
		http: newSourceHTTPClient(), base: base, provider: provider, token: newImportToken("s3cret"), now: clock.now, sleep: clock.sleep,
		wait: func(_ context.Context, until time.Time) error {
			clock.waited, clock.at = append(clock.waited, until), until
			return nil
		},
	}
	guard := &importGuard{allowLocal: true, maxErrorBytes: importMaxErrorBodyBytes, tokenOrigins: []*url.URL{base}}
	return c, clock, withImportGuard(context.Background(), guard)
}

func hasCredential(h http.Header) bool {
	return h.Get("Authorization") != "" || h.Get("Private-Token") != ""
}

func TestSourceClient_TheTokenStaysWithItsOrigin(t *testing.T) {
	for _, provider := range []string{model.ImportProviderGitHub, model.ImportProviderGitLab} {
		t.Run(provider, func(t *testing.T) {
			var leaked, reached bool
			other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				reached, leaked = true, leaked || hasCredential(r.Header)
				_, _ = io.WriteString(w, `{}`)
			}))
			t.Cleanup(other.Close)
			source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !hasCredential(r.Header) {
					t.Errorf("%s came without the token", r.URL)
				}
				if strings.HasSuffix(r.URL.Path, "/moved") {
					http.Redirect(w, r, other.URL+"/x", http.StatusFound)
					return
				}
				w.Header().Set("Link", `<`+other.URL+`/page2>; rel="next"`)
				_, _ = io.WriteString(w, `{}`)
			}))
			t.Cleanup(source.Close)
			c, _, ctx := testSourceClient(t, source.URL, provider)

			var out struct{}
			if _, err := c.get(ctx, c.endpoint("/moved", nil), &out); err != nil || !reached {
				t.Fatalf("redirected request: %v, reached %v", err, reached)
			}
			if leaked {
				t.Error("the redirect carried the token to another origin")
			}
			reached = false
			var pause *importPause
			if next, err := c.get(ctx, c.endpoint("/list", nil), &out); !errors.As(err, &pause) || next != "" || reached {
				t.Errorf("a next page elsewhere: %q, %v, reached %v; want a pause", next, err, reached)
			}
		})
	}
}

func TestImportGuard_TokenOrigins(t *testing.T) {
	g := &importGuard{tokenOrigins: []*url.URL{mustURL(t, "https://git.example.com")}}
	for address, keeps := range map[string]bool{
		"https://git.example.com/a":      true,
		"https://GIT.example.com:443/a":  true,
		"https://git.example.com:8443/a": false,
		"https://cdn.git.example.com/a":  false,
		"https://example.com/a":          false,
		"http://git.example.com/a":       false,
	} {
		req, err := http.NewRequest(http.MethodGet, address, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer x")
		req.Header.Set("Private-Token", "x")
		if got := hasCredential(g.withoutForeignToken(req).Header); got != keeps {
			t.Errorf("%s keeps the token: %v, want %v", address, got, keeps)
		}
	}
}

type redirectTo struct {
	host, location string
	next           http.RoundTripper
}

func (r redirectTo) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host != r.host {
		return r.next.RoundTrip(req)
	}
	return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {r.location}}, Body: http.NoBody, Request: req}, nil
}

func TestSourceClient_RefusesRedirects(t *testing.T) {
	private := importTestServer(t, "{}")
	for name, tc := range map[string]struct {
		location string
		want     func(error) bool
	}{
		"to a private address": {strings.Replace(private.URL, "http://", "https://", 1), func(err error) bool {
			var blocked *PrivateNetworkError
			return errors.As(err, &blocked)
		}},
		"from https to http": {"http://source.example/", func(err error) bool { return errors.Is(err, errImportDowngrade) }},
		"without end":        {"https://source.example/", func(err error) bool { return errors.Is(err, errImportTooManyRedirects) }},
	} {
		c, _, _ := testSourceClient(t, "https://source.example", model.ImportProviderGitLab)
		tr := c.http.Transport.(importRoundTripper)
		c.http.Transport = importRoundTripper{base: redirectTo{"source.example", tc.location, tr.base}}
		ctx := withImportGuard(context.Background(), &importGuard{})
		if _, err := c.get(ctx, c.endpoint("/x", nil), &struct{}{}); !tc.want(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSourceClient_RateLimits(t *testing.T) {
	const start = 1_800_000_000
	at := func(secs int64) time.Time { return time.Unix(start+secs, 0) }
	for name, tc := range map[string]struct {
		provider string
		code     int
		header   map[string]string
		body     string
		slept    time.Duration
		waited   time.Time
	}{
		"retry-after":         {model.ImportProviderGitHub, 403, map[string]string{"Retry-After": "90"}, "", 0, at(90)},
		"retry-after, short":  {model.ImportProviderGitLab, 429, map[string]string{"Retry-After": "5"}, "", 5 * time.Second, time.Time{}},
		"retry-after, a date": {model.ImportProviderGitLab, 429, map[string]string{"Retry-After": at(600).UTC().Format(http.TimeFormat)}, "", 0, at(600)},
		"github reset":        {model.ImportProviderGitHub, 403, map[string]string{"X-RateLimit-Remaining": "0", "X-RateLimit-Reset": "1800001000"}, "", 0, at(1001)},
		"gitlab reset":        {model.ImportProviderGitLab, 429, map[string]string{"RateLimit-Remaining": "0", "RateLimit-Reset": "1800001000"}, "", 0, at(1001)},
		"github secondary":    {model.ImportProviderGitHub, 403, nil, `{"message":"You have exceeded a secondary rate limit"}`, 0, at(60)},
		"429 without a word":  {model.ImportProviderGitLab, 429, nil, "", 0, at(60)},
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if calls++; calls > 1 {
					_, _ = io.WriteString(w, `{}`)
					return
				}
				for k, v := range tc.header {
					w.Header().Set(k, v)
				}
				w.WriteHeader(tc.code)
				_, _ = io.WriteString(w, tc.body)
			}))
			t.Cleanup(srv.Close)
			c, clock, ctx := testSourceClient(t, srv.URL, tc.provider)
			if _, err := c.get(ctx, c.endpoint("/x", nil), &struct{}{}); err != nil {
				t.Fatal(err)
			}
			var slept []time.Duration
			var waited []time.Time
			if tc.slept > 0 {
				slept = []time.Duration{tc.slept}
			} else {
				waited = []time.Time{tc.waited}
			}
			if !slices.Equal(clock.slept, slept) || !slices.EqualFunc(clock.waited, waited, time.Time.Equal) {
				t.Errorf("slept %v, waited %v; want %v, %v", clock.slept, clock.waited, slept, waited)
			}
		})
	}
}

func TestSourceClient_GivesUpOnEndlessLimits(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.Header().Set("Retry-After", time.Unix(4_000_000_000, 0).UTC().Format(http.TimeFormat))
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	t.Cleanup(srv.Close)
	c, clock, ctx := testSourceClient(t, srv.URL, model.ImportProviderGitHub)
	start := clock.at
	_, err := c.get(ctx, c.endpoint("/x", nil), &struct{}{})
	var pause *importPause
	if !errors.As(err, &pause) || calls != importMaxWaits+1 {
		t.Errorf("%v after %d calls", err, calls)
	}
	if first := clock.waited[0].Sub(start); first != importMaxNamedWait {
		t.Errorf("first wait %v, want it cut to %v", first, importMaxNamedWait)
	}
}

func TestSourceClient_Failures(t *testing.T) {
	for name, tc := range map[string]struct {
		code, calls int
		want        func(error) bool
	}{
		"401": {401, 1, func(err error) bool { var p *importPause; return errors.As(err, &p) && p.token }},
		"404": {404, 1, func(err error) bool { return errors.Is(err, errSourceGone) }},
		"403": {403, 1, sourceRefused},
		"500": {500, importTries, func(err error) bool { var p *importPause; return errors.As(err, &p) && !p.token }},
	} {
		calls := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			w.WriteHeader(tc.code)
		}))
		c, clock, ctx := testSourceClient(t, srv.URL, model.ImportProviderGitHub)
		_, err := c.get(ctx, c.endpoint("/x", nil), &struct{}{})
		srv.Close()
		if !tc.want(err) || calls != tc.calls || !slices.IsSorted(clock.slept) {
			t.Errorf("%s: %v after %d calls, slept %v", name, err, calls, clock.slept)
		}
	}
}

func TestDecodeAnswer_StopsAtTooManyItems(t *testing.T) {
	var out []struct{}
	if err := decodeAnswer([]byte("["+strings.Repeat("{},", importMaxPageItems)+"{}]"), &out); !errors.Is(err, errSourceTooLarge) || out != nil {
		t.Errorf("%v, %d items", err, len(out))
	}
	if err := decodeAnswer([]byte("[{},{}]"), &out); err != nil || len(out) != 2 {
		t.Errorf("%v, %d items", err, len(out))
	}
}

func TestImport_APartForMembersOnlyMakesTheSourcePrivate(t *testing.T) {
	src := fakeProject(t, model.ImportProviderGitLab, false)
	src.Set("/api/v4/projects/octo%2Frocket", map[string]any{"visibility": "public", "issues_access_level": "private", "package_registry_access_level": "private"})
	c, _, ctx := testSourceClient(t, src.URL, model.ImportProviderGitLab)
	g := &gitlabSource{sourceClient: c, project: "octo/rocket"}
	for _, issues := range []bool{true, false} {
		if info, err := g.check(ctx, model.Import{Issues: issues, Pulls: true}); err != nil || info.private != issues {
			t.Errorf("with issues %v: private %v, %v", issues, info.private, err)
		}
	}
	if info, err := g.check(ctx, model.Import{Releases: true}); err != nil || !info.private {
		t.Errorf("with a members' package registry: private %v, %v", info.private, err)
	}
}

func TestSourceClient_StopsAnEndlessAnswer(t *testing.T) {
	sent := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chunk := []byte(strings.Repeat(" ", 1<<20))
		for r.Context().Err() == nil && sent < 256<<20 {
			n, err := w.Write(chunk)
			if sent += n; err != nil {
				return
			}
		}
	}))
	c, _, ctx := testSourceClient(t, srv.URL, model.ImportProviderGitHub)
	_, err := c.get(ctx, c.endpoint("/x", nil), &struct{}{})
	srv.Close()
	if !errors.Is(err, errSourceTooLarge) || sent > 2*importMaxJSONBytes {
		t.Errorf("err %v after %d MiB", err, sent>>20)
	}
}

type importFixture struct {
	db      *sql.DB
	git     config.GitConfig
	cfg     config.ImportConfig
	imports *ImportService
	repos   *RepoService
	store   *store.ImportStore
	userID  int64
	user    string

	attachments *AttachmentService
	registry    *RegistryService
	// ghcr stands in for the registry of github.com.
	ghcr *fakeRegistry
}

func newImportFixture(t *testing.T, cfg config.ImportConfig) *importFixture {
	t.Helper()
	return newImportFixtureOn(t, testutil.OpenTestDB(t), cfg)
}

func newImportFixtureOn(t *testing.T, db *sql.DB, cfg config.ImportConfig) *importFixture {
	t.Helper()
	uid := testutil.SeedUser(t, db, testutil.UniqueSuffix(t))
	f := &importFixture{db: db, git: config.GitConfig{ReposRoot: t.TempDir()}, cfg: cfg, store: store.NewImportStore(db), userID: uid}
	if err := db.QueryRow(`SELECT username FROM users WHERE id = $1`, uid).Scan(&f.user); err != nil {
		t.Fatal(err)
	}
	f.repos = NewRepoService(store.NewRepoStore(db), store.NewUserStore(db), store.NewOrgStore(db), nil, NewCodeService(f.git), f.git)
	f.boot(t)
	return f
}

func (f *importFixture) boot(t *testing.T) {
	t.Helper()
	box, err := secretbox.New([]byte(strings.Repeat("k", 32)))
	if err != nil {
		t.Fatal(err)
	}
	backend, err := storage.NewLocal(filepath.Join(f.git.ReposRoot, ".files"))
	if err != nil {
		t.Fatal(err)
	}
	f.attachments = NewAttachmentService(store.NewAttachmentStore(f.db)).WithBackend(backend)
	imports := NewImportService(f.repos, f.store, f.git, f.cfg).WithSecrets(box).WithRecords(store.NewImportItemStore(f.db), store.NewImportedAuthorStore(f.db), f.attachments)
	imports.WithReleaseAssets(NewReleaseAssetService(store.NewReleaseAssetStore(f.db), config.ReleaseConfig{MaxAssetBytes: 1 << 20, MaxAssets: 10}).WithBackend(backend))
	f.registry = testRegistry(t, f.db, f.repos, backend, config.QuotaConfig{})
	imports.WithRegistry(f.registry)
	if f.ghcr != nil {
		imports.ghcr = func(string) (registryAccess, bool) { return f.ghcr.access(t, ""), true }
	}
	f.imports = imports
	t.Cleanup(func() { f.stop(imports) })
}

func (f *importFixture) stop(imports *ImportService) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	imports.Shutdown(ctx)
}

func (f *importFixture) finish(t *testing.T, id string) ImportJob {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		job, err := f.imports.Get(context.Background(), f.userID, id)
		if err != nil {
			t.Fatal(err)
		}
		if job.Finished() || job.Status == ImportPaused {
			return job
		}
	}
	t.Fatal("the import didn't end")
	return ImportJob{}
}

var localImports = config.ImportConfig{AllowLocalNetworks: true, Timeout: time.Minute, MetadataTimeout: time.Hour}

func fakeProject(t *testing.T, provider string, private bool) *testutil.FakeSource {
	t.Helper()
	src := testutil.NewFakeSource(t, "s3cret")
	src.Handle("/octo/rocket.git/", testutil.GitHTTPHandler(t, testutil.SeedSourceRepo(t).Dir, importTokenUser(provider), "s3cret"))
	if provider == model.ImportProviderGitHub {
		src.Set("/api/v3/repos/octo/rocket", map[string]any{"private": private})
		src.Set("/api/v3/repos/octo/rocket/issues", []any{map[string]any{"number": 3}, map[string]any{"number": 41}})
		src.Set("/api/v3/repos/octo/rocket/pulls", []any{map[string]any{
			"number": 7, "title": "Change", "created_at": day(7), "updated_at": day(7), "head": map[string]any{"ref": "develop"}, "base": map[string]any{"ref": "main"},
		}})
		src.Set("/api/v3/user", map[string]any{"id": 77, "login": "octo-alice"})
	} else {
		visibility := "public"
		if private {
			visibility = "private"
		}
		src.Set("/api/v4/projects/octo%2Frocket", map[string]any{"visibility": visibility})
		src.Set("/api/v4/projects/octo%2Frocket/issues", []any{map[string]any{"iid": 3}, map[string]any{"iid": 5}})
		src.Set("/api/v4/projects/octo%2Frocket/merge_requests", []any{map[string]any{
			"iid": 41, "title": "Change", "created_at": day(9), "updated_at": day(9), "source_branch": "develop", "target_branch": "main",
		}})
		src.Set("/api/v4/user", map[string]any{"id": 77, "username": "octo-alice"})
	}
	quiet(src, provider, 7, 8, 9, 10, 11, 41)
	return src
}

func quiet(src *testutil.FakeSource, provider string, numbers ...int) {
	for _, n := range numbers {
		if provider == model.ImportProviderGitLab {
			src.Set(fmt.Sprintf("%s/merge_requests/%d/discussions", glRepo, n), []obj{})
			continue
		}
		src.Set(fmt.Sprintf("%s/pulls/%d/reviews", ghRepo, n), []obj{})
		src.Set(fmt.Sprintf("%s/pulls/%d/comments", ghRepo, n), []obj{})
	}
}

func TestImport_ChecksTheSourceFirst(t *testing.T) {
	for _, provider := range []string{model.ImportProviderGitHub, model.ImportProviderGitLab} {
		t.Run(provider, func(t *testing.T) {
			f := newImportFixture(t, localImports)
			src := fakeProject(t, provider, true)
			job, err := f.imports.Start(context.Background(), f.userID, f.user, ImportRequest{
				CloneURL: src.URL + "/octo/rocket.git", AuthToken: "s3cret", Name: "rocket", Private: true, Provider: provider, Releases: true,
			})
			if err != nil {
				t.Fatal(err)
			}
			got := f.finish(t, job.ID)
			if got.Status != ImportDone || !got.SourcePrivate || got.NumberFloor != 41 || got.TokenAccount != "77" || got.Deadline == nil {
				t.Errorf("job = %+v", got)
			}
			for _, r := range src.Requests() {
				if strings.HasPrefix(r.Path, "/api/") && r.Header.Get("User-Agent") != "Cloudzilla" {
					t.Errorf("%s: User-Agent %q", r.Path, r.Header.Get("User-Agent"))
				}
				for name, values := range r.Header {
					if strings.Contains(strings.Join(values, " "), f.user) {
						t.Errorf("%s: %s names the user", r.Path, name)
					}
				}
			}
		})
	}
}

func TestImport_ARefusedCheckCreatesNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		token, path, provider, want string
		private                     bool
		status                      ImportStatus
	}{
		"token":              {"wrong", "octo/rocket", "github", "GitHub refused the token.", false, ImportFailed},
		"unknown repository": {"s3cret", "octo/other", "github", "GitHub has no such repository, or the token can't read it.", false, ImportFailed},
		"private to public":  {"s3cret", "octo/rocket", "github", "The source is private and the repository here is set to public. Confirm that to continue.", true, ImportPaused},
	} {
		t.Run(name, func(t *testing.T) {
			f := newImportFixture(t, localImports)
			src := fakeProject(t, tc.provider, tc.private)
			job, err := f.imports.Start(context.Background(), f.userID, f.user, ImportRequest{
				CloneURL: src.URL + "/" + tc.path, AuthToken: tc.token, Name: "rocket", Provider: tc.provider, Issues: true,
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := f.finish(t, job.ID); got.Status != tc.status || got.Error != tc.want || got.HasToken {
				t.Errorf("%s %q, token kept %v", got.Status, got.Error, got.HasToken)
			}
			if _, err := f.repos.Get(context.Background(), f.user, "rocket"); err == nil {
				t.Error("a repository was created")
			}
		})
	}
}

func TestImport_StartChecksTheOptions(t *testing.T) {
	s := &ImportService{}
	for name, tc := range map[string]struct {
		req  ImportRequest
		want error
	}{
		"no token":          {ImportRequest{CloneURL: "https://github.com/o/r", Issues: true}, ErrImportTokenRequired},
		"unknown host":      {ImportRequest{CloneURL: "https://git.example.com/o/r", AuthToken: "t", Pulls: true}, ErrImportProviderUnknown},
		"mirror":            {ImportRequest{CloneURL: "https://github.com/o/r", AuthToken: "t", Wiki: true, Mirror: true}, ErrImportMirrorMetadata},
		"not a repository":  {ImportRequest{CloneURL: "https://github.com/o", AuthToken: "t", Releases: true}, ErrImportSourcePath},
		"http":              {ImportRequest{CloneURL: "http://github.com/o/r", AuthToken: "t", Issues: true}, ErrImportInsecureToken},
		"http, plain clone": {ImportRequest{CloneURL: "http://example.com/r", AuthUsername: "me", AuthToken: "t"}, ErrImportInsecureToken},
	} {
		if _, err := s.Start(context.Background(), 1, "me", tc.req); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
}

func TestImport_ALongWaitFreesTheSlot(t *testing.T) {
	f := newImportFixture(t, config.ImportConfig{AllowLocalNetworks: true, Timeout: 2 * time.Hour, MetadataTimeout: time.Hour})
	src := fakeProject(t, model.ImportProviderGitHub, false)
	limited := false
	src.Before(func(w http.ResponseWriter, r *http.Request) bool {
		if limited || !strings.HasPrefix(r.URL.Path, "/api/") {
			return false
		}
		limited = true
		w.Header().Set("Retry-After", "3600")
		w.WriteHeader(http.StatusTooManyRequests)
		return true
	})
	var during ImportJob
	f.imports.sleep = func(ctx context.Context, d time.Duration) error {
		if len(f.imports.slots) != 0 {
			t.Error("a waiting job holds a slot")
		}
		var jobs int
		f.imports.mu.Lock()
		for id := range f.imports.runs {
			job, err := f.store.Get(ctx, id)
			if err != nil {
				t.Error(err)
				continue
			}
			during, jobs = *job, jobs+1
		}
		f.imports.mu.Unlock()
		if jobs != 1 || d < 59*time.Minute {
			t.Errorf("%d jobs, slept %v", jobs, d)
		}
		return nil
	}
	job, err := f.imports.Start(context.Background(), f.userID, f.user, ImportRequest{
		CloneURL: src.URL + "/octo/rocket", AuthToken: "s3cret", Name: "rocket", Private: true, Provider: "github", Issues: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	src.Handle("/octo/rocket/", testutil.GitHTTPHandler(t, testutil.SeedSourceRepo(t).Dir, "", ""))
	if got := f.finish(t, job.ID); got.Status != ImportDone {
		t.Fatalf("%s: %s", got.Status, got.Error)
	}
	if during.Status != ImportWaiting || during.ResumeAt == nil || !during.HasToken {
		t.Errorf("while waiting: %+v", during)
	}
}

func TestImport_AWaitPastTheDeadlinePauses(t *testing.T) {
	f := newImportFixture(t, localImports)
	src := fakeProject(t, model.ImportProviderGitHub, false)
	src.Before(func(w http.ResponseWriter, _ *http.Request) bool {
		w.Header().Set("Retry-After", "7200")
		w.WriteHeader(http.StatusTooManyRequests)
		return true
	})
	job, err := f.imports.Start(context.Background(), f.userID, f.user, ImportRequest{
		CloneURL: src.URL + "/octo/rocket", AuthToken: "s3cret", Name: "rocket", Private: true, Provider: "github", Issues: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.finish(t, job.ID); got.Status != ImportPaused || got.Error != "GitHub limits requests for longer than this import may take." {
		t.Errorf("%s: %s", got.Status, got.Error)
	}
}

func TestImport_CancelWhileWaiting(t *testing.T) {
	f := newImportFixture(t, config.ImportConfig{AllowLocalNetworks: true, Timeout: 2 * time.Hour})
	src := fakeProject(t, model.ImportProviderGitHub, false)
	src.Before(func(w http.ResponseWriter, _ *http.Request) bool {
		w.Header().Set("Retry-After", "3600")
		w.WriteHeader(http.StatusTooManyRequests)
		return true
	})
	job, err := f.imports.Start(context.Background(), f.userID, f.user, ImportRequest{
		CloneURL: src.URL + "/octo/rocket", AuthToken: "s3cret", Name: "rocket", Private: true, Provider: "github", Issues: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); job.Status != ImportWaiting; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("still %s", job.Status)
		}
		if job, err = f.imports.Get(context.Background(), f.userID, job.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.imports.Cancel(context.Background(), f.userID, job.ID); err != nil {
		t.Fatal(err)
	}
	if got := f.finish(t, job.ID); got.Status != ImportCancelled || got.HasToken {
		t.Errorf("%s, token kept %v", got.Status, got.HasToken)
	}
}
