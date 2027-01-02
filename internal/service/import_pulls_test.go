package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type pullProject struct {
	*testutil.FakeSource
	dir                 string
	root, merge, squash string
	heads               map[int]string
}

func (p *pullProject) open(t *testing.T) *gogit.Repository {
	t.Helper()
	repo, err := gogit.PlainOpen(p.dir)
	if err != nil {
		t.Fatal(err)
	}
	return repo
}

func newPullProject(t *testing.T, provider string) *pullProject {
	t.Helper()
	p := &pullProject{FakeSource: fakeProject(t, provider, false), dir: t.TempDir(), heads: map[int]string{}}
	repo := testutil.InitBareRepo(t, p.dir)
	client := testutil.NewPushClient(t, repo)
	root := client.Commit(plumbing.ZeroHash, map[string]string{"README.md": "hi\n"}, "root")
	for _, n := range []int{7, 8, 9, 10, 11, 50} {
		p.heads[n] = client.Commit(root, map[string]string{fmt.Sprintf("%d.txt", n): "one\ntwo\nthree\n"}, fmt.Sprintf("change %d", n)).String()
	}
	merged := client.Commit(root, map[string]string{"8.txt": "one\ntwo\nthree\n"}, "tree of the merge")
	if err := packfile.UpdateObjectStorage(repo.Storer, bytes.NewReader(client.Pack())); err != nil {
		t.Fatal(err)
	}
	like, err := repo.CommitObject(merged)
	if err != nil {
		t.Fatal(err)
	}
	commit := func(tree plumbing.Hash, msg string, parents ...plumbing.Hash) plumbing.Hash {
		return putObject(t, repo.Storer, &object.Commit{Author: like.Author, Committer: like.Committer, Message: msg, TreeHash: tree, ParentHashes: parents})
	}
	merge := commit(like.TreeHash, "Merge #8", root, plumbing.NewHash(p.heads[8]))
	squash := commit(like.TreeHash, "Squash #9", merge)
	p.root, p.merge, p.squash = root.String(), merge.String(), squash.String()

	setRef(t, repo.Storer, "refs/heads/main", plumbing.NewHash(p.squash))
	setRef(t, repo.Storer, "refs/heads/feature-7", plumbing.NewHash(p.heads[7]))
	kind := "pull"
	if provider == model.ImportProviderGitLab {
		kind = "merge-requests"
	}
	for n, sha := range p.heads {
		setRef(t, repo.Storer, fmt.Sprintf("refs/%s/%d/head", kind, n), plumbing.NewHash(sha))
	}
	if err := repo.Storer.SetReference(plumbing.NewSymbolicReference(plumbing.HEAD, "refs/heads/main")); err != nil {
		t.Fatal(err)
	}
	p.Handle("/octo/rocket.git/", testutil.GitHTTPHandler(t, p.dir, importTokenUser(provider), "s3cret"))
	if provider == model.ImportProviderGitLab {
		p.gitlab()
	} else {
		p.github()
	}
	return p
}

func (p *pullProject) github() {
	here := obj{"full_name": "octo/rocket"}
	pull := func(n int, extra obj) obj {
		return merged(obj{
			"number": n, "title": fmt.Sprintf("Change %d", n), "body": "Fixes #3", "state": "open", "user": ghUser(1, "octo-alice"),
			"created_at": day(n), "updated_at": day(n + 1), "html_url": fmt.Sprintf("%s/octo/rocket/pull/%d", p.URL, n),
			"head": obj{"ref": fmt.Sprintf("feature-%d", n), "sha": p.heads[n], "repo": here}, "base": obj{"ref": "main", "sha": p.root, "repo": here},
		}, extra)
	}
	eight := pull(8, obj{"state": "closed", "closed_at": day(12), "merged_at": day(12)})
	nine := pull(9, obj{"state": "closed", "closed_at": day(13), "merged_at": day(13), "base": obj{"ref": "main", "sha": p.merge, "repo": here}})
	p.Set(ghRepo+"/pulls", []obj{
		pull(7, obj{"draft": true, "labels": []obj{{"name": "bug"}}}), eight, nine,
		pull(10, obj{"head": obj{"ref": "main", "sha": p.heads[10], "repo": obj{"full_name": "bob/rocket"}}}),
		pull(11, obj{"state": "closed", "closed_at": day(14)}),
	})
	p.Set(ghRepo+"/pulls/8", merged(eight, obj{"merged_by": ghUser(2, "octo-bob"), "merge_commit_sha": p.merge}))
	p.Set(ghRepo+"/pulls/9", merged(nine, obj{"merged_by": ghUser(2, "octo-bob"), "merge_commit_sha": p.squash}))
	p.Set(ghRepo+"/issues/11", obj{"number": 11, "closed_by": ghUser(2, "octo-bob")})
	p.Set(ghRepo+"/labels", []obj{{"name": "bug", "color": "d73a4a"}})
}

func (p *pullProject) gitlab() {
	pull := func(n int, extra obj) obj {
		return merged(obj{
			"iid": n, "title": fmt.Sprintf("Change %d", n), "description": "Fixes #3", "state": "opened", "author": glUser(1, "octo-alice"),
			"created_at": day(n), "updated_at": day(n + 1), "web_url": fmt.Sprintf("%s/octo/rocket/-/merge_requests/%d", p.URL, n),
			"source_branch": fmt.Sprintf("feature-%d", n), "target_branch": "main", "sha": p.heads[n], "source_project_id": 5, "target_project_id": 5,
		}, extra)
	}
	eight := pull(8, obj{"state": "merged", "merged_at": day(12), "merge_commit_sha": p.merge, "merge_user": glUser(2, "octo-bob")})
	nine := pull(9, obj{"state": "merged", "merged_at": day(13), "squash_commit_sha": p.squash, "merge_user": glUser(2, "octo-bob")})
	p.Set(glRepo+"/merge_requests", []obj{
		pull(7, obj{"draft": true, "labels": []string{"bug"}}), eight, nine,
		pull(10, obj{"source_branch": "main", "source_project_id": 6}),
		pull(11, obj{"state": "closed", "closed_at": day(14), "closed_by": glUser(2, "octo-bob")}),
	})
	p.Set(glRepo+"/merge_requests/8", merged(eight, obj{"diff_refs": obj{"base_sha": p.root}}))
	p.Set(glRepo+"/merge_requests/9", merged(nine, obj{"diff_refs": obj{"base_sha": p.root}}))
	p.Set(glRepo+"/labels", []obj{{"name": "bug", "color": "#d73a4a"}})
	p.Set(glRepo+"/issues", []obj{{"iid": 41, "title": "Last", "state": "opened", "created_at": day(15), "updated_at": day(15)}})
}

const pullRows = `SELECT p.number, p.title, p.state, p.is_draft, p.head_branch, p.head_repo_id IS NOT NULL, p.head_repo_label, a.login, p.author_id = ghost_user_id(),
	COALESCE(to_char(COALESCE(p.merged_at, p.closed_at) AT TIME ZONE 'UTC', 'MM-DD'), '-'), COALESCE((SELECT string_agg(l.name, ',') FROM pull_labels pl JOIN labels l ON l.id = pl.label_id WHERE pl.pull_id = p.id), '-'),
	COALESCE((SELECT string_agg(e.event_type || ' by ' || split_part(e.actor_name, '@', 1) || ' ' || e.detail, ',') FROM pull_events e WHERE e.pull_id = p.id), '-')
	FROM pull_requests p JOIN imported_authors a ON a.id = p.imported_author_id WHERE p.repo_id = $1 ORDER BY p.number`

func TestImport_PullRequests(t *testing.T) {
	for _, provider := range []string{model.ImportProviderGitHub, model.ImportProviderGitLab} {
		t.Run(provider, func(t *testing.T) {
			ctx := context.Background()
			f := newImportFixture(t, localImports)
			src := newPullProject(t, provider)
			repo := f.importAll(t, src.FakeSource, provider, func(r *ImportRequest) { r.Issues, r.Pulls = false, true })

			fork := "bob/rocket"
			if provider == model.ImportProviderGitLab {
				fork = "unknown repository"
			}
			wantRows(t, "pulls", rows(t, f.db, pullRows, repo),
				"7 | Change 7 | open | true | feature-7 | true |  | octo-alice | true | - | bug | -",
				"8 | Change 8 | merged | false | feature-8 | true |  | octo-alice | true | 01-12 | - | merged by octo-bob 1",
				"9 | Change 9 | merged | false | feature-9 | true |  | octo-alice | true | 01-13 | - | merged by octo-bob 1",
				"10 | Change 10 | open | false | main | false | "+fork+" | octo-alice | true | - | - | -",
				"11 | Change 11 | closed | false | feature-11 | false | octo/rocket | octo-alice | true | 01-14 | - | closed by octo-bob ")
			wantRows(t, "problems", rows(t, f.db, itemRows, repo))
			wantRows(t, "closing links", rows(t, f.db, `SELECT l.pull_id FROM pull_issue_links l JOIN pull_requests p ON p.id = l.pull_id WHERE p.repo_id = $1`, repo))

			code := NewCodeService(f.git)
			pulls := NewPullService(store.NewPullStore(f.db), store.NewRepoStore(f.db), f.repos).WithCIDeps(code, nil, nil, nil, nil, nil)
			for _, n := range []int{7, 8, 9, 10, 11} {
				pr, err := pulls.Get(ctx, f.user, "rocket", n, nil)
				if err != nil {
					t.Fatal(err)
				}
				base, head := pr.BaseBranch, pr.HeadRef()
				if pr.State == model.PRStateMerged {
					base, head = pr.MergedBaseSHA, pr.MergedHeadSHA
				}
				commits, err := code.PullCommits(ctx, FullViewOf(f.user, "rocket"), base, head)
				if err != nil || len(commits) != 1 {
					t.Errorf("#%d: %d commits, %v", n, len(commits), err)
				}
				diff, err := code.GetPullDiff(ctx, FullViewOf(f.user, "rocket"), base, head)
				if err != nil || len(diff.Files) != 1 || diff.Files[0].NewPath != strconv.Itoa(n)+".txt" {
					t.Errorf("#%d: files %+v, %v", n, diff, err)
				}
			}
			if head := code.RefHash(ctx, FullViewOf(f.user, "rocket"), PullHeadRef(50)); head != "" {
				t.Error("the head of a pull request above the floor is still here")
			}
			wantRows(t, "merge commits", rows(t, f.db, `SELECT merged_commit_sha FROM pull_requests WHERE repo_id = $1 AND state = 'merged' ORDER BY number`, repo),
				src.merge, src.squash)

			if _, err := pulls.SetState(ctx, f.user, "rocket", 11, model.PRStateOpen, f.userID); !errors.Is(err, ErrPullHeadGone) {
				t.Errorf("reopening one without its branch: %v", err)
			}
			local := openLocal(t, f)
			setRef(t, local.Storer, "refs/heads/feature-7", plumbing.NewHash(src.heads[9]))
			if diff, err := code.GetPullDiff(ctx, FullViewOf(f.user, "rocket"), "main", "feature-7"); err != nil || len(diff.Files) != 1 || diff.Files[0].NewPath != "9.txt" {
				t.Errorf("after a push: %+v, %v", diff, err)
			}
			ten, err := pulls.Get(ctx, f.user, "rocket", 10, nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := code.ThreeWayMergePullRequest(ctx, FullViewOf(f.user, "rocket"), "main", ten.HeadRef(), plumbing.NewHash(src.heads[10]),
				GitAuthor{Name: "Tester", Email: "tester@example.com"}, "Merge"); err != nil {
				t.Errorf("merging a fork's pull request: %v", err)
			}
		})
	}
}

func openLocal(t *testing.T, f *importFixture) *gogit.Repository {
	t.Helper()
	dir, err := RepoDir(f.git.ReposRoot, f.user, "rocket.git")
	if err != nil {
		t.Fatal(err)
	}
	repo, err := gogit.PlainOpen(dir)
	if err != nil {
		t.Fatal(err)
	}
	return repo
}

func TestImport_PullHeadsCountTowardThePackLimit(t *testing.T) {
	f := newImportFixture(t, localImports)
	f.git.MaxPackBytes = 64 << 10
	f.boot(t)
	src := newPullProject(t, model.ImportProviderGitHub)
	noise := make([]byte, 128<<10)
	if _, err := rand.Read(noise); err != nil {
		t.Fatal(err)
	}
	repo := src.open(t)
	client := testutil.NewPushClient(t, repo)
	big := client.Commit(plumbing.NewHash(src.root), map[string]string{"big": hex.EncodeToString(noise)}, "big")
	if err := packfile.UpdateObjectStorage(repo.Storer, bytes.NewReader(client.Pack())); err != nil {
		t.Fatal(err)
	}
	setRef(t, repo.Storer, "refs/pull/10/head", big)
	for _, pulls := range []bool{false, true} {
		job := f.start(t, src.FakeSource, model.ImportProviderGitHub, func(r *ImportRequest) {
			r.Pulls, r.Name = pulls, fmt.Sprintf("rocket-%v", pulls)
		})
		if got := f.finish(t, job.ID); (got.Status == ImportFailed) != pulls {
			t.Errorf("with pull requests %v: %s %s", pulls, got.Status, got.Error)
		}
	}
}

func TestImport_AMovedBranchKeepsThePullRequestsOwnHead(t *testing.T) {
	f := newImportFixture(t, localImports)
	src := newPullProject(t, model.ImportProviderGitHub)
	setRef(t, src.open(t).Storer, "refs/heads/feature-11", plumbing.NewHash(src.heads[9]))
	repo := f.importAll(t, src.FakeSource, model.ImportProviderGitHub, func(r *ImportRequest) { r.Pulls = true })
	got := rows(t, f.db, `SELECT head_repo_id IS NULL, head_sha FROM pull_requests WHERE repo_id = $1 AND number = 11`, repo)
	if want := []string{"true | " + src.heads[11]}; !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

func TestImport_LFSObjectsOfAForksPullRequest(t *testing.T) {
	f := newImportFixture(t, localImports)
	src := newPullProject(t, model.ImportProviderGitHub)
	content := []byte("a large file")
	sum := sha256.Sum256(content)
	oid := hex.EncodeToString(sum[:])
	repo := src.open(t)
	client := testutil.NewPushClient(t, repo)
	pointer := fmt.Sprintf("version https://git-lfs.github.com/spec/v1\noid sha256:%s\nsize %d\n", oid, len(content))
	head := client.Commit(plumbing.NewHash(src.root), map[string]string{"big.bin": pointer}, "big file")
	if err := packfile.UpdateObjectStorage(repo.Storer, bytes.NewReader(client.Pack())); err != nil {
		t.Fatal(err)
	}
	setRef(t, repo.Storer, "refs/pull/10/head", head)
	src.Handle("/octo/rocket.git/info/lfs/objects/batch", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(obj{"objects": []obj{{"oid": oid, "size": len(content), "actions": obj{"download": obj{"href": src.URL + "/lfs/" + oid}}}}})
	}))
	broken := true
	src.Handle("/lfs/", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if broken {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write(content)
	}))
	backend, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	links := `SELECT COUNT(*) FROM lfs_objects WHERE repo_id = $1`
	for _, want := range []string{"0", "1"} {
		f.boot(t)
		f.imports.WithLFS(NewLFSService(store.NewLFSStore(f.db), f.repos, store.NewUserStore(f.db), nil,
			config.LFSConfig{Enabled: true, MaxObjectBytes: 1 << 20}, "secret", "http://localhost").WithBackend(backend))
		id := f.importAll(t, src.FakeSource, model.ImportProviderGitHub, func(r *ImportRequest) { r.Pulls, r.Name = true, "lfs-"+want })
		wantRows(t, "objects", rows(t, f.db, links, id), want)
		if problems := rows(t, f.db, itemRows, id); (len(problems) == 1) != broken {
			t.Errorf("problems: %v", problems)
		}
		broken = false
	}
}

func TestImport_AFileOverTheObjectLimit(t *testing.T) {
	f := newImportFixture(t, localImports)
	f.git.MaxObjectBytes = 64 << 10
	f.boot(t)
	src := newPullProject(t, model.ImportProviderGitHub)
	repo := src.open(t)
	client := testutil.NewPushClient(t, repo)
	big := client.Commit(plumbing.NewHash(src.root), map[string]string{"big": strings.Repeat("0", 64<<10+1)}, "big")
	if err := packfile.UpdateObjectStorage(repo.Storer, bytes.NewReader(client.Pack())); err != nil {
		t.Fatal(err)
	}
	setRef(t, repo.Storer, "refs/heads/big", big)
	got := f.finish(t, f.start(t, src.FakeSource, model.ImportProviderGitHub, func(*ImportRequest) {}).ID)
	const want = "The repository holds a file larger than this instance's limit of 64 KiB for one file. An administrator can raise git.max_object_bytes."
	if got.Status != ImportFailed || got.Error != want {
		t.Errorf("import = %s %q, want %q", got.Status, got.Error, want)
	}
}

func TestImport_AnOpenPullRequestNeedsABranchAsBase(t *testing.T) {
	for _, provider := range []string{model.ImportProviderGitHub, model.ImportProviderGitLab} {
		t.Run(provider, func(t *testing.T) {
			f := newImportFixture(t, localImports)
			src := newPullProject(t, provider)
			source := src.open(t)
			setRef(t, source.Storer, "refs/heads/"+src.root, plumbing.NewHash(src.root))
			setRef(t, source.Storer, "refs/tags/v1", plumbing.NewHash(src.root))
			pull := func(n int, base string, extra obj) obj {
				if provider == model.ImportProviderGitLab {
					return merged(obj{"iid": n, "title": fmt.Sprintf("Change %d", n), "state": "opened", "author": glUser(1, "octo-alice"), "created_at": day(n), "updated_at": day(n),
						"source_branch": "feature-7", "target_branch": base, "sha": src.heads[7], "source_project_id": 5, "target_project_id": 5}, extra)
				}
				return merged(obj{"number": n, "title": fmt.Sprintf("Change %d", n), "state": "open", "user": ghUser(1, "octo-alice"), "created_at": day(n), "updated_at": day(n),
					"head": obj{"ref": "feature-7", "sha": src.heads[7], "repo": obj{"full_name": "octo/rocket"}}, "base": obj{"ref": base, "sha": src.root}}, extra)
			}
			path := ghRepo + "/pulls"
			if provider == model.ImportProviderGitLab {
				path = glRepo + "/merge_requests"
			}
			// go-git calls this name valid, but never reads it from disk: the joiners are ignored by some file systems.
			unstorable := strings.ReplaceAll("~.~.~", "~", string(rune(0x200c)))
			src.Set(path, []obj{
				pull(7, "main", nil), pull(8, "gone", nil), pull(9, "v1", nil), pull(10, src.root, nil), pull(11, "refs/heads/main", nil),
				pull(12, "gone", obj{"state": "closed", "closed_at": day(12)}), pull(13, unstorable, nil),
			})

			repo := f.importAll(t, src.FakeSource, provider, func(r *ImportRequest) { r.Issues, r.Pulls = false, true })

			wantRows(t, "pulls", rows(t, f.db, `SELECT number, state, base_branch FROM pull_requests WHERE repo_id = $1 ORDER BY number`, repo), "7 | open | main", "12 | closed | gone")
			const reason = " | problem | It is open, and its base isn't a branch here."
			wantRows(t, "problems", rows(t, f.db, `SELECT source_key, state, reason FROM import_items WHERE repo_id = $1 AND kind = 'pull' AND state <> 'done' ORDER BY source_key::int`, repo),
				"8"+reason, "9"+reason, "10"+reason, "11"+reason, "13"+reason)
		})
	}
}
