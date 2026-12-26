package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type discussionProject struct {
	*testutil.FakeSource
	discussions []obj
	comments    map[int][]obj
	refuse      atomic.Value
}

func ghActor(id int, login string) obj {
	return obj{"__typename": "User", "databaseId": id, "login": login}
}

func connection(nodes []obj, after string, size int) obj {
	from, _ := strconv.Atoi(after)
	to := min(from+size, len(nodes))
	return obj{"pageInfo": obj{"hasNextPage": to < len(nodes), "endCursor": strconv.Itoa(to)}, "nodes": nodes[from:to]}
}

func (p *discussionProject) serve(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Query     string
		Variables struct {
			After, ID string
			Number    int
		}
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if part, _ := p.refuse.Load().(string); part != "" && strings.Contains(in.Query, part) {
		_, _ = w.Write([]byte(`{"data":null,"errors":[{"type":"FORBIDDEN"}]}`))
		return
	}
	shown := func(c obj) obj {
		under, _ := c["under"].([]obj)
		return merged(c, obj{"replies": connection(under, "", 1)})
	}
	repository := obj{}
	data := obj{"repository": repository}
	switch {
	case strings.Contains(in.Query, "pinnedIssues"):
		repository["pinnedIssues"] = obj{"nodes": []obj{{"issue": obj{"number": 5}}}}
	case strings.Contains(in.Query, "direction:DESC"):
		if n := len(p.discussions); n > 0 {
			repository["discussions"] = obj{"nodes": p.discussions[n-1:]}
		}
	case strings.Contains(in.Query, "discussions("):
		repository["discussions"] = connection(p.discussions, in.Variables.After, 2)
	case strings.Contains(in.Query, "discussion("):
		var comments []obj
		for _, c := range p.comments[in.Variables.Number] {
			comments = append(comments, shown(c))
		}
		repository["discussion"] = obj{"comments": connection(comments, in.Variables.After, 2)}
	case strings.Contains(in.Query, "node("):
		for _, list := range p.comments {
			for _, c := range list {
				if c["id"] == in.Variables.ID {
					data = obj{"node": obj{"replies": connection(c["under"].([]obj), in.Variables.After, 1)}}
				}
			}
		}
	}
	_ = json.NewEncoder(w).Encode(obj{"data": data})
}

func newDiscussionProject(t *testing.T) *discussionProject {
	t.Helper()
	p := &discussionProject{FakeSource: githubThings(t)}
	web := p.URL + "/octo/rocket/discussions/"
	discussion := func(n int, category string, answerable bool, extra obj) obj {
		return merged(obj{
			"id": fmt.Sprintf("D_%d", n), "number": n, "title": fmt.Sprintf("Discussion %d", n), "body": "", "url": web + strconv.Itoa(n), "createdAt": day(n), "updatedAt": day(n + 1),
			"category": obj{"name": category, "isAnswerable": answerable}, "author": ghActor(1, "octo-alice"), "isAnswered": nil,
		}, extra)
	}
	comment := func(id, body string, extra obj) obj {
		return merged(obj{"id": id, "body": body, "url": web + "8#" + id, "createdAt": day(12), "updatedAt": day(13), "author": ghActor(2, "octo-bob")}, extra)
	}
	gone := obj{"deletedAt": day(14), "author": nil, "body": ""}
	p.discussions = []obj{
		discussion(8, "q&a", true, obj{"body": "See " + web + "9 and " + p.URL + "/octo/rocket/issues/3", "isAnswered": true, "closed": true, "labels": obj{"nodes": []obj{{"name": "bug"}}}}),
		discussion(9, "Polls", false, obj{"closed": true, "poll": obj{"question": "Tabs?"}, "author": nil}),
		discussion(10, "How do I", true, obj{"closed": true, "isAnswered": true, "author": obj{"__typename": "Bot", "databaseId": 9, "login": "octo-app"}}),
		discussion(13, "IDEAS", false, obj{"locked": true}),
		discussion(43, "General", false, obj{"createdAt": day(21), "updatedAt": day(21)}),
		discussion(44, "General", false, obj{"createdAt": "2999-01-01T10:00:00Z"}),
	}
	p.comments = map[int][]obj{
		8: {
			comment("c1", "First", obj{"under": []obj{comment("r1", "Nested", nil), comment("r2", "The answer", obj{"isAnswer": true}), comment("r3", "Thanks", obj{"author": ghActor(1, "octo-alice")})}}),
			comment("c2", "Second", nil), comment("c3", "Third", nil),
		},
		10: {
			comment("d1", "", gone), comment("d2", "", merged(gone, obj{"under": []obj{comment("d3", "Still here", nil)}})),
			comment("h1", "Rude", obj{"isMinimized": true}), comment("h2", "Rude too", obj{"isMinimized": true, "under": []obj{comment("h3", "Be nice", nil)}}),
			comment("h4", "The hidden answer", obj{"isMinimized": true, "isAnswer": true}),
			comment("late", "Later", obj{"createdAt": "2999-01-01T10:00:00Z"}),
		},
	}
	p.Handle("/api/graphql", http.HandlerFunc(p.serve))
	return p
}

func onlyDiscussions(r *ImportRequest) { r.Issues, r.Discussions = false, true }

const (
	discussionRows = `SELECT d.number, d.title, c.name, d.is_locked, d.is_answered, d.author_name, d.author_id = ghost_user_id(),
		to_char(d.created_at AT TIME ZONE 'UTC', 'MM-DD'), to_char(d.updated_at AT TIME ZONE 'UTC', 'MM-DD'),
		COALESCE((SELECT string_agg(l.name, ',' ORDER BY l.name) FROM discussion_labels dl JOIN labels l ON l.id = dl.label_id WHERE dl.discussion_id = d.id), '-')
		FROM discussions d JOIN discussion_categories c ON c.id = d.category_id WHERE d.repo_id = $1 ORDER BY d.number`
	replyRows = `SELECT d.number, r.body, split_part(r.author_name, '@', 1), COALESCE(p.body, '-'), r.is_answer, COALESCE(d.answer_id = r.id, FALSE), to_char(r.created_at AT TIME ZONE 'UTC', 'MM-DD')
		FROM discussion_replies r JOIN discussions d ON d.id = r.discussion_id LEFT JOIN discussion_replies p ON p.id = r.parent_id WHERE d.repo_id = $1 ORDER BY d.number, r.id`
)

func TestImport_DiscussionsFromGitHub(t *testing.T) {
	f := newImportFixture(t, localImports)
	src := newDiscussionProject(t)
	host := strings.TrimPrefix(src.URL, "http://")
	repo := f.importAll(t, src.FakeSource, model.ImportProviderGitHub, onlyDiscussions)
	wantRows(t, "discussions", rows(t, f.db, discussionRows, repo),
		"8 | Discussion 8 | Q&A | false | true | octo-alice@"+host+" | true | 01-08 | 01-09 | bug",
		"9 | Discussion 9 | General | true | false | ghost@"+host+" | true | 01-09 | 01-10 | Polls",
		"10 | Discussion 10 | Q&A | false | true | octo-app[bot]@"+host+" | true | 01-10 | 01-11 | How do I",
		"13 | Discussion 13 | Ideas | true | false | octo-alice@"+host+" | true | 01-13 | 01-14 | -",
		"43 | Discussion 43 | General | false | false | octo-alice@"+host+" | true | 01-21 | 01-21 | -")
	wantRows(t, "replies", rows(t, f.db, replyRows, repo),
		"8 | First | octo-bob | - | false | false | 01-12", "8 | Nested | octo-bob | First | false | false | 01-12",
		"8 | The answer | octo-bob | - | true | true | 01-12", "8 | Thanks | octo-alice | First | false | false | 01-12",
		"8 | Second | octo-bob | - | false | false | 01-12", "8 | Third | octo-bob | - | false | false | 01-12",
		"10 | *This comment was deleted.* | ghost | - | false | false | 01-12",
		"10 | Still here | octo-bob | *This comment was deleted.* | false | false | 01-12",
		"10 | *This comment was hidden at the source.* | ghost | - | false | false | 01-12",
		"10 | Be nice | octo-bob | *This comment was hidden at the source.* | false | false | 01-12",
		"10 | *This comment was hidden at the source.* | ghost | - | true | true | 01-12")
	wantRows(t, "body", rows(t, f.db, `SELECT body FROM discussions WHERE repo_id = $1 AND number = 8`, repo),
		"See [#9](/"+f.user+"/rocket/discussions/9) and "+src.URL+"/octo/rocket/issues/3")
	wantRows(t, "left out", rows(t, f.db, itemRows, repo), "poll | 9 | left_out | "+importPollLeft, "reply | h1 | left_out | "+importHiddenReply,
		"reply | hidden:h2 | left_out | "+importHiddenReply, "reply | hidden:h4 | left_out | "+importHiddenReply)

	d := &model.Discussion{RepoID: repo, AuthorID: f.userID, AuthorName: f.user, Title: "Ours"}
	if err := f.db.QueryRow(`SELECT id FROM discussion_categories WHERE name = 'General'`).Scan(&d.CategoryID); err != nil {
		t.Fatal(err)
	}
	discussions := store.NewDiscussionStore(f.db)
	n, err := discussions.NextNumber(context.Background(), repo)
	if err != nil || n != 45 {
		t.Errorf("the next discussion is %d, %v; want 45", n, err)
	}
	for author, want := range map[string]int{"ghost": 5, "octo-alice@" + host: 3, "octo-alice": 0} {
		total := 0
		for _, state := range []string{"open", "answered", "closed"} {
			_, n, err := discussions.ListPage(context.Background(), repo, store.DiscussionListFilter{State: state, AuthorName: author, Limit: 10})
			if err != nil {
				t.Fatal(err)
			}
			total += n
		}
		if total != want {
			t.Errorf("author:%s finds %d, want %d", author, total, want)
		}
	}
}

func TestImport_ARepositoryWithoutDiscussions(t *testing.T) {
	f := newImportFixture(t, localImports)
	src := newDiscussionProject(t)
	src.discussions = nil
	repo := f.importAll(t, src.FakeSource, model.ImportProviderGitHub, onlyDiscussions)
	wantRows(t, "discussions", rows(t, f.db, discussionRows, repo))
	wantRows(t, "problems", rows(t, f.db, itemRows, repo))
}

func TestImport_ARetryBringsTheMissingReplies(t *testing.T) {
	f := newImportFixture(t, localImports)
	src := newDiscussionProject(t)
	complete := f.importAll(t, src.FakeSource, model.ImportProviderGitHub, func(r *ImportRequest) { onlyDiscussions(r); r.Name = "complete" })
	for _, tc := range []struct{ name, refuse, problem string }{
		{"list", "discussions(first:50", "discussion | * | GitHub refused to list them. Check what the token may read."},
		{"nested", "node(", "talk | discussion:8 | Its comments couldn't be read."},
	} {
		src.refuse.Store(tc.refuse)
		job := f.finish(t, f.start(t, src.FakeSource, model.ImportProviderGitHub, func(r *ImportRequest) { onlyDiscussions(r); r.Name = tc.name }).ID)
		wantRows(t, tc.name, rows(t, f.db, `SELECT kind, source_key, reason FROM import_items WHERE repo_id = $1 AND state = 'problem'`, *job.RepoID), tc.problem)
		src.refuse.Store("")
		for range 2 {
			if ok, _ := f.imports.CanRetry(context.Background(), job, f.userID); ok {
				job = f.retry(t, job.ID, RetryRequest{AuthToken: "s3cret"})
			}
		}
		for _, q := range []string{discussionRows, replyRows, itemRows} {
			got := rows(t, f.db, q, *job.RepoID)
			want := rows(t, f.db, q, complete)
			slices.Sort(got)
			slices.Sort(want)
			wantRows(t, tc.name+" after a retry", got, want...)
		}
	}
}

func TestImport_ClaimADiscussion(t *testing.T) {
	ctx := context.Background()
	f := newImportFixture(t, localImports)
	src := newDiscussionProject(t)
	bob, bobName, email := verifiedUser(t, f)
	src.Set("/api/v3/users/octo-bob", obj{"id": 2, "login": "octo-bob", "email": email})
	src.discussions[3]["author"] = ghActor(2, "octo-bob")
	repo := f.importAll(t, src.FakeSource, model.ImportProviderGitHub, func(r *ImportRequest) { onlyDiscussions(r); r.Private = false })
	before := credits(t, f, repo)
	claims := NewImportedAuthorService(store.NewImportedAuthorStore(f.db))
	list, err := claims.Contributions(ctx, bob)
	if err != nil || len(list) != 1 || list[0].Discussions != 1 || list[0].Comments != 7 {
		t.Fatalf("offers: %+v, %v", list, err)
	}
	if th := list[0].Threads; len(th) != 3 || th[0].Kind != model.ThreadKindDiscussion || th[0].Number != 13 {
		t.Errorf("threads: %+v", th)
	}
	if _, err := claims.Claim(ctx, bob, list[0].ID); err != nil {
		t.Fatal(err)
	}
	after := strings.Join(credits(t, f, repo), "\n")
	if strings.Contains(after, "octo-bob@") || strings.Count(after, bobName) != 8 {
		t.Errorf("after the claim:\n%s", after)
	}
	if _, err := claims.Undo(ctx, bob, list[0].ID); err != nil {
		t.Fatal(err)
	}
	wantRows(t, "after the undo", credits(t, f, repo), before...)
	if _, err := claims.Claim(ctx, bob, list[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.NewUserStore(f.db).DeleteWithOwnedRepos(ctx, bob, nil); err != nil {
		t.Fatal(err)
	}
	wantRows(t, "after the account's deletion", credits(t, f, repo), before...)
}

func TestImport_DiscussionsComeOnlyFromGitHub(t *testing.T) {
	f := newImportFixture(t, localImports)
	src := gitlabThings(t)
	_, err := f.imports.Start(context.Background(), f.userID, f.user, ImportRequest{
		CloneURL: src.URL + "/octo/rocket.git", AuthToken: "s3cret", Name: "rocket", Private: true, Provider: model.ImportProviderGitLab, Discussions: true,
	})
	if err != ErrImportDiscussions {
		t.Errorf("got %v", err)
	}
}

func TestImport_PrivateImagesOfADiscussionComeFromItsRenderedBody(t *testing.T) {
	const id = "0a1b2c3d-0000-4000-8000-0123456789ab"
	src := fakeProject(t, model.ImportProviderGitHub, true)
	src.Handle("/api/graphql", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(obj{"data": obj{"node": obj{"bodyHTML": `<img src="https://private-user-images.githubusercontent.com/1/2-` + id + `.png?jwt=a">`}}})
	}))
	r := testImporter(t, src.URL+"/octo/rocket", model.ImportProviderGitHub)
	c, _, ctx := testSourceClient(t, src.URL, model.ImportProviderGitHub)
	r.src = &githubSource{sourceClient: c, owner: "octo", repo: "rocket"}
	images := &imageCopier{r: r, in: importWords{nodeID: "D_1"}}
	if got, err := images.privateAddress(ctx, "https://github.com/user-attachments/assets/"+id); err != nil || got != "https://private-user-images.githubusercontent.com/1/2-"+id+".png?jwt=a" {
		t.Errorf("%q, %v", got, err)
	}
}

func TestImport_ADiscussionStaysWithinTheLimits(t *testing.T) {
	list := func(n int, item string) string {
		return "[" + strings.TrimSuffix(strings.Repeat(item+",", n), ",") + "]"
	}
	comments := func(nodes string) string {
		return `{"data":{"repository":{"discussion":{"comments":{"nodes":` + nodes + `}}}}}`
	}
	for name, tc := range map[string]struct{ comments, more string }{
		"a page longer than asked for":        {comments: comments(list(githubPageSize+1, `{}`))},
		"a nested page longer than asked for": {comments: comments(`[{"replies":{"nodes":` + list(githubPageSize+1, `{}`) + `}}]`)},
		"endless replies across comments": {
			comments: comments(list(50, `{"id":"c","replies":{"pageInfo":{"hasNextPage":true,"endCursor":"0"}}}`)),
			more:     `{"data":{"node":{"replies":{"pageInfo":{"hasNextPage":%t,"endCursor":"x"},"nodes":` + list(githubPageSize, `{}`) + `}}}}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			src := testutil.NewFakeSource(t, "s3cret")
			served := 0
			src.Handle("/api/graphql", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var in struct{ Query string }
				_ = json.NewDecoder(r.Body).Decode(&in)
				if !strings.Contains(in.Query, "node(") {
					_, _ = w.Write([]byte(tc.comments))
					return
				}
				served++
				_, _ = fmt.Fprintf(w, tc.more, served%100 != 0)
			}))
			c, _, ctx := testSourceClient(t, src.URL, model.ImportProviderGitHub)
			g := &githubSource{sourceClient: c, owner: "octo", repo: "rocket"}
			if _, err := g.discussionReplies(ctx, 8); !errors.Is(err, errSourceTooLarge) {
				t.Errorf("got %v", err)
			}
			if most := sourceMaxPerThing/githubPageSize + 100; served > most {
				t.Errorf("%d pages of replies were read, want at most %d", served, most)
			}
		})
	}
}

func TestImport_NumbersStartAboveDiscussionsLeftBehind(t *testing.T) {
	f := newImportFixture(t, localImports)
	repo := f.importAll(t, newDiscussionProject(t).FakeSource, model.ImportProviderGitHub, nil)
	wantRows(t, "floor", rows(t, f.db, `SELECT number_floor FROM repositories WHERE id = $1`, repo), "44")
}

func TestImport_ATokenWithoutDiscussionsCreatesNothing(t *testing.T) {
	f := newImportFixture(t, localImports)
	src := newDiscussionProject(t)
	src.refuse.Store("discussions(first:1,")
	job := f.finish(t, f.start(t, src.FakeSource, model.ImportProviderGitHub, onlyDiscussions).ID)
	if job.Status != ImportFailed || job.RepoID != nil || job.Error != errImportDiscussionsRefused.Error()+"." {
		t.Errorf("%s, repository %v: %s", job.Status, job.RepoID, job.Error)
	}
	f.importAll(t, src.FakeSource, model.ImportProviderGitHub, nil)
}
