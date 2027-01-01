package handler_test

import (
	"context"
	"io/fs"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const unavailableSentence = "That head repository or branch isn't available to you."

func TestComparePage_ReaderSeesAForkWithoutWriteAccess(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	f := forkWithBranch(t, db, api, reposRoot)
	stranger := seedSignedInUser(t, db)
	path := f.path + "/compare/main..." + f.forkRepo + ":fix-x"
	objects := filepath.Join(reposRoot, f.owner.name, f.name+".git", "objects")
	before := countFiles(t, objects)

	notes := map[string]string{"signed-in reader": "needs write access to", "anonymous": `class="underline hover:text-foreground">Sign in</a> to open a pull request.`}
	for name, token := range map[string]string{"signed-in reader": stranger.token, "anonymous": ""} {
		rr := requestAPI(api, http.MethodGet, path, token)
		if rr.Code != http.StatusOK {
			t.Fatalf("%s: want 200, got %d: %s", name, rr.Code, rr.Body.String())
		}
		body := rr.Body.String()
		assertContains(t, body, "Add x")
		assertContains(t, body, "x.txt")
		assertContains(t, body, notes[name])
		if strings.Contains(body, "/pulls/new?") {
			t.Errorf("%s is offered Create pull request without write access to the fork", name)
		}
	}
	if after := countFiles(t, objects); after != before {
		t.Errorf("comparing copied objects into the base: %d files before, %d after", before, after)
	}
}

func TestComparePage_HeadWriterCanCreateAPullRequest(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	f := forkWithBranch(t, db, api, reposRoot)

	body := requestAPI(api, http.MethodGet, f.path+"/compare/main..."+f.forkRepo+":fix-x", f.forker.token).Body.String()

	assertContains(t, body, f.path+"/pulls/new?base=main&amp;head=fix-x&amp;head_repo="+url.QueryEscape(f.forkRepo))
	assertContains(t, body, "Create pull request")
}

func TestComparePage_BranchNamesMayContainSlashes(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	f := forkWithBranch(t, db, api, reposRoot)
	code := service.NewCodeService(config.GitConfig{ReposRoot: reposRoot})
	if err := code.CreateBranch(context.Background(), service.FullViewOf(f.forker.name, f.forkName), "fix/y", "main"); err != nil {
		t.Fatal(err)
	}
	if _, err := code.CommitFile(context.Background(), service.FullViewOf(f.forker.name, f.forkName), "fix/y", "y.txt", []byte("y\n"), raceAuthor, "Add y"); err != nil {
		t.Fatal(err)
	}
	if err := code.CreateBranch(context.Background(), service.FullViewOf(f.owner.name, f.name), "release/1", "main"); err != nil {
		t.Fatal(err)
	}

	rr := requestAPI(api, http.MethodGet, f.path+"/compare/release/1..."+f.forkRepo+":fix/y", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("want 200, got %d", rr.Code)
	}
	assertContains(t, rr.Body.String(), "Add y")
}

func TestComparePage_UnavailableHeadsAreIndistinguishable(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	f := forkWithBranch(t, db, api, reposRoot)
	stranger := seedSignedInUser(t, db)
	testutil.Exec(t, db, `UPDATE repositories SET private = true WHERE owner_name = $1 AND name = $2`, f.forker.name, f.forkName)

	cases := map[string]string{
		"private fork":   f.path + "/compare/main..." + f.forkRepo + ":fix-x",
		"missing fork":   f.path + "/compare/main..." + f.forker.name + "/no-such-repo:fix-x",
		"missing branch": f.path + "/compare/main..." + f.forkRepo + ":no-such-branch",
	}
	for name, path := range cases {
		rr := requestAPI(api, http.MethodGet, path, stranger.token)
		if rr.Code != http.StatusNotFound {
			t.Errorf("%s: want 404, got %d", name, rr.Code)
		}
		body := strings.ReplaceAll(rr.Body.String(), "&#39;", "'")
		assertContains(t, body, unavailableSentence)
		if strings.Contains(body, f.forker.name) || strings.Contains(body, "fix-x") {
			t.Errorf("%s: the page echoes the private fork", name)
		}
	}
}

func TestComparePage_RepositoryOutsideTheNetworkIs422(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	f := forkWithBranch(t, db, api, reposRoot)
	other := seedRaceRepo(t, db, reposRoot)

	rr := requestAPI(api, http.MethodGet, f.path+"/compare/main..."+other.owner.name+"/"+other.name+":feature", "")

	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("want 422, got %d", rr.Code)
	}
	assertContains(t, rr.Body.String(), "is not a fork of")
}

func TestComparePage_SameRepositoryAndBareForm(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	r := seedRaceRepo(t, db, reposRoot)

	if rr := requestAPI(api, http.MethodGet, r.path+"/compare/main...feature", ""); rr.Code != http.StatusOK {
		t.Errorf("same-repository compare: want 200, got %d", rr.Code)
	} else {
		assertContains(t, rr.Body.String(), "Add f.txt")
	}
	if rr := requestAPI(api, http.MethodGet, r.path+"/compare", ""); rr.Code != http.StatusOK {
		t.Errorf("bare /compare: want 200, got %d", rr.Code)
	}
	if rr := requestAPI(api, http.MethodGet, r.path+"/compare/main", ""); rr.Code != http.StatusOK {
		t.Errorf("/compare/main with no head: want 200, got %d", rr.Code)
	}
}

func countFiles(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	err := filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return err
	})
	if err != nil {
		t.Fatalf("walk %s: %v", dir, err)
	}
	return n
}

func TestPageNewPull_LinksToTheCompareOfTheCurrentSelection(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	f := forkWithBranch(t, db, api, reposRoot)

	page := requestAPI(api, http.MethodGet, f.path+"/pulls/new?head_repo="+url.QueryEscape(f.forkRepo)+"&head=fix-x", f.forker.token).Body.String()
	assertContains(t, page, `href="`+f.path+"/compare/main..."+f.forkRepo+`:fix-x"`)

	same := requestAPI(api, http.MethodGet, f.path+"/pulls/new?head=feature", f.owner.token).Body.String()
	assertContains(t, same, `href="`+f.path+`/compare/main...feature"`)
}
