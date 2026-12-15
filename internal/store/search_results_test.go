package store_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestSearchOrgs(t *testing.T) {
	db := openTestDB(t)
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	suffix := testutil.UniqueSuffix(t)
	prefix := "srch" + strings.ReplaceAll(suffix, "_", "x")

	insert := func(name, display string) int64 {
		t.Helper()
		var id int64
		if err := db.QueryRowContext(ctx,
			`INSERT INTO organizations (name, display_name) VALUES ($1, $2) RETURNING id`, name, display,
		).Scan(&id); err != nil {
			t.Fatalf("insert org %s: %v", name, err)
		}
		t.Cleanup(func() { testutil.Exec(t, db, `DELETE FROM organizations WHERE id = $1`, id) })
		return id
	}
	byName := insert(prefix+"-software", "Plain")
	byDisplay := insert("other_"+suffix, "Zebra "+prefix)
	insert("unrelated_"+suffix, "Nothing")

	search := store.NewSearchStore(db)
	got, err := search.SearchOrgs(ctx, prefix[:len(prefix)-1], store.SearchOpts{Limit: 20})
	if err != nil {
		t.Fatalf("SearchOrgs: %v", err)
	}
	if len(got) != 1 || got[0].ID != byName {
		t.Errorf("by name prefix: got %+v, want only org %d", got, byName)
	}

	got, err = search.SearchOrgs(ctx, "zebra "+prefix, store.SearchOpts{Limit: 20})
	if err != nil || len(got) != 1 || got[0].ID != byDisplay {
		t.Errorf("by display name: got %+v, err %v, want only org %d", got, err, byDisplay)
	}

	for _, q := range []string{"%", "_", prefix[:3] + "%"} {
		if got, err := search.SearchOrgs(ctx, q, store.SearchOpts{Limit: 20}); err != nil || len(got) != 0 {
			t.Errorf("q=%q: got %d orgs, err %v; want none", q, len(got), err)
		}
	}
}

// Users and orgs match by LIKE prefix, not by tsquery, so a leading stop word is part of the query rather than dropped
// the way searchTSQuery drops it.
func TestSearchUsersAndOrgs_KeepStopWordsInMixedQueries(t *testing.T) {
	db := openTestDB(t)
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	suffix := testutil.UniqueSuffix(t)
	word := "trk" + strings.ReplaceAll(suffix, "_", "x")

	userID := testutil.SeedUser(t, db, word)
	t.Cleanup(func() { testutil.DeleteUsers(t, db, userID) })
	var username string
	if err := db.QueryRowContext(ctx, `SELECT username FROM users WHERE id = $1`, userID).Scan(&username); err != nil {
		t.Fatal(err)
	}
	var withStopWord, byName int64
	for _, o := range []struct {
		dest          *int64
		name, display string
	}{
		{&withStopWord, "club_" + suffix, "A " + word + " Club"},
		{&byName, word + "-labs", "Plain"},
	} {
		if err := db.QueryRowContext(ctx,
			`INSERT INTO organizations (name, display_name) VALUES ($1, $2) RETURNING id`, o.name, o.display,
		).Scan(o.dest); err != nil {
			t.Fatal(err)
		}
		id := *o.dest
		t.Cleanup(func() { testutil.Exec(t, db, `DELETE FROM organizations WHERE id = $1`, id) })
	}

	search := store.NewSearchStore(db)
	opts := store.SearchOpts{Limit: 20}
	mixed := "a " + word

	orgs, err := search.SearchOrgs(ctx, mixed, opts)
	if err != nil || len(orgs) != 1 || orgs[0].ID != withStopWord {
		t.Errorf("SearchOrgs(%q) = %+v, err %v; want only org %d", mixed, orgs, err, withStopWord)
	}
	if n, err := search.CountOrgs(ctx, mixed); err != nil || n != 1 {
		t.Errorf("CountOrgs(%q) = %d, err %v; want 1", mixed, n, err)
	}
	if orgs, err = search.SearchOrgs(ctx, word, opts); err != nil || len(orgs) != 1 || orgs[0].ID != byName {
		t.Errorf("SearchOrgs(%q) = %+v, err %v; want only org %d", word, orgs, err, byName)
	}

	mixedUser := "a " + username
	users, err := search.SearchUsers(ctx, mixedUser, opts)
	if err != nil || len(users) != 0 {
		t.Errorf("SearchUsers(%q) = %+v, err %v; want none, the stop word is not dropped", mixedUser, users, err)
	}
	if n, err := search.CountUsers(ctx, mixedUser); err != nil || n != 0 {
		t.Errorf("CountUsers(%q) = %d, err %v; want 0", mixedUser, n, err)
	}
	users, err = search.SearchUsers(ctx, username, opts)
	if err != nil || len(users) != 1 || users[0].ID != userID {
		t.Errorf("SearchUsers(%q) = %+v, err %v; want only user %d", username, users, err, userID)
	}
}

// A result row links to /{owner}/{repo}/issues/{n}, so the store has to say which repo it is in.
func TestSearchIssuesAndPulls_CarryTheirRepo(t *testing.T) {
	db := openTestDB(t)
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	suffix := testutil.UniqueSuffix(t)
	word := "ctx" + strings.ReplaceAll(suffix, "_", "x")

	ownerName := "ctxowner_" + suffix
	ownerID := testutil.SeedUser(t, db, ownerName)
	t.Cleanup(func() { testutil.DeleteUsers(t, db, ownerID) })

	mkRepo := func(name string) int64 {
		t.Helper()
		var id int64
		if err := db.QueryRowContext(ctx,
			`INSERT INTO repositories (owner_id, owner_name, name) VALUES ($1, $2, $3) RETURNING id`,
			ownerID, ownerName, name,
		).Scan(&id); err != nil {
			t.Fatalf("insert repo %s: %v", name, err)
		}
		return id
	}
	repoA, repoB := mkRepo("alpha_"+suffix), mkRepo("beta_"+suffix)
	testutil.Exec(t, db,
		`INSERT INTO issues (repo_id, number, author_id, title, body, state, visibility) VALUES ($1, 1, $2, $3, '', 'open', 'public')`,
		repoA, ownerID, word+" in alpha")
	testutil.Exec(t, db,
		`INSERT INTO pull_requests (repo_id, number, author_id, title, body, head_branch, base_branch) VALUES ($1, 7, $2, $3, '', 'feature', 'main')`,
		repoB, ownerID, word+" in beta")

	search := store.NewSearchStore(db)
	issues, err := search.SearchIssues(ctx, word, &ownerID, store.SearchOpts{Limit: 20})
	if err != nil || len(issues) != 1 {
		t.Fatalf("SearchIssues: %d rows, err %v", len(issues), err)
	}
	if got := issues[0]; got.RepoOwner != ownerName || got.RepoName != "alpha_"+suffix || got.Visibility != "public" {
		t.Errorf("issue repo = %s/%s, visibility %q", got.RepoOwner, got.RepoName, got.Visibility)
	}

	pulls, err := search.SearchPulls(ctx, word, &ownerID, store.SearchOpts{Limit: 20})
	if err != nil || len(pulls) != 1 {
		t.Fatalf("SearchPulls: %d rows, err %v", len(pulls), err)
	}
	if got := pulls[0]; got.RepoOwner != ownerName || got.RepoName != "beta_"+suffix {
		t.Errorf("pull repo = %s/%s", got.RepoOwner, got.RepoName)
	}
}
