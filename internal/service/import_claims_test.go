package service

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func verifiedUser(t *testing.T, f *importFixture) (id int64, name, email string) {
	t.Helper()
	id = testutil.SeedUser(t, f.db, testutil.UniqueSuffix(t))
	if err := f.db.QueryRow(`UPDATE users SET email_verified_at = NOW() WHERE id = $1 RETURNING username, email`, id).Scan(&name, &email); err != nil {
		t.Fatal(err)
	}
	return id, name, email
}

func credits(t *testing.T, f *importFixture, repo int64) []string {
	t.Helper()
	var out []string
	for _, q := range []string{
		`SELECT 'issue', number, author_id, '' FROM issues WHERE repo_id = $1 ORDER BY id`,
		`SELECT 'pull', number, author_id, '' FROM pull_requests WHERE repo_id = $1 ORDER BY id`,
		`SELECT 'release', tag_name, author_id, '' FROM releases WHERE repo_id = $1 ORDER BY id`,
		`SELECT 'comment', body, author_id, author_name FROM comments WHERE repo_id = $1 ORDER BY id`,
		`SELECT 'review', state, author_id, author_name FROM pull_reviews WHERE repo_id = $1 ORDER BY id`,
		`SELECT 'line', body, author_id, author_name FROM pull_line_comments WHERE repo_id = $1 ORDER BY id`,
		`SELECT 'thread', line, started_by_id, started_by_name FROM pull_review_threads WHERE repo_id = $1 ORDER BY id`,
		`SELECT 'discussion', number, author_id, author_name FROM discussions WHERE repo_id = $1 ORDER BY id`,
		`SELECT 'reply', r.body, r.author_id, r.author_name FROM discussion_replies r JOIN discussions d ON d.id = r.discussion_id WHERE d.repo_id = $1 ORDER BY r.id`,
		`SELECT 'issue event', e.event_type, e.actor_id, e.actor_name FROM issue_events e JOIN issues i ON i.id = e.issue_id WHERE i.repo_id = $1 ORDER BY e.id`,
		`SELECT 'pull event', e.event_type, e.actor_id, e.actor_name FROM pull_events e JOIN pull_requests p ON p.id = e.pull_id WHERE p.repo_id = $1 ORDER BY e.id`,
	} {
		out = append(out, rows(t, f.db, q, repo)...)
	}
	return out
}

func TestImport_ClaimAndUndo(t *testing.T) {
	ctx := context.Background()
	logs := &lockedBuffer{}
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	f := newImportFixture(t, localImports)
	authors := store.NewImportedAuthorStore(f.db)
	claims := NewImportedAuthorService(authors)
	bob, bobName, email := verifiedUser(t, f)
	src := newPullProject(t, model.ImportProviderGitHub)
	src.addTalk(t, model.ImportProviderGitHub)
	src.Set("/api/v3/user", ghUser(1, "octo-alice"))
	src.Set("/api/v3/users/octo-bob", obj{"id": 2, "login": "octo-bob", "email": strings.ToUpper(email)})
	issue := func(n int, extra obj) obj {
		return merged(obj{"number": n, "title": "Issue", "state": "closed", "user": ghUser(2, "octo-bob"), "closed_by": ghUser(2, "octo-bob"), "created_at": day(n), "updated_at": day(n), "closed_at": day(n)}, extra)
	}
	src.Set(ghRepo+"/issues", []obj{issue(3, nil), issue(4, obj{"user": ghUser(3, "octo-carol")}), issue(11, nil)})
	src.Set(ghRepo+"/issues/comments", []obj{})
	src.Set(ghRepo+"/releases", []obj{{"id": 1, "tag_name": "v2", "draft": true, "author": ghUser(2, "octo-bob"), "created_at": day(1)}})
	repo := f.importAll(t, src.FakeSource, model.ImportProviderGitHub, func(r *ImportRequest) { r.Pulls, r.Releases = true, true })
	before := credits(t, f, repo)

	if strings.Contains(strings.ToLower(logs.String()), strings.ToLower(email)) {
		t.Error("the address is in the log")
	}
	for _, table := range rows(t, f.db, `SELECT table_name FROM information_schema.tables WHERE table_schema = 'public' AND table_type = 'BASE TABLE' AND table_name <> 'users'`) {
		if n := rows(t, f.db, `SELECT COUNT(*) FROM "`+table+`" t WHERE lower(t::text) LIKE '%' || lower($1) || '%'`, email)[0]; n != "0" {
			t.Errorf("the address is in %s", table)
		}
	}

	mine, err := claims.Contributions(ctx, f.userID)
	if err != nil || len(mine) != 1 || mine[0].Login != "octo-alice" {
		t.Fatalf("the importer is offered %+v, %v", mine, err)
	}
	offer := int64(0)
	if err := f.db.QueryRow(`SELECT id FROM imported_authors WHERE repo_id = $1 AND offered_to = $2`, repo, bob).Scan(&offer); err != nil {
		t.Fatal(err)
	}
	unseen := func(when string) {
		t.Helper()
		if list, err := claims.Contributions(ctx, bob); err != nil || len(list) != 0 {
			t.Errorf("%s: offered %+v, %v", when, list, err)
		}
		for name, change := range map[string]func(context.Context, int64, int64) (model.ImportedAuthor, error){"claim": claims.Claim, "dismiss": claims.Dismiss, "undo": claims.Undo} {
			if _, err := change(ctx, bob, offer); !errors.Is(err, ErrImportedNameNotOffered) {
				t.Errorf("%s: %s: %v", when, name, err)
			}
		}
	}
	unseen("in a private repository")
	testutil.Exec(t, f.db, `UPDATE repositories SET private = FALSE WHERE id = $1`, repo)
	testutil.Exec(t, f.db, `UPDATE issues SET visibility = 'private', title = 'Secret' WHERE repo_id = $1 AND number = 11`, repo)
	if _, err := claims.Claim(ctx, f.userID, offer); !errors.Is(err, ErrImportedNameNotOffered) {
		t.Errorf("a claim by someone else: %v", err)
	}
	list, err := claims.Contributions(ctx, bob)
	if err != nil || len(list) != 1 || list[0].Claimed || list[0].Issues != 2 || list[0].Releases != 1 || list[0].Reviews != 1 || list[0].Comments != 4 {
		t.Fatalf("offers: %+v, %v", list, err)
	}
	if slices.ContainsFunc(list[0].Threads, func(th model.ImportedThread) bool { return th.Title == "Secret" }) || len(list[0].Threads) == 0 {
		t.Errorf("threads: %+v", list[0].Threads)
	}
	if names, err := claims.OfferedNames(ctx, repo, bob); err != nil || len(names) != 1 || !strings.HasPrefix(names[0], "octo-bob@") {
		t.Errorf("offered names %v, %v", names, err)
	}

	if got, err := claims.Claim(ctx, bob, offer); err != nil || got.Repository != f.user+"/rocket" {
		t.Fatalf("claim: %+v, %v", got, err)
	}
	after := credits(t, f, repo)
	if joined := strings.Join(after, "\n"); strings.Contains(joined, "octo-bob@") || strings.Count(joined, bobName) != 12 {
		t.Errorf("after the claim:\n%s", joined)
	}
	if changed := slices.DeleteFunc(slices.Clone(after), func(s string) bool { return slices.Contains(before, s) }); len(changed) != 15 {
		t.Errorf("%d rows changed: %v", len(changed), changed)
	}
	if _, err := claims.Claim(ctx, bob, offer); !errors.Is(err, ErrImportedNameNotOffered) {
		t.Errorf("a second claim: %v", err)
	}
	var exported []store.ExportImportedName
	if err := store.NewExportStore(f.db).EachImportedName(ctx, bob, func(n store.ExportImportedName) error { exported = append(exported, n); return nil }); err != nil || len(exported) != 1 || exported[0].Login != "octo-bob" {
		t.Errorf("export %+v, %v", exported, err)
	}

	if _, err := claims.Undo(ctx, bob, offer); err != nil {
		t.Fatal(err)
	}
	wantRows(t, "after the undo", credits(t, f, repo), before...)

	if _, err := claims.Claim(ctx, bob, offer); err != nil {
		t.Fatal(err)
	}
	if _, err := store.NewUserStore(f.db).DeleteWithOwnedRepos(ctx, bob, nil); err != nil {
		t.Fatal(err)
	}
	wantRows(t, "after the account's deletion", credits(t, f, repo), before...)

	if _, err := claims.Dismiss(ctx, f.userID, mine[0].ID); err != nil {
		t.Fatal(err)
	}
	if list, err := claims.Contributions(ctx, f.userID); err != nil || len(list) != 0 {
		t.Errorf("after a dismissal: %+v, %v", list, err)
	}
	if _, err := claims.Claim(ctx, f.userID, mine[0].ID); !errors.Is(err, ErrImportedNameNotOffered) {
		t.Errorf("a dismissed name: %v", err)
	}
}

func TestImport_AClaimLeavesTheClaimersOwnReview(t *testing.T) {
	ctx := context.Background()
	f := newImportFixture(t, localImports)
	src := newPullProject(t, model.ImportProviderGitHub)
	src.addTalk(t, model.ImportProviderGitHub)
	bob, bobName, email := verifiedUser(t, f)
	src.Set("/api/v3/users/octo-bob", obj{"id": 2, "login": "octo-bob", "email": email})
	repo := f.importAll(t, src.FakeSource, model.ImportProviderGitHub, func(r *ImportRequest) { r.Private, r.Issues, r.Pulls = false, false, true })
	var pull, offer int64
	if err := f.db.QueryRow(`SELECT p.id, a.id FROM pull_requests p JOIN imported_authors a ON a.repo_id = p.repo_id AND a.offered_to = $2 WHERE p.repo_id = $1 AND p.number = 7`, repo, bob).Scan(&pull, &offer); err != nil {
		t.Fatal(err)
	}
	if err := store.NewPullReviewStore(f.db).Upsert(ctx, &model.PullReview{PullID: pull, RepoID: repo, AuthorID: bob, AuthorName: bobName, State: model.PRReviewChangesRequested, Body: "mine"}); err != nil {
		t.Fatal(err)
	}
	reviews := `SELECT author_name LIKE '%@%', state, body FROM pull_reviews WHERE repo_id = $1 AND author_name NOT LIKE 'octo-carol%' ORDER BY id`
	before := rows(t, f.db, reviews, repo)
	claims := NewImportedAuthorService(store.NewImportedAuthorStore(f.db))
	if _, err := claims.Claim(ctx, bob, offer); err != nil {
		t.Fatal(err)
	}
	wantRows(t, "after the claim", rows(t, f.db, reviews, repo), before...)
	if _, err := claims.Undo(ctx, bob, offer); err != nil {
		t.Fatal(err)
	}
	wantRows(t, "after the undo", rows(t, f.db, reviews, repo), before...)
}

func TestImport_WhoIsOfferedAName(t *testing.T) {
	f := newImportFixture(t, localImports)
	src := fakeProject(t, model.ImportProviderGitLab, false)
	extra := "Extra." + testutil.UniqueSuffix(t) + "@example.test"
	var issues []obj
	want := map[string]string{}
	person := func(login, address string, id int64, offered bool) {
		n := 100 + len(issues)
		issues = append(issues, obj{"iid": n % 40, "title": login, "state": "opened", "author": glUser(n, login), "created_at": day(5), "updated_at": day(5)})
		src.Set("/api/v4/users/"+rows(t, f.db, `SELECT $1::int`, n)[0], obj{"id": n, "username": login, "public_email": address, "commit_email": address})
		want[login] = "0"
		if offered {
			want[login] = rows(t, f.db, `SELECT $1::bigint`, id)[0]
		}
	}
	id, _, email := verifiedUser(t, f)
	person("primary", " "+strings.ToUpper(email)+" ", id, true)
	id, _, _ = verifiedUser(t, f)
	testutil.Exec(t, f.db, `INSERT INTO user_emails (user_id, email, verified_at) VALUES ($1, $2, NOW())`, id, extra)
	person("additional", strings.ToLower(extra), id, true)
	id, _, email = verifiedUser(t, f)
	testutil.Exec(t, f.db, `UPDATE users SET email_verified_at = NULL WHERE id = $1`, id)
	person("unverified", email, id, false)
	testutil.Exec(t, f.db, `INSERT INTO user_emails (user_id, email) VALUES ($1, $2)`, id, "more."+extra)
	person("unverified-additional", "more."+extra, id, false)
	id, _, email = verifiedUser(t, f)
	testutil.Exec(t, f.db, `UPDATE users SET suspended_at = NOW() WHERE id = $1`, id)
	person("suspended", email, id, false)
	person("silent", "", 0, false)
	issues = append(issues, obj{"iid": 39, "title": "nobody", "state": "opened", "created_at": day(5), "updated_at": day(5)})
	src.Set(glRepo+"/issues", issues)
	for _, i := range issues {
		src.Set(glRepo+"/issues/"+rows(t, f.db, `SELECT $1::int`, i["iid"])[0]+"/notes", []obj{})
	}
	want["ghost"] = "0"
	repo := f.importAll(t, src, model.ImportProviderGitLab, nil)
	for _, row := range rows(t, f.db, `SELECT login, COALESCE(offered_to, 0) FROM imported_authors WHERE repo_id = $1`, repo) {
		login, got, _ := strings.Cut(row, " | ")
		if got != want[login] {
			t.Errorf("%s is offered to %s, want %s", login, got, want[login])
		}
		delete(want, login)
	}
	if len(want) != 0 {
		t.Errorf("not imported: %v", want)
	}
}

func TestImport_AReusedLoginIsNotOffered(t *testing.T) {
	f := newImportFixture(t, localImports)
	src := githubThings(t)
	_, _, email := verifiedUser(t, f)
	src.Set("/api/v3/users/octo-bob", obj{"id": 999, "login": "octo-bob", "email": email})
	repo := f.importAll(t, src, model.ImportProviderGitHub, nil)
	wantRows(t, "offers", rows(t, f.db, `SELECT login FROM imported_authors WHERE repo_id = $1 AND offered_to IS NOT NULL`, repo))
}
