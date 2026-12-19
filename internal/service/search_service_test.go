package service_test

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestSearch_TypeSelectsEntityKinds(t *testing.T) {
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	suffix := testutil.UniqueSuffix(t)
	word := "srchsvc" + strings.ReplaceAll(suffix, "_", "x")

	ownerID := testutil.SeedUser(t, db, word)
	ownerName := "testuser_" + word
	var repoID int64
	if err := db.QueryRowContext(ctx,
		`INSERT INTO repositories (owner_id, owner_name, name, private) VALUES ($1, $2, $3, false) RETURNING id`,
		ownerID, ownerName, word+"repo").Scan(&repoID); err != nil {
		t.Fatalf("insert repo: %v", err)
	}
	t.Cleanup(func() { testutil.Exec(t, db, `DELETE FROM repositories WHERE id = $1`, repoID) })
	testutil.Exec(t, db,
		`INSERT INTO issues (repo_id, number, author_id, title, body, state, visibility) VALUES ($1, 1, $2, $3, '', 'open', 'public')`,
		repoID, ownerID, word+" issue")
	testutil.Exec(t, db,
		`INSERT INTO pull_requests (repo_id, number, author_id, title, body, head_branch, base_branch) VALUES ($1, 2, $2, $3, '', 'f', 'main')`,
		repoID, ownerID, word+" pull")

	svc := service.NewSearchService(store.NewSearchStore(db))

	// SearchUsers matches username prefixes, so the user query is the seeded username.
	cases := []struct {
		typ                           string
		repos, issues, pulls, userHit bool
	}{
		{"all", true, true, true, false},
		{"", true, true, true, false},
		{"repos", true, false, false, false},
		{"issues", false, true, false, false},
		{"pulls", false, false, true, false},
		{"users", false, false, false, false},
	}
	for _, c := range cases {
		t.Run("type="+c.typ, func(t *testing.T) {
			got, err := svc.Search(ctx, service.SearchParams{Query: word, Type: c.typ})
			if err != nil {
				t.Fatalf("Search: %v", err)
			}
			if got.Query != word || got.Type != c.typ {
				t.Errorf("echoed query/type = %q/%q", got.Query, got.Type)
			}
			if (len(got.Repos) > 0) != c.repos || (len(got.Issues) > 0) != c.issues ||
				(len(got.Pulls) > 0) != c.pulls || (len(got.Users) > 0) != c.userHit {
				t.Errorf("repos=%d issues=%d pulls=%d users=%d, want kinds %+v",
					len(got.Repos), len(got.Issues), len(got.Pulls), len(got.Users), c)
			}
		})
	}

	t.Run("users type matches username prefix", func(t *testing.T) {
		got, err := svc.Search(ctx, service.SearchParams{Query: "TestUser_" + word, Type: "users"})
		if err != nil {
			t.Fatalf("Search: %v", err)
		}
		if len(got.Users) != 1 || got.Users[0].ID != ownerID {
			t.Errorf("users = %+v, want just the seeded owner", got.Users)
		}
		if len(got.Repos)+len(got.Issues)+len(got.Pulls) != 0 {
			t.Error("users search must not return other kinds")
		}
	})

	t.Run("unknown type searches like All", func(t *testing.T) {
		got, err := svc.Search(ctx, service.SearchParams{Query: word, Type: "bogus"})
		if err != nil {
			t.Fatalf("Search: %v", err)
		}
		if len(got.Repos) != 1 || len(got.Issues) != 1 || len(got.Pulls) != 1 || got.Type != "" {
			t.Errorf("repos=%d issues=%d pulls=%d type=%q, want the All results", len(got.Repos), len(got.Issues), len(got.Pulls), got.Type)
		}
		if got.IgnoredType != "bogus" {
			t.Errorf("IgnoredType = %q, want the type the page should name as ignored", got.IgnoredType)
		}
		if got.Totals.Repos != 1 || got.Totals.Issues != 1 || got.Totals.Pulls != 1 {
			t.Errorf("totals = %+v, want real counts", got.Totals)
		}
	})
}

func TestSearch_PrivateRepoHiddenFromAnonymous(t *testing.T) {
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	suffix := testutil.UniqueSuffix(t)
	word := "srchpriv" + strings.ReplaceAll(suffix, "_", "x")
	ownerID := testutil.SeedUser(t, db, word)
	var repoID int64
	if err := db.QueryRowContext(ctx,
		`INSERT INTO repositories (owner_id, owner_name, name, private) VALUES ($1, $2, $3, true) RETURNING id`,
		ownerID, "testuser_"+word, word+"secret").Scan(&repoID); err != nil {
		t.Fatalf("insert repo: %v", err)
	}
	t.Cleanup(func() { testutil.Exec(t, db, `DELETE FROM repositories WHERE id = $1`, repoID) })

	svc := service.NewSearchService(store.NewSearchStore(db))
	anon, err := svc.Search(ctx, service.SearchParams{Query: word, Type: "repos"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(anon.Repos) != 0 {
		t.Errorf("anonymous viewer saw %d private repos", len(anon.Repos))
	}
	owner, err := svc.Search(ctx, service.SearchParams{Query: word, Type: "repos", Viewer: &ownerID})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(owner.Repos) != 1 {
		t.Errorf("owner saw %d repos, want 1", len(owner.Repos))
	}
}

func TestSearch_StoreFailure_ReturnsTheError(t *testing.T) {
	db := testutil.OpenTestDB(t)
	svc := service.NewSearchService(store.NewSearchStore(db))
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	got, err := svc.Search(context.Background(), service.SearchParams{Query: "anything", Type: "all"})

	if err == nil {
		t.Fatal("a failed store query must reach the caller")
	}
	if got == nil || !got.Empty() {
		t.Errorf("results = %+v, want empty but non-nil", got)
	}
}

func seedSearchRepos(t *testing.T, word string, n int) (*sql.DB, []int64) {
	t.Helper()
	db := testutil.OpenTestDB(t)
	ownerID := testutil.SeedUser(t, db, word)
	var ids []int64
	for i := range n {
		var id int64
		// Older first, so the newest repo is the last one seeded.
		if err := db.QueryRow(
			`INSERT INTO repositories (owner_id, owner_name, name, private, created_at)
			 VALUES ($1, $2, $3, false, NOW() - make_interval(hours => $4)) RETURNING id`,
			ownerID, "testuser_"+word, fmt.Sprintf("%s-%02d", word, i), n-i).Scan(&id); err != nil {
			t.Fatalf("insert repo: %v", err)
		}
		ids = append(ids, id)
	}
	t.Cleanup(func() { testutil.Exec(t, db, `DELETE FROM repositories WHERE id = ANY($1)`, ids) })
	return db, ids
}

func TestSearch_TypePages_ReachResultsPastTheFirstPage(t *testing.T) {
	word := "srchpage" + strings.ReplaceAll(testutil.UniqueSuffix(t), "_", "x")
	db, ids := seedSearchRepos(t, word, 25)
	svc := service.NewSearchService(store.NewSearchStore(db))
	ctx := context.Background()

	first, err := svc.Search(ctx, service.SearchParams{Query: word, Type: "repos", Page: 1})
	if err != nil {
		t.Fatalf("page 1: %v", err)
	}
	second, err := svc.Search(ctx, service.SearchParams{Query: word, Type: "repos", Page: 2})
	if err != nil {
		t.Fatalf("page 2: %v", err)
	}

	if len(first.Repos) != 20 || len(second.Repos) != 5 {
		t.Errorf("pages hold %d and %d repos, want 20 and 5", len(first.Repos), len(second.Repos))
	}
	if first.Totals.Repos != 25 || first.TotalPages() != 2 {
		t.Errorf("total = %d over %d pages, want 25 over 2", first.Totals.Repos, first.TotalPages())
	}
	seen := map[int64]bool{}
	for _, r := range append(first.Repos, second.Repos...) {
		seen[r.ID] = true
	}
	if len(seen) != len(ids) {
		t.Errorf("two pages reached %d distinct repos, want %d", len(seen), len(ids))
	}
}

func TestSearch_SortNewest_PutsTheNewestFirst(t *testing.T) {
	word := "srchsort" + strings.ReplaceAll(testutil.UniqueSuffix(t), "_", "x")
	db, ids := seedSearchRepos(t, word, 3)
	svc := service.NewSearchService(store.NewSearchStore(db))

	got, err := svc.Search(context.Background(), service.SearchParams{Query: word, Type: "repos", Sort: "newest"})

	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(got.Repos) != 3 || got.Repos[0].ID != ids[2] || got.Repos[2].ID != ids[0] {
		t.Errorf("order = %v, want newest first (%v reversed)", repoIDs(got.Repos), ids)
	}
}

func TestSearch_All_CountsEveryTypeBeyondTheRowsShown(t *testing.T) {
	word := "srchall" + strings.ReplaceAll(testutil.UniqueSuffix(t), "_", "x")
	db, _ := seedSearchRepos(t, word, 22)
	svc := service.NewSearchService(store.NewSearchStore(db))

	got, err := svc.Search(context.Background(), service.SearchParams{Query: word, Type: "all"})

	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(got.Repos) != service.SearchPreviewPerGroup || got.Totals.Repos != 22 {
		t.Errorf("all shows %d of %d repos, want %d of 22", len(got.Repos), got.Totals.Repos, service.SearchPreviewPerGroup)
	}
}

func repoIDs(repos []model.Repository) []int64 {
	var ids []int64
	for _, r := range repos {
		ids = append(ids, r.ID)
	}
	return ids
}

func TestSearchCloseQualifier(t *testing.T) {
	for _, tt := range []struct{ in, text, reason string }{
		{"crash close:not_planned", "crash", "not_planned"},
		{"CLOSE:Completed crash  now", "crash now", "completed"},
		{"close:maybe crash", "close:maybe crash", ""},
		{"crash", "crash", ""},
	} {
		text, reason := service.SearchCloseQualifier(tt.in)
		if text != tt.text || reason != tt.reason {
			t.Errorf("SearchCloseQualifier(%q) = %q, %q; want %q, %q", tt.in, text, reason, tt.text, tt.reason)
		}
	}
}
