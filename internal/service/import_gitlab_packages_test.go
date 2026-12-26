package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const glImages = glRepo + "/registry/repositories"

// gitlabImageProject signs in at the project's own origin and has its registry on another one.
func gitlabImageProject(t *testing.T) (*testutil.FakeSource, *fakeRegistry) {
	t.Helper()
	src := fakeProject(t, model.ImportProviderGitLab, false)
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
	return src, reg
}

func TestImport_ImagesFromGitLab(t *testing.T) {
	f := newImportFixtureOn(t, testutil.OpenFreshTestDB(t), localImports)
	src, reg := gitlabImageProject(t)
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
			src, _ := gitlabImageProject(t)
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
			src, _ := gitlabImageProject(t)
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
	src, reg := gitlabImageProject(t)
	reg.registry.Close()
	repo := f.importAll(t, src, model.ImportProviderGitLab, onlyPackages)
	wantRows(t, "problems", problemRows(t, f, repo), "package | octo/rocket | The source's registry couldn't be reached.",
		"package | octo/rocket/worker | The source's registry couldn't be reached.")
	wantRows(t, "packages", rows(t, f.db, `SELECT COUNT(*) FROM packages p JOIN users u ON u.id = p.owner_user_id WHERE u.id = $1`, f.userID), "0")
}
