package service

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const releaseRows = `SELECT r.tag_name, r.name, r.is_draft, r.is_prerelease, a.login, COALESCE(to_char(r.published_at AT TIME ZONE 'UTC', 'MM-DD'), '-'),
	COALESCE((SELECT string_agg(f.name || ' ' || f.size || ' ' || left(f.sha256, 8), ',' ORDER BY f.name) FROM release_assets f WHERE f.release_id = r.id), '-')
	FROM releases r JOIN imported_authors a ON a.id = r.imported_author_id WHERE r.repo_id = $1 ORDER BY r.id`

func (f *importFixture) withFiles(t *testing.T, cfg config.ReleaseConfig) {
	t.Helper()
	backend, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f.imports.WithReleaseAssets(NewReleaseAssetService(store.NewReleaseAssetStore(f.db), cfg).WithBackend(backend))
}

func sizeAndSum(content []byte) string {
	return fmt.Sprintf("%d %x", len(content), sha256.Sum256(content))[:len(fmt.Sprint(len(content)))+9]
}

func releasesOnly(r *ImportRequest) { r.Issues, r.Releases = false, true }

func TestImport_ReleasesFromGitHub(t *testing.T) {
	f := newImportFixture(t, localImports)
	f.withFiles(t, config.ReleaseConfig{MaxAssetBytes: 100, MaxAssets: 3})
	src := fakeProject(t, model.ImportProviderGitHub, false)
	small, big := []byte("a small file"), bytes.Repeat([]byte("x"), 101)
	leaked := false
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leaked = leaked || hasCredential(r.Header)
		if strings.HasSuffix(r.URL.Path, "big") {
			_, _ = w.Write(big)
			return
		}
		_, _ = w.Write(small)
	}))
	t.Cleanup(host.Close)
	asset := func(id int, name string, size int) obj {
		return obj{"id": id, "name": name, "size": size, "state": "uploaded"}
	}
	for id, name := range map[int]string{1: "small", 2: "big", 3: "small", 5: "small"} {
		src.Handle(fmt.Sprintf("%s/releases/assets/%d", ghRepo, id), http.RedirectHandler(host.URL+"/"+name, http.StatusFound))
	}
	release := func(id int, extra obj) obj {
		return merged(obj{"id": id, "tag_name": "v1", "author": ghUser(1, "octo-alice"), "created_at": day(id), "published_at": day(id + 1),
			"html_url": src.URL + "/octo/rocket/releases/tag/v1"}, extra)
	}
	src.Set(ghRepo+"/releases", []obj{
		release(1, obj{"name": "First", "body": "See " + src.URL + "/octo/rocket/issues/3", "prerelease": true, "assets": []obj{
			asset(1, "my tool.zip", len(small)), asset(2, "lying.zip", 5), asset(4, "gone.zip", 5), asset(3, "my-tool.zip", len(small)), asset(6, "huge.zip", 101),
		}}),
		release(2, obj{"tag_name": "v9", "name": "No tag"}),
		release(3, obj{"tag_name": "v3", "draft": true, "published_at": nil}),
		release(4, obj{"tag_name": "no good", "draft": true}),
	})
	repo := f.importAll(t, src, model.ImportProviderGitHub, func(r *ImportRequest) { r.Releases = true })
	wantRows(t, "releases", rows(t, f.db, releaseRows, repo),
		"v1 | First | false | true | octo-alice | 01-02 | my-tool.zip "+sizeAndSum(small), "v3 |  | true | false | octo-alice | - | -")
	wantRows(t, "notes", rows(t, f.db, `SELECT body FROM releases WHERE repo_id = $1 AND tag_name = 'v1'`, repo), "See [#3](/"+f.user+"/rocket/issues/3)")
	wantRows(t, "problems", rows(t, f.db, strings.Replace(itemRows, "ORDER BY", "AND kind <> 'issue' ORDER BY", 1), repo),
		"file | 1:2 | problem | lying.zip: It is larger than 1 MiB.", "file | 1:3 | problem | my-tool.zip: Another file of the release has the same name here.",
		"file | 1:4 | problem | gone.zip: It couldn't be fetched.", "file | 1:6 | problem | huge.zip: It is larger than 1 MiB.",
		"release | 2 | problem | Its tag v9 didn't arrive.", "release | 4 | problem | Its tag has a name that isn't valid here.")
	if leaked {
		t.Error("the file host saw the token")
	}
	wantRows(t, "downloads and uploader", rows(t, f.db, `SELECT download_count, uploader_id = $2 FROM release_assets WHERE repo_id = $1`, repo, f.userID), "0 | true")
}

func TestImport_ReleasesFromGitLab(t *testing.T) {
	f := newImportFixture(t, localImports)
	f.withFiles(t, config.ReleaseConfig{MaxAssetBytes: 1000, MaxAssets: 10})
	src := fakeProject(t, model.ImportProviderGitLab, false)
	src.Set(glRepo, obj{"id": 5, "visibility": "public"})
	content := []byte("content")
	file := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(append(content, fmt.Sprint(hasCredential(r.Header))...))
	})
	hash := strings.Repeat("a", 32)
	src.Handle(glRepo+"/packages/generic/", file)
	src.Handle(glRepo+"/uploads/", file)
	src.Handle("/api/v4/projects/5/variables", file)
	src.Handle("/api/v4/projects/5/packages/generic/", file)
	src.Handle("/api/v4/projects/6/", file)
	src.Handle("/users/sign_in", file)
	src.Handle("/octo/secret/", http.RedirectHandler(src.URL+"/users/sign_in", http.StatusFound))
	link := func(id int, name, address string) obj { return obj{"id": id, "name": name, "url": address} }
	src.Set(glRepo+"/releases", []obj{{
		"tag_name": "v1", "name": "First", "description": "Notes", "author": glUser(1, "octo-alice"), "created_at": day(1), "released_at": day(2),
		"assets": obj{"links": []obj{
			link(1, "package", src.URL+"/api/v4/projects/5/packages/generic/tool/1/a.zip?x=1"), link(2, "upload", src.URL+"/octo/rocket/uploads/"+hash+"/b.zip"),
			link(3, "variables", src.URL+"/api/v4/projects/5/variables"), link(4, "dots", src.URL+"/api/v4/projects/5/packages/generic/%2e%2e/%2e%2e/variables"),
			link(5, "other", src.URL+"/api/v4/projects/6/packages/generic/a/1/b"), link(6, "page", src.URL+"/octo/secret/-/file"),
			link(7, "A [mirror](x)", "https://files.example/a b.zip"), link(8, "script", "javascript:alert(1)"),
		}},
	}})
	repo := f.importAll(t, src, model.ImportProviderGitLab, releasesOnly)
	with, without := sizeAndSum([]byte("contenttrue")), sizeAndSum([]byte("contentfalse"))
	wantRows(t, "releases", rows(t, f.db, releaseRows, repo), "v1 | First | false | false | octo-alice | 01-02 | dots "+without+",other "+without+",package "+with+",upload "+with+",variables "+without)
	wantRows(t, "notes", rows(t, f.db, `SELECT body FROM releases WHERE repo_id = $1`, repo), `Notes

- [A \[mirror\](x)](<https://files.example/a%20b.zip>)
`)
	wantRows(t, "problems", rows(t, f.db, itemRows, repo), "file | v1:6 | problem | page: It couldn't be fetched.")
}
