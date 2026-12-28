package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const glImages = glRepo + "/registry/repositories"

func gitlabImageProject(t *testing.T, src *testutil.FakeSource) *fakeRegistry {
	t.Helper()
	reg := newFakeRegistry(t)
	src.Handle("/jwt/auth", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, _, _ := r.BasicAuth(); user != "oauth2" || r.URL.Query().Get("service") != "container_registry" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		reg.serveSignIn(w, r)
	}))
	host := strings.TrimPrefix(reg.registry.URL, "http://")
	image := func(id int, name string) obj {
		return obj{"id": id, "path": name, "location": host + "/" + name, "created_at": day(1)}
	}
	src.Set(glImages, []obj{image(1, "octo/rocket"), image(2, "octo/rocket/worker")})
	single := func(name, tag string) {
		reg.put(name, tag, mediaTypeOCIManifest, obj{"config": reg.layer(name + tag), "layers": []obj{reg.layer("base")}})
	}
	tags := func(id int, name string, names ...string) {
		var list []obj
		for i, tag := range names {
			single(name, tag)
			list = append(list, obj{"name": tag})
			src.Set(fmt.Sprintf("%s/%d/tags/%s", glImages, id, tag), obj{"name": tag, "created_at": day(i + 2)})
		}
		src.Set(fmt.Sprintf("%s/%d/tags", glImages, id), list)
	}
	tags(1, "octo/rocket", "latest", "v1", "v3", "v2")
	tags(2, "octo/rocket/worker", "nodate")
	src.Set(glImages+"/2/tags/nodate", obj{"name": "nodate", "created_at": nil})
	src.Set(glRepo+"/packages", []obj{{"id": 1, "name": "lib", "package_type": "npm"}, {"id": 2, "name": "lib", "version": "2", "package_type": "npm"}, {"id": 3, "name": "other", "package_type": "pypi"}})
	return reg
}

func TestImport_ImagesFromGitLab(t *testing.T) {
	f := newImportFixtureOn(t, testutil.OpenFreshTestDB(t), localImports)
	src := fakeProject(t, model.ImportProviderGitLab, false)
	reg := gitlabImageProject(t, src)
	repo := f.importAll(t, src, model.ImportProviderGitLab, func(r *ImportRequest) { onlyPackages(r); r.Name = "app" })
	wantRows(t, "problems", problemRows(t, f, repo))
	wantRows(t, "tags in the order they came", rows(t, f.db, `SELECT p.name, t.name, to_char(t.created_at AT TIME ZONE 'UTC', 'MM-DD') FROM packages p JOIN package_tags t ON t.package_id = p.id ORDER BY t.id`),
		"app | latest | 01-02", "app | v3 | 01-04", "app | v2 | 01-05", "app | v1 | 01-03", "app/worker | nodate | 01-01")
	wantRows(t, "left out", rows(t, f.db, `SELECT reason, COUNT(*) FROM import_items WHERE repo_id = $1 AND state = 'left_out' GROUP BY 1 ORDER BY 1`, repo),
		"PyPI packages aren't imported. | 1", "npm packages aren't imported. | 1")
	for _, server := range []string{"registry", "storage"} {
		for _, v := range reg.seen[server] {
			if server == "storage" || !strings.HasPrefix(v, "Bearer registry-token-") {
				t.Errorf("the %s saw %q", server, v)
			}
		}
	}
	if len(reg.seen["registry"]) == 0 || reg.count("sign-in") != 0 {
		t.Errorf("requests %q", reg.requests)
	}
}

// GitLab reads created_at from an image's config, so an index has none and a reproducible build says 1970.
func TestImport_DatesOfGitLabTagsWithoutAUsableDate(t *testing.T) {
	const name = "octo/rocket"
	f := newImportFixtureOn(t, testutil.OpenFreshTestDB(t), localImports)
	src := fakeProject(t, model.ImportProviderGitLab, false)
	reg := gitlabImageProject(t, src)
	src.Set(glImages, []obj{{"id": 1, "path": name, "location": strings.TrimPrefix(reg.registry.URL, "http://") + "/" + name, "created_at": day(1)}})
	config := func(created string) string {
		return fmt.Sprintf(`{"architecture":"amd64","os":"linux","created":%q}`, created)
	}
	single := func(tag, config string) obj {
		return reg.put(name, tag, mediaTypeOCIManifest, obj{"config": reg.layer(config), "layers": []obj{reg.layer("base")}})
	}
	index := func(configs ...string) func(string) {
		return func(tag string) {
			var children []obj
			for _, c := range configs {
				children = append(children, single("", c))
			}
			reg.put(name, tag, mediaTypeOCIIndex, obj{"manifests": children})
		}
	}
	tomorrow := time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)
	var list []obj
	for _, tc := range []struct {
		tag     string
		put     func(string)
		created any
	}{
		{"attested", index(config("2024-01-07T10:00:00.123456789Z"), `{"architecture":"unknown","os":"unknown","config":{}}`), nil},
		{"epoch", index(config("1970-01-01T00:00:00Z"), config("1980-01-01T00:00:01Z"), config("0001-01-01T00:00:00Z")), nil},
		{"future", index(config(tomorrow), config(day(5))), nil},
		{"junk", index(`{"created":"soon"}`, `{"created":7}`, "not json"), nil},
		{"newest", index(config(day(8)), config(day(9)), config("1970-01-01T00:00:00Z")), nil},
		{"single-epoch", func(tag string) { single(tag, config("1970-01-01T00:00:00Z")) }, "1970-01-01T00:00:00.000+00:00"},
		{"single-refused", func(tag string) { single(tag, config(day(6))) }, http.StatusNotFound},
	} {
		tc.put(tc.tag)
		list = append(list, obj{"name": tc.tag})
		if code, refused := tc.created.(int); refused {
			src.Handle(glImages+"/1/tags/"+tc.tag, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }))
			continue
		}
		src.Set(glImages+"/1/tags/"+tc.tag, obj{"name": tc.tag, "created_at": tc.created})
	}
	src.Set(glImages+"/1/tags", list)

	repo := f.importAll(t, src, model.ImportProviderGitLab, onlyPackages)
	wantRows(t, "problems", problemRows(t, f, repo))
	wantRows(t, "dates", rows(t, f.db, `SELECT name, to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD') FROM package_tags ORDER BY 1`),
		"attested | 2024-01-07", "epoch | 2024-01-01", "future | 2024-01-05", "junk | 2024-01-01", "newest | 2024-01-09",
		"single-epoch | 2024-01-01", "single-refused | 2024-01-06")
	pkgs, err := store.NewPackageStore(f.db).ListByRepo(context.Background(), repo)
	if err != nil || len(pkgs) != 1 || pkgs[0].LatestVersion != "newest" {
		t.Errorf("latest: %+v, %v", pkgs, err)
	}
	for digest := range reg.layers {
		if n := reg.count("storage /" + digest); n > 1 {
			t.Errorf("%s was fetched %d times", digest, n)
		}
	}
}

func TestImport_AGitLabRegistryThatOnlyMembersSee(t *testing.T) {
	for name, tc := range map[string]struct {
		anyone func(w http.ResponseWriter)
		want   []string
	}{
		"refused": {func(w http.ResponseWriter) { w.WriteHeader(http.StatusUnauthorized) }, nil},
		"empty":   {func(w http.ResponseWriter) { _, _ = w.Write([]byte("[]")) }, nil},
		"public":  {func(w http.ResponseWriter) { _ = json.NewEncoder(w).Encode([]obj{{"id": 1}}) }, []string{"rocket", "rocket/worker"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newImportFixtureOn(t, testutil.OpenFreshTestDB(t), localImports)
			src := fakeProject(t, model.ImportProviderGitLab, false)
			gitlabImageProject(t, src)
			src.Before(func(w http.ResponseWriter, r *http.Request) bool {
				if r.URL.EscapedPath() != glImages || r.Header.Get("Private-Token") != "" {
					return false
				}
				tc.anyone(w)
				return true
			})
			job := f.finish(t, f.start(t, src, model.ImportProviderGitLab, func(r *ImportRequest) { onlyPackages(r); r.Private = false }).ID)
			wantRows(t, "packages", rows(t, f.db, `SELECT name FROM packages ORDER BY 1`), tc.want...)
			var problems []string
			if tc.want == nil {
				for _, image := range []string{"octo/rocket", "octo/rocket/worker"} {
					problems = append(problems, "package | "+image+" | It is private at the source and this repository is public.")
				}
			}
			wantRows(t, "problems", problemRows(t, f, *job.RepoID), problems...)
		})
	}
}

func TestImport_AGitLabWithoutARegistry(t *testing.T) {
	for name, tc := range map[string]struct {
		code int
		want []string
	}{
		"empty":     {http.StatusOK, nil},
		"forbidden": {http.StatusForbidden, []string{"package | * | GitLab refused to list them. Check what the token may read."}},
		"missing":   {http.StatusNotFound, []string{"package | * | GitLab refused to list them. Check what the token may read."}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newImportFixture(t, localImports)
			src := fakeProject(t, model.ImportProviderGitLab, false)
			gitlabImageProject(t, src)
			src.Handle(glImages, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.code)
				_, _ = w.Write([]byte("[]"))
			}))
			wantRows(t, "problems", problemRows(t, f, f.importAll(t, src, model.ImportProviderGitLab, onlyPackages)), tc.want...)
		})
	}
}

func TestGitLabRegistry_HostAndScheme(t *testing.T) {
	c, _, local := testSourceClient(t, "http://git.example.com", model.ImportProviderGitLab)
	public := withImportGuard(local, &importGuard{})
	for _, tc := range []struct {
		web, location string
		local         bool
		want          string
	}{
		{"https://gitlab.com", "registry.gitlab.com/a/b", false, "https://registry.gitlab.com"},
		{"https://git.example.com", "git.example.com:5050/a/b", true, "https://git.example.com:5050"},
		{"http://git.example.com", "git.example.com:5050/a/b", true, "http://git.example.com:5050"},
		{"http://git.example.com", "git.example.com:5050/a/b", false, "https://git.example.com:5050"},
		{"https://gitlab.com", "user@evil.example.com/a/b", false, ""},
		{"https://gitlab.com", "http://evil.example.com/a", false, ""},
		{"https://gitlab.com", "", false, ""},
	} {
		web, _ := url.Parse(tc.web + "/a/b")
		ctx := public
		if tc.local {
			ctx = local
		}
		access, err := (&gitlabSource{sourceClient: c, project: "a/b", webURL: web}).imageRegistry(ctx, sourceImage{location: tc.location})
		if tc.want == "" {
			if err == nil {
				t.Errorf("%q: %s", tc.location, access.base)
			}
			continue
		}
		if err != nil || access.base.String() != tc.want || access.signIn.String() != tc.web+"/jwt/auth" {
			t.Errorf("%+v: %v %v %v", tc, access.base, access.signIn, err)
		}
	}
}

func TestImport_ARegistryThatIsDownDoesntPauseTheImport(t *testing.T) {
	f := newImportFixture(t, localImports)
	f.imports.sleep = func(ctx context.Context, _ time.Duration) error { return ctx.Err() }
	src := fakeProject(t, model.ImportProviderGitLab, false)
	reg := gitlabImageProject(t, src)
	reg.registry.Close()
	repo := f.importAll(t, src, model.ImportProviderGitLab, onlyPackages)
	wantRows(t, "problems", problemRows(t, f, repo), "package | octo/rocket | The source's registry couldn't be reached.",
		"package | octo/rocket/worker | The source's registry couldn't be reached.")
	wantRows(t, "packages", rows(t, f.db, `SELECT COUNT(*) FROM packages p JOIN users u ON u.id = p.owner_user_id WHERE u.id = $1`, f.userID), "0")
}

const packageFileRows = `SELECT p.name, v.version, f.filename, f.size, f.sha256, f.uploader_id IS NULL AND p.creator_id IS NULL, to_char(p.created_at AT TIME ZONE 'UTC', 'MM-DD'),
		to_char(v.created_at AT TIME ZONE 'UTC', 'MM-DD'), to_char(f.created_at AT TIME ZONE 'UTC', 'MM-DD')
	FROM packages p JOIN package_versions v ON v.package_id = p.id JOIN package_files f ON f.version_id = v.id WHERE p.repo_id = $1 ORDER BY 1, 2, 3`

type fileProject struct {
	*testutil.FakeSource
	storage *httptest.Server
	seen    atomic.Int64
	fetched atomic.Int64
	nextID  int
	all     []obj
}

func gitlabFileProject(t *testing.T, src *testutil.FakeSource) *fileProject {
	t.Helper()
	p := &fileProject{FakeSource: src}
	contents := http.NewServeMux()
	p.storage = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.fetched.Add(1)
		for _, h := range importCredentialHeaders {
			if r.Header.Get(h) != "" {
				p.seen.Add(1)
			}
		}
		contents.ServeHTTP(w, r)
	}))
	t.Cleanup(p.storage.Close)
	contents.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("content of " + r.URL.Path[1:])) })
	p.Set(glImages, []obj{})
	p.Set(glRepo+"/packages", []obj{})
	return p
}

func (p *fileProject) file(name, created string, extra obj) obj {
	p.nextID++
	content := "content of " + name
	p.Handle(glRepo+"/packages/generic/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Private-Token") != "s3cret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		http.Redirect(w, r, p.storage.URL+"/"+url.PathEscape(r.URL.Path[strings.LastIndexByte(r.URL.Path, '/')+1:]), http.StatusFound)
	}))
	return merged(obj{"id": p.nextID, "file_name": name, "size": len(content), "file_sha256": strings.TrimPrefix(sha256Digest([]byte(content)), "sha256:"), "created_at": created}, extra)
}

func (p *fileProject) pack(name, version string, files ...obj) {
	id := len(p.all) + 1
	p.all = append(p.all, obj{"id": id, "name": name, "version": version, "package_type": "generic", "created_at": day(2)})
	p.Set(glRepo+"/packages", p.all)
	p.Set(fmt.Sprintf("%s/packages/%d/package_files", glRepo, id), files)
}

func TestImport_GenericPackagesFromGitLab(t *testing.T) {
	f := newImportFixtureOn(t, testutil.OpenFreshTestDB(t), localImports)
	p := gitlabFileProject(t, fakeProject(t, model.ImportProviderGitLab, false))
	other := testutil.SeedRepo(t, f.db, f.userID, f.user, "other")
	testutil.Exec(t, f.db, `INSERT INTO packages (owner_user_id, repo_id, type, name) VALUES ($1, $2, 'generic', 'taken')`, f.userID, other)
	p.pack("tool", "1.0", p.file("a.bin", day(4), nil), p.file("b.bin", day(3), nil), p.file("a.bin", day(3), obj{"size": 1}), p.file("late.bin", "2999-01-01T10:00:00Z", nil))
	p.pack("tool", "1.0.0+5", p.file("a.bin", day(4), nil))
	p.pack("tool", "2.0", p.file("huge.bin", day(4), obj{"size": 2 << 20}), p.file("old.bin", day(5), obj{"file_sha256": nil}), p.file("wrong.bin", day(4), obj{"file_sha256": strings.Repeat("0", 64)}), p.file("zminus.bin", day(4), obj{"size": -1}))
	p.pack("taken", "1", p.file("a.bin", day(4), nil))
	repo := f.importAll(t, p.FakeSource, model.ImportProviderGitLab, onlyPackages)
	row := func(version, name, date string) string {
		content := "content of " + name
		return fmt.Sprintf("tool | %s | %s | %d | %s | true | 01-02 | 01-02 | %s", version, name, len(content), strings.TrimPrefix(sha256Digest([]byte(content)), "sha256:"), date)
	}
	wantRows(t, "files", rows(t, f.db, packageFileRows, repo), row("1.0", "a.bin", "01-04"), row("1.0", "b.bin", "01-03"), row("2.0", "old.bin", "01-05"))
	wantRows(t, "the rest", rows(t, f.db, itemRows, repo), "package | taken | problem | taken is in use here.",
		"package_file | tool/1.0.0+5/a.bin | problem | Its name or version isn't valid here.", "package_file | tool/1.0/a.bin:3 | left_out | "+importOlderFile,
		"package_file | tool/2.0/huge.bin | problem | It is larger than 1 MiB.", "package_file | tool/2.0/wrong.bin | problem | "+importFileMismatch, "package_file | tool/2.0/zminus.bin | problem | "+importFileMismatch)
	if p.seen.Load() != 0 || p.fetched.Load() == 0 {
		t.Errorf("the storage host saw %d credentials in %d requests", p.seen.Load(), p.fetched.Load())
	}
}

func TestImport_AStoredFileThatWasNotRecordedCounts(t *testing.T) {
	f := newImportFixtureOn(t, testutil.OpenFreshTestDB(t), localImports)
	p := gitlabFileProject(t, fakeProject(t, model.ImportProviderGitLab, false))
	p.pack("tool", "1", p.file("a.bin", day(4), nil), p.file("nosum.bin", day(4), obj{"file_sha256": ""}), p.file("ours.bin", day(4), nil))
	job := f.finish(t, f.start(t, p.FakeSource, model.ImportProviderGitLab, onlyPackages).ID)
	want := rows(t, f.db, packageFileRows, *job.RepoID)
	fetched := p.fetched.Load()
	testutil.Exec(t, f.db, `DELETE FROM import_items WHERE repo_id = $1 AND kind = 'package_file'`, *job.RepoID)
	testutil.Exec(t, f.db, `UPDATE package_files SET sha256 = 'x' WHERE filename = 'ours.bin'`)
	testutil.Exec(t, f.db, `INSERT INTO import_items (repo_id, kind, source_key, state) VALUES ($1, 'issue', '1', 'problem')`, *job.RepoID)
	f.retry(t, job.ID, RetryRequest{AuthToken: "s3cret"})
	testutil.Exec(t, f.db, `DELETE FROM import_items WHERE repo_id = $1 AND kind = 'issue'`, *job.RepoID)
	wantRows(t, "problems", problemRows(t, f, *job.RepoID), "package_file | tool/1/ours.bin | Another file has its name here.")
	if got := rows(t, f.db, packageFileRows, *job.RepoID); len(got) != len(want) || p.fetched.Load() != fetched {
		t.Errorf("%d files, want %d; %d more downloads", len(got), len(want), p.fetched.Load()-fetched)
	}
}
