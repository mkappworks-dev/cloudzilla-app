package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func tinyPNG(t *testing.T) string {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func serveWiki(t *testing.T, src *testutil.FakeSource, provider string, commits ...map[string]string) *gogit.Repository {
	t.Helper()
	dir := t.TempDir()
	repo := testutil.InitBareRepo(t, dir)
	client := testutil.NewPushClient(t, repo)
	tip := plumbing.ZeroHash
	for _, files := range commits {
		tip = client.Commit(tip, files, "edit")
	}
	if err := packfile.UpdateObjectStorage(repo.Storer, bytes.NewReader(client.Pack())); err != nil {
		t.Fatal(err)
	}
	setRef(t, repo.Storer, "refs/heads/master", tip)
	setRef(t, repo.Storer, "refs/heads/other", tip)
	src.Handle("/octo/rocket.wiki.git/", testutil.GitHTTPHandler(t, dir, importTokenUser(provider), "s3cret"))
	return repo
}

func wikiOnly(r *ImportRequest) { r.Issues, r.Wiki = false, true }

func TestImport_Wiki(t *testing.T) {
	ctx := context.Background()
	f := newImportFixture(t, localImports)
	src := fakeProject(t, model.ImportProviderGitHub, false)
	web := src.URL + "/octo/rocket"
	serveWiki(t, src, model.ImportProviderGitHub,
		map[string]string{"Home.md": "old", "guides/setup.md": "first", "Setup-(v2).md": "v2 first"},
		map[string]string{
			"Home.md": "[[Setup (v2)]], [[the guide|setup]], [again](Setup-%28v2%29#top), [full](" + web + "/wiki/setup), [plain](FAQ), `[[setup]]`, [[nothing]], " +
				"[#3](" + web + "/issues/3)\n\n![logo](images/logo.png) [[images/logo.png|alt=Logo]]\n",
			"FAQ.md": "faq", "Setup-v2.md": "taken", "new.md": "fresh", "日本.md": "nihon", "images/logo.png": tinyPNG(t), "notes.textile": "h1. Hm",
		},
		map[string]string{"guides/setup.md": "second", "Setup-(v2).md": "v2 second"},
	)
	repo := f.importAll(t, src, model.ImportProviderGitHub, func(r *ImportRequest) { r.Wiki = true })
	code := NewCodeService(f.git)
	slugs, err := code.WikiPageList(ctx, f.user, "rocket")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"FAQ", "Home", "Setup-v2", "Setup-v2-2", "guides-setup", "new-page", "page"}; !slices.Equal(slugs, want) {
		t.Errorf("pages %v, want %v", slugs, want)
	}
	home, _, err := code.WikiPageGet(ctx, f.user, "rocket", "Home")
	if err != nil {
		t.Fatal(err)
	}
	here := "/" + f.user + "/rocket"
	image := rows(t, f.db, `SELECT token || '.' || 'png' FROM attachments WHERE repo_id = $1`, repo)
	if len(image) != 1 {
		t.Fatalf("images: %v", image)
	}
	want := "[Setup (v2)](" + here + "/wiki/Setup-v2-2), [the guide](" + here + "/wiki/guides-setup), [again](" + here + "/wiki/Setup-v2-2#top), [full](" + here +
		"/wiki/guides-setup), [plain](FAQ), `[[setup]]`, [[nothing]], [#3](" + here + "/issues/3)\n\n![logo](/attachments/" + image[0] + ") ![Logo](/attachments/" + image[0] + ")\n"
	if home != want {
		t.Errorf("home:\n got %s\nwant %s", home, want)
	}
	for slug, want := range map[string][]string{"guides-setup": {"guides-setup", "guides/setup", "guides/setup"}, "Setup-v2-2": {"Setup-v2-2", "Setup-(v2)", "Setup-(v2)"}, "Setup-v2": {"Setup-v2"}, "Home": {"Home", "Home", "Home"}} {
		list, err := code.WikiPageRevisions(ctx, f.user, "rocket", slug, 1, 30)
		var names []string
		for _, rev := range list.Revisions {
			names = append(names, rev.Slug)
		}
		if err != nil || !slices.Equal(names, want) {
			t.Errorf("history of %s: %v, %v; want %v", slug, names, err, want)
		}
		if last := list.Revisions[len(list.Revisions)-1]; last.AuthorName != "Tester" {
			t.Errorf("%s was first written by %s", slug, last.AuthorName)
		}
		if _, err := code.WikiPageRevision(ctx, f.user, "rocket", slug, list.Revisions[len(list.Revisions)-1].SHA); err != nil {
			t.Errorf("first revision of %s: %v", slug, err)
		}
	}
	wantRows(t, "items", rows(t, f.db, `SELECT source_key, state FROM import_items WHERE repo_id = $1 AND kind = 'wiki' ORDER BY source_key COLLATE "C"`, repo),
		"* | done", "FAQ.md | done", "Home.md | done", "Setup-(v2).md | done", "Setup-v2.md | done", "guides/setup.md | done", "new.md | done", "notes.textile | left_out", "日本.md | done")

	local, err := gogit.PlainOpen(filepath.Join(f.git.ReposRoot, f.user, "rocket.wiki.git"))
	if err != nil {
		t.Fatal(err)
	}
	refs, err := local.References()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	_ = refs.ForEach(func(ref *plumbing.Reference) error { names = append(names, ref.Name().String()); return nil })
	slices.Sort(names)
	if !slices.Equal(names, []string{"HEAD", "refs/heads/main"}) {
		t.Errorf("refs %v", names)
	}
	if err := code.WikiPageSave(ctx, f.user, "rocket", "FAQ", "more", GitAuthor{Name: "a", Email: "a@example.com"}, ""); err != nil {
		t.Errorf("saving a page afterwards: %v", err)
	}
}

func TestImport_WikiWithHostileEntries(t *testing.T) {
	ctx := context.Background()
	f := newImportFixture(t, localImports)
	src := fakeProject(t, model.ImportProviderGitLab, false)
	repo := serveWiki(t, src, model.ImportProviderGitLab, map[string]string{"home.md": "[x](guides/a) and [[b|/guides/a]]", "guides/a.md": "[up](../home) ![x](../../../../etc/passwd.png)"})
	head, err := repo.Reference("refs/heads/master", true)
	if err != nil {
		t.Fatal(err)
	}
	commit, err := repo.CommitObject(head.Hash())
	if err != nil {
		t.Fatal(err)
	}
	tree, err := commit.Tree()
	if err != nil {
		t.Fatal(err)
	}
	blob := tree.Entries[len(tree.Entries)-1].Hash
	entries := append(slices.Clone(tree.Entries),
		object.TreeEntry{Name: "link.md", Mode: filemode.Symlink, Hash: blob}, object.TreeEntry{Name: "module.md", Mode: filemode.Submodule, Hash: head.Hash()},
		object.TreeEntry{Name: "..", Mode: filemode.Dir, Hash: commit.TreeHash}, object.TreeEntry{Name: ".git", Mode: filemode.Dir, Hash: commit.TreeHash})
	raw := putObject(t, repo.Storer, &object.Tree{Entries: sortedEntries(entries)})
	setRef(t, repo.Storer, "refs/heads/master", putObject(t, repo.Storer, &object.Commit{Author: commit.Author, Committer: commit.Author, Message: "bad", TreeHash: raw, ParentHashes: []plumbing.Hash{head.Hash()}}))

	id := f.importAll(t, src, model.ImportProviderGitLab, wikiOnly)
	code := NewCodeService(f.git)
	slugs, err := code.WikiPageList(ctx, f.user, "rocket")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Home", "guides-a"}; !slices.Equal(slugs, want) {
		t.Errorf("pages %v, want %v", slugs, want)
	}
	home, _, _ := code.WikiPageGet(ctx, f.user, "rocket", "Home")
	if here := "/" + f.user + "/rocket/wiki/guides-a"; home != "[x]("+here+") and [b]("+here+")" {
		t.Errorf("home: %s", home)
	}
	local, err := gogit.PlainOpen(filepath.Join(f.git.ReposRoot, f.user, "rocket.wiki.git"))
	if err != nil {
		t.Fatal(err)
	}
	tip, err := wikiHeadCommit(local)
	if err != nil {
		t.Fatal(err)
	}
	now, err := tip.Tree()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range now.Entries {
		if e.Mode != filemode.Regular || strings.ContainsAny(e.Name, "/") || strings.HasPrefix(e.Name, ".") {
			t.Errorf("entry %s with mode %s", e.Name, e.Mode)
		}
	}
	wantRows(t, "problems", rows(t, f.db, itemRows, id))
	if _, err := os.Stat(filepath.Join(f.git.ReposRoot, importTmpDirName, "x")); err == nil {
		t.Error("written outside")
	}
}

func sortedEntries(entries []object.TreeEntry) []object.TreeEntry {
	slices.SortFunc(entries, func(a, b object.TreeEntry) int { return strings.Compare(a.Name, b.Name) })
	return entries
}

func TestImport_AWikiSavedHereFirstStays(t *testing.T) {
	ctx := context.Background()
	f := newImportFixture(t, localImports)
	src := fakeProject(t, model.ImportProviderGitHub, false)
	serveWiki(t, src, model.ImportProviderGitHub, map[string]string{"Home.md": "theirs"})
	src.Set(ghRepo+"/releases", []obj{})
	code := NewCodeService(f.git)
	src.Before(func(_ http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == ghRepo+"/releases" {
			if err := code.WikiPageSave(ctx, f.user, "rocket", "Home", "ours", GitAuthor{Name: "a", Email: "a@example.com"}, ""); err != nil {
				t.Error(err)
			}
		}
		return false
	})
	repo := f.importAll(t, src, model.ImportProviderGitHub, func(r *ImportRequest) { r.Issues, r.Releases, r.Wiki = false, true, true })
	if home, _, err := code.WikiPageGet(ctx, f.user, "rocket", "Home"); err != nil || home != "ours" {
		t.Errorf("home %q, %v", home, err)
	}
	wantRows(t, "report", rows(t, f.db, itemRows, repo), "wiki | * | left_out | Someone saved a wiki page here before the wiki arrived.")
}

func TestImport_NoWikiIsNoProblem(t *testing.T) {
	f := newImportFixture(t, localImports)
	src := fakeProject(t, model.ImportProviderGitHub, false)
	src.Handle("/octo/rocket.wiki.git/", http.NotFoundHandler())
	repo := f.importAll(t, src, model.ImportProviderGitHub, wikiOnly)
	wantRows(t, "report", rows(t, f.db, itemRows, repo))
	if _, err := os.Stat(filepath.Join(f.git.ReposRoot, f.user, "rocket.wiki.git")); err == nil {
		t.Error("a wiki was made")
	}
}

func TestImport_AWikiMovedJustBeforeAStopIsDone(t *testing.T) {
	ctx := context.Background()
	f := newImportFixture(t, localImports)
	src := fakeProject(t, model.ImportProviderGitHub, false)
	serveWiki(t, src, model.ImportProviderGitHub, map[string]string{"Home.md": "theirs"})
	job := f.start(t, src, model.ImportProviderGitHub, wikiOnly)
	done := f.finish(t, job.ID)
	testutil.Exec(t, f.db, `DELETE FROM import_items WHERE repo_id = $1 AND source_key = '*'`, *done.RepoID)
	saved, err := f.store.Get(ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	wiki, err := gogit.PlainOpen(filepath.Join(f.git.ReposRoot, f.user, "rocket.wiki.git"))
	if err != nil {
		t.Fatal(err)
	}
	tip, err := wikiHeadCommit(wiki)
	if err != nil {
		t.Fatal(err)
	}
	saved.Stage, saved.Cursor = model.ImportStageWiki, tip.Hash.String()
	r, err := f.imports.recordImporter(ctx, &importRun{job: *saved, token: newImportToken("s3cret"), ctx: ctx})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.wiki(ctx); err != nil {
		t.Fatal(err)
	}
	wantRows(t, "items", rows(t, f.db, `SELECT source_key, state FROM import_items WHERE repo_id = $1 AND kind = 'wiki' ORDER BY 1`, *done.RepoID), "* | done", "Home.md | done")
}

func TestImport_TheWikiCountsTowardTheQuota(t *testing.T) {
	ctx := context.Background()
	f := newImportFixture(t, localImports)
	f.repos.quota = NewQuotaService(store.NewRepoStore(f.db), store.NewUserStore(f.db), config.QuotaConfig{User: config.QuotaLimits{StorageBytes: 300_000}}, f.git.ReposRoot)
	src := fakeProject(t, model.ImportProviderGitHub, false)
	noise := make([]byte, 100_000)
	_, _ = rand.Read(noise)
	serveWiki(t, src, model.ImportProviderGitHub, map[string]string{"Home.md": hex.EncodeToString(noise)})
	f.importAll(t, src, model.ImportProviderGitHub, wikiOnly)
	f.repos.quota.Wait()
	first, _, err := f.repos.quota.usedStorage(ctx, QuotaOwner{UserID: f.userID})
	if err != nil || first < 100_000 {
		t.Errorf("used %d, %v", first, err)
	}
	testutil.Exec(t, f.db, `UPDATE repositories SET size_bytes = 250000 WHERE owner_id = $1`, f.userID)
	second := f.importAll(t, src, model.ImportProviderGitHub, func(r *ImportRequest) { wikiOnly(r); r.Name = "again" })
	wantRows(t, "report", rows(t, f.db, itemRows, second), "wiki | * | problem | The owner's storage quota is used up.")
	if _, err := os.Stat(filepath.Join(f.git.ReposRoot, f.user, "again.wiki.git")); err == nil {
		t.Error("the wiki arrived all the same")
	}
}

func TestImport_StopsAtTheStorageQuota(t *testing.T) {
	f := newImportFixture(t, localImports)
	f.repos.quota = NewQuotaService(store.NewRepoStore(f.db), store.NewUserStore(f.db), config.QuotaConfig{User: config.QuotaLimits{StorageBytes: 100}}, f.git.ReposRoot)
	got := f.finish(t, f.start(t, fakeProject(t, model.ImportProviderGitHub, false), model.ImportProviderGitHub, func(*ImportRequest) {}).ID)
	if want := "The owner's storage quota is used up."; got.Status != ImportFailed || got.Error != want {
		t.Errorf("import = %s %q, want %q", got.Status, got.Error, want)
	}
	if _, err := f.repos.Get(context.Background(), f.user, got.Name); err == nil {
		t.Error("the repository was created all the same")
	}
}

func TestImport_AWikiThatUnfoldsWithoutEnd(t *testing.T) {
	f := newImportFixture(t, localImports)
	src := fakeProject(t, model.ImportProviderGitHub, false)
	repo := serveWiki(t, src, model.ImportProviderGitHub, map[string]string{"Home.md": "hi"})
	tree := putObject(t, repo.Storer, &object.Tree{})
	for range maxWikiDepth {
		var entries []object.TreeEntry
		for i := range 100 {
			entries = append(entries, object.TreeEntry{Name: fmt.Sprintf("d%02d", i), Mode: filemode.Dir, Hash: tree})
		}
		tree = putObject(t, repo.Storer, &object.Tree{Entries: entries})
	}
	setRef(t, repo.Storer, "refs/heads/master", putObject(t, repo.Storer, &object.Commit{Message: "bomb", TreeHash: tree}))
	id := f.importAll(t, src, model.ImportProviderGitHub, wikiOnly)
	wantRows(t, "report", rows(t, f.db, itemRows, id), "wiki | * | problem | It has more files or folders than a wiki can have here.")
}

func TestImport_AHugeWikiPageStaysOut(t *testing.T) {
	ctx := context.Background()
	f := newImportFixture(t, localImports)
	src := fakeProject(t, model.ImportProviderGitHub, false)
	serveWiki(t, src, model.ImportProviderGitHub, map[string]string{"Home.md": strings.Repeat("a", maxWikiPageBytes+1), "Big.md": strings.Repeat("a", importMaxBodyBytes+1)}, map[string]string{"Home.md": "small"})
	id := f.importAll(t, src, model.ImportProviderGitHub, wikiOnly)
	wantRows(t, "report", rows(t, f.db, itemRows, id), "wiki | Big.md | left_out | The page is larger than 1 MB.")
	code := NewCodeService(f.git)
	if slugs, err := code.WikiPageList(ctx, f.user, "rocket"); err != nil || !slices.Equal(slugs, []string{"Home"}) {
		t.Errorf("pages %v, %v", slugs, err)
	}
	list, err := code.WikiPageRevisions(ctx, f.user, "rocket", "Home", 1, 30)
	if err != nil || len(list.Revisions) != 2 {
		t.Fatalf("%d revisions, %v", len(list.Revisions), err)
	}
	if old, err := code.WikiPageRevision(ctx, f.user, "rocket", "Home", list.Revisions[1].SHA); err != nil || old.Content != "This version is too large to show." {
		t.Errorf("first revision: %d bytes, %v", len(old.Content), err)
	}
}

func TestImport_AWikiWithAFileOverTheObjectLimit(t *testing.T) {
	f := newImportFixture(t, localImports)
	f.imports.packLimits.ObjectBytes = 64 << 10
	src := fakeProject(t, model.ImportProviderGitHub, false)
	serveWiki(t, src, model.ImportProviderGitHub, map[string]string{"Home.md": strings.Repeat("0", 64<<10+1)})
	repo := f.importAll(t, src, model.ImportProviderGitHub, wikiOnly)
	wantRows(t, "report", rows(t, f.db, itemRows, repo),
		"wiki | * | problem | The repository holds a file larger than this instance's limit of 64 KiB for one file. An administrator can raise git.max_object_bytes.")
}
