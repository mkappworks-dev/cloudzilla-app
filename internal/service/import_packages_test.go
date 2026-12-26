package service

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const imageRows = `SELECT replace(p.name, r.name, '<name>'), t.name, m.digest, to_char(t.created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD'), p.pending_expires_at IS NULL,
		(SELECT COUNT(*) FROM package_manifests x WHERE x.package_id = p.id), (SELECT string_agg(digest, ',' ORDER BY digest) FROM package_blobs b WHERE b.package_id = p.id)
	FROM packages p JOIN repositories r ON r.id = p.repo_id JOIN package_tags t ON t.package_id = p.id JOIN package_manifests m ON m.id = t.manifest_id
	WHERE p.repo_id = $1 ORDER BY 1, 2`

type imageProject struct {
	*testutil.FakeSource
	ghcr     *fakeRegistry
	packages map[string][]obj
	versions map[string][]obj
	refuse   atomic.Int64
}

func newImageProject(t *testing.T, f *importFixture, src *testutil.FakeSource) *imageProject {
	t.Helper()
	p := &imageProject{FakeSource: src, ghcr: newFakeRegistry(t), packages: map[string][]obj{}, versions: map[string][]obj{}}
	src.Set(ghRepo, obj{"id": 5, "private": false, "owner": obj{"login": "octo", "type": "Organization"}})
	src.Handle("/api/v3/orgs/octo/packages", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer s3cret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if code := p.refuse.Load(); code != 0 {
			w.WriteHeader(int(code))
			return
		}
		list := p.packages[r.URL.Query().Get("package_type")]
		if name, ok := strings.CutPrefix(strings.TrimSuffix(r.URL.EscapedPath(), "/versions"), "/api/v3/orgs/octo/packages/container/"); ok {
			list = p.versions[name]
		}
		pages := connection(list, r.URL.Query().Get("page"), 2)
		if info := pages["pageInfo"].(obj); info["hasNextPage"].(bool) {
			q := r.URL.Query()
			q.Set("page", info["endCursor"].(string))
			w.Header().Set("Link", "<"+src.URL+r.URL.EscapedPath()+"?"+q.Encode()+`>; rel="next"`)
		}
		_ = json.NewEncoder(w).Encode(pages["nodes"])
	}))
	f.ghcr = p.ghcr
	f.boot(t)
	return p
}

func (p *imageProject) pack(kind, name string, repo any, visibility string) {
	pkg := obj{"name": name, "visibility": visibility, "html_url": p.URL + "/octo/rocket/pkgs/" + name}
	if repo != nil {
		pkg["repository"] = obj{"id": repo}
	}
	p.packages[kind] = append(p.packages[kind], pkg)
}

func (p *imageProject) version(image string, created string, tags ...string) {
	key := strings.ReplaceAll(image, "/", "%2F")
	p.versions[key] = append(p.versions[key], obj{"name": "sha256:x", "created_at": created, "metadata": obj{"container": obj{"tags": tags}}})
}

func (p *imageProject) single(image, tag, content string) obj {
	return p.ghcr.put("octo/"+image, tag, mediaTypeOCIManifest, obj{"config": p.ghcr.layer("config of " + content), "layers": []obj{p.ghcr.layer(content), p.ghcr.layer("base")}})
}

func (p *imageProject) index(image, tag, content string) obj {
	child := func(d obj, os string) obj { return merged(d, obj{"platform": obj{"os": os, "architecture": os}}) }
	return p.ghcr.put("octo/"+image, tag, mediaTypeOCIIndex, obj{"manifests": []obj{
		child(p.single(image, "", content+" amd64"), "linux"), child(p.single(image, "", content+" arm64"), "windows"), child(p.single(image, "", content+" attestation"), "unknown"),
	}})
}

// things has an image under the repository's name with a signature, one with a name of its own, and packages to leave out.
func (p *imageProject) things() (index obj) {
	index = p.index("rocket/worker", "v2", "two")
	p.single("rocket/worker", "v1", "one")
	digest := index["digest"].(string)
	signature := func(tag string) {
		p.ghcr.put("octo/rocket/worker", tag, mediaTypeOCIManifest, obj{"artifactType": "test/" + tag[len(tag)-1:], "config": p.ghcr.layer("{}"), "layers": []obj{p.ghcr.layer(tag)}, "subject": index})
	}
	hex := strings.Replace(digest, ":", "-", 1)
	signature(hex)
	signature(hex + ".sig")
	p.pack("container", "elsewhere", 99, "public")
	p.pack("container", "loose", nil, "public")
	p.pack("container", "rocket/worker", 5, "public")
	p.pack("container", "tool", 5, "public")
	p.version("rocket/worker", day(5), hex, hex+".sig")
	p.version("rocket/worker", day(4), "v2")
	p.version("rocket/worker", day(4))
	p.version("rocket/worker", day(3), "v1")
	p.single("tool", "latest", "tool")
	p.version("tool", "2999-01-01T10:00:00Z", "latest")
	p.pack("npm", "a", 5, "public")
	p.pack("npm", "b", 5, "private")
	p.pack("npm", "c", 99, "public")
	for _, kind := range []string{"maven", "rubygems", "nuget", "docker"} {
		p.pack(kind, "a", 5, "public")
	}
	return index
}

func onlyPackages(r *ImportRequest) { r.Issues, r.Packages = false, true }

func problemRows(t *testing.T, f *importFixture, repo int64) []string {
	t.Helper()
	return rows(t, f.db, `SELECT kind, source_key, reason FROM import_items WHERE repo_id = $1 AND state = 'problem' ORDER BY 1, 2`, repo)
}

func TestImport_ImagesFromGitHub(t *testing.T) {
	ctx := context.Background()
	f := newImportFixtureOn(t, testutil.OpenFreshTestDB(t), localImports)
	p := newImageProject(t, f, fakeProject(t, model.ImportProviderGitHub, false))
	index := p.things()
	repo := f.importAll(t, p.FakeSource, model.ImportProviderGitHub, func(r *ImportRequest) { onlyPackages(r); r.Name = "Shuttle" })

	wantRows(t, "problems", problemRows(t, f, repo))
	digest := index["digest"].(string)
	hex := strings.Replace(digest, ":", "-", 1)
	wantRows(t, "tags", rows(t, f.db, `SELECT p.name, t.name, to_char(t.created_at AT TIME ZONE 'UTC', 'MM-DD') FROM packages p JOIN package_tags t ON t.package_id = p.id WHERE t.name <> 'latest' ORDER BY 1, 2`),
		"shuttle/worker | "+hex+" | 01-05", "shuttle/worker | "+hex+".sig | 01-05", "shuttle/worker | v1 | 01-03", "shuttle/worker | v2 | 01-04")
	wantRows(t, "a date in the future", rows(t, f.db, `SELECT p.name, t.created_at <= NOW() FROM packages p JOIN package_tags t ON t.package_id = p.id WHERE t.name = 'latest'`), "tool | true")
	wantRows(t, "left out", rows(t, f.db, `SELECT reason, COUNT(*) FROM import_items WHERE repo_id = $1 AND state = 'left_out' GROUP BY 1 ORDER BY 1`, repo),
		"Docker packages aren't imported. | 1", "Maven packages aren't imported. | 1", "NuGet packages aren't imported. | 1", "RubyGems packages aren't imported. | 1", "npm packages aren't imported. | 2")

	for ref, m := range p.ghcr.manifests {
		image, d, _ := strings.Cut(ref, "@")
		name := f.user + strings.Replace(strings.TrimPrefix(image, "octo"), "rocket", "shuttle", 1)
		got, err := f.registry.GetManifest(ctx, f.userID, name, d, nil)
		if err != nil || string(got.Content) != m.body || got.MediaType != m.mediaType {
			t.Fatalf("%s@%s: %v", name, d, err)
		}
		rec, _, err := parseManifest(m.mediaType, []byte(m.body))
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range rec.Blobs {
			body, _, err := f.registry.OpenBlob(ctx, f.userID, name, b)
			if err != nil {
				t.Fatalf("%s: %v", b, err)
			}
			raw, _ := io.ReadAll(body)
			_ = body.Close()
			if !bytes.Equal(raw, p.ghcr.layers[b]) {
				t.Errorf("layer %s is %q", b, raw)
			}
		}
	}
	if found, err := f.registry.Referrers(ctx, f.userID, f.user+"/shuttle/worker", digest, ""); err != nil || len(found) != 2 {
		t.Errorf("referrers: %+v, %v", found, err)
	}
	if n := p.ghcr.count("storage /" + sha256Digest([]byte("base"))); n != 1 {
		t.Errorf("a shared layer was fetched %d times", n)
	}
	for _, seen := range p.ghcr.seen["sign-in"] {
		if seen != "Basic b2N0by1hbGljZTpzM2NyZXQ=" {
			t.Errorf("the sign-in saw %q", seen)
		}
	}
	if slices.ContainsFunc(append(p.ghcr.seen["registry"], p.ghcr.seen["storage"]...), func(v string) bool { return !strings.HasPrefix(v, "Bearer registry-token-") }) {
		t.Errorf("registry saw %q, storage saw %q", p.ghcr.seen["registry"], p.ghcr.seen["storage"])
	}
}

func TestImport_ABrokenImageIsAProblemOfItsTag(t *testing.T) {
	f := newImportFixtureOn(t, testutil.OpenFreshTestDB(t), localImports)
	p := newImageProject(t, f, fakeProject(t, model.ImportProviderGitHub, false))
	var foreign atomic.Int64
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { foreign.Add(1) }))
	t.Cleanup(elsewhere.Close)
	const image = "octo/app"
	put := func(tag string, mediaType string, doc obj) obj { return p.ghcr.put(image, tag, mediaType, doc) }
	layer, missing := p.ghcr.layer("x"), testDescriptor("never served")
	config := p.ghcr.layer("{}")
	manifest := func(tag string, layers ...obj) obj {
		return put(tag, mediaTypeOCIManifest, obj{"config": config, "layers": layers})
	}
	good := manifest("a-good", layer)
	put("b-platform", mediaTypeOCIIndex, obj{"manifests": []obj{good, {"mediaType": mediaTypeOCIManifest, "digest": missing["digest"], "size": 7}}})
	manifest("c-layer", layer, missing)
	put("d-schema1", "application/vnd.docker.distribution.manifest.v1+prettyjws", obj{"fsLayers": []obj{}})
	manifest("e-sha512", merged(layer, obj{"digest": "sha512:" + strings.Repeat("a", 128)}))
	manifest("f-huge", merged(layer, obj{"size": testRegistryConfig.MaxBlobBytes + 1}))
	manifest("g-size", merged(p.ghcr.layer("short"), obj{"size": 99}))
	manifest("g-size2", merged(p.ghcr.layer("long"), obj{"size": 2}))
	put("h-child-size", mediaTypeOCIIndex, obj{"manifests": []obj{merged(good, obj{"size": 1})}})
	deep := manifest("", layer)
	for range importMaxManifestDepth {
		deep = put("i-deep", mediaTypeOCIIndex, obj{"manifests": []obj{deep}})
	}
	var many []obj
	for i := range importMaxManifests {
		many = append(many, manifest("", merged(layer, obj{"annotations": obj{"n": i}})))
	}
	put("j-many", mediaTypeOCIIndex, obj{"manifests": many})
	manifest("k-foreign", layer, merged(testDescriptor("foreign"), obj{"urls": []string{elsewhere.URL + "/layer"}}))
	p.pack("container", "app", 5, "public")
	p.version("app", day(3), "a-good", "b-platform", "c-layer", "d-schema1", "e-sha512", "f-huge", "g-size", "g-size2", "h-child-size", "i-deep", "j-many", "k-foreign", "l-gone")
	repo := f.importAll(t, p.FakeSource, model.ImportProviderGitHub, onlyPackages)
	wantRows(t, "problems", problemRows(t, f, repo),
		"package_tag | app:b-platform | "+errImageMissing.reason, "package_tag | app:c-layer | "+errImageMissing.reason,
		"package_tag | app:d-schema1 | "+errImageFormat.reason, "package_tag | app:e-sha512 | "+errImageFormat.reason,
		"package_tag | app:f-huge | One of its layers is larger than this server takes (registry.max_blob_bytes).",
		"package_tag | app:g-size | "+errImageUnread.reason, "package_tag | app:g-size2 | "+errImageMismatch.reason,
		"package_tag | app:h-child-size | "+errImageMismatch.reason, "package_tag | app:i-deep | "+errImageTooBig.reason,
		"package_tag | app:j-many | "+errImageTooBig.reason, "package_tag | app:l-gone | "+errImageMissing.reason)
	wantRows(t, "tags", rows(t, f.db, `SELECT t.name FROM packages p JOIN package_tags t ON t.package_id = p.id ORDER BY 1`), "a-good", "k-foreign")
	if foreign.Load() != 0 {
		t.Error("the urls of a layer were requested")
	}
}

func TestImport_ImageNamesThatDontFit(t *testing.T) {
	f := newImportFixtureOn(t, testutil.OpenFreshTestDB(t), localImports)
	p := newImageProject(t, f, fakeProject(t, model.ImportProviderGitHub, false))
	other := testutil.SeedRepo(t, f.db, f.userID, f.user, "other")
	testutil.Exec(t, f.db, `UPDATE repositories SET name = 'other' WHERE id = $1`, other)
	testutil.Exec(t, f.db, `INSERT INTO packages (owner_user_id, repo_id, type, name) VALUES ($1, $2, 'container', 'taken')`, f.userID, other)
	for _, name := range []string{"taken", "other/x", "a__-b"} {
		p.pack("container", name, 5, "public")
		p.single(name, "v1", "x")
		p.version(name, day(3), "v1")
	}
	repo := f.importAll(t, p.FakeSource, model.ImportProviderGitHub, onlyPackages)
	owner := strings.ToLower(f.user)
	wantRows(t, "problems", problemRows(t, f, repo), "package | a__-b | "+owner+"/a__-b isn't a valid image name here.",
		"package | other/x | "+owner+"/other/x is in use here.", "package | taken | "+owner+"/taken is in use here.")
	wantRows(t, "packages", rows(t, f.db, `SELECT name FROM packages`), "taken")
}

func TestImport_APrivateImageStaysOutOfAPublicRepository(t *testing.T) {
	f := newImportFixtureOn(t, testutil.OpenFreshTestDB(t), localImports)
	p := newImageProject(t, f, fakeProject(t, model.ImportProviderGitHub, false))
	for name, visibility := range map[string]string{"secret": "private", "house": "internal", "open": "public"} {
		p.pack("container", name, 5, visibility)
		p.single(name, "v1", name)
		p.version(name, day(3), "v1")
	}
	job := f.finish(t, f.start(t, p.FakeSource, model.ImportProviderGitHub, func(r *ImportRequest) { onlyPackages(r); r.Private = false }).ID)
	const reason = "It is private at the source and this repository is public."
	wantRows(t, "problems", problemRows(t, f, *job.RepoID), "package | house | "+reason, "package | secret | "+reason)
	wantRows(t, "packages", rows(t, f.db, `SELECT name FROM packages ORDER BY 1`), "open")

	testutil.Exec(t, f.db, `UPDATE repositories SET private = TRUE WHERE id = $1`, *job.RepoID)
	f.retry(t, job.ID, RetryRequest{AuthToken: "s3cret"})
	wantRows(t, "problems after a retry", problemRows(t, f, *job.RepoID))
	wantRows(t, "packages after a retry", rows(t, f.db, `SELECT name FROM packages ORDER BY 1`), "house", "open", "secret")
}

func TestImport_ATokenWithoutPackagesCreatesNothing(t *testing.T) {
	f := newImportFixture(t, localImports)
	p := newImageProject(t, f, fakeProject(t, model.ImportProviderGitHub, false))
	for _, code := range []int64{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound} {
		p.refuse.Store(code)
		job := f.finish(t, f.start(t, p.FakeSource, model.ImportProviderGitHub, onlyPackages).ID)
		if job.Status != ImportFailed || job.RepoID != nil || job.Error != errImportPackagesRefused.Error()+"." {
			t.Errorf("%d: %s, repository %v: %s", code, job.Status, job.RepoID, job.Error)
		}
	}
}

func TestImport_PackagesNeedARegistryThatIsKnown(t *testing.T) {
	f := newImportFixture(t, localImports)
	src := fakeProject(t, model.ImportProviderGitHub, false)
	_, err := f.imports.Start(context.Background(), f.userID, f.user, ImportRequest{CloneURL: src.URL + "/octo/rocket.git", AuthToken: "s3cret", Name: "rocket", Provider: model.ImportProviderGitHub, Packages: true})
	if err != ErrImportPackages {
		t.Errorf("GitHub Enterprise Server: %v", err)
	}
	for address, want := range map[string]bool{"https://github.com/a/b": true, "https://WWW.github.com/a/b": true, "https://github.com.example.com/a/b": false, "https://ghe.example.com/a/b": false} {
		if access, ok := githubRegistry(address); ok != want || ok && (access.base.String() != "https://ghcr.io" || access.signIn.String() != "https://ghcr.io/token") {
			t.Errorf("%s: %v %v", address, access, ok)
		}
	}
}
