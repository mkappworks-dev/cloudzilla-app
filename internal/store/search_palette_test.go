package store_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestPaletteSearch_ScopeNumberAndVisibility(t *testing.T) {
	db := openTestDB(t)
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	suffix := testutil.UniqueSuffix(t)
	word := "palword" + strings.ReplaceAll(suffix, "_", "x")

	ownerName := "palowner_" + suffix
	otherName := "palother_" + suffix
	ownerID := testutil.SeedUser(t, db, ownerName)
	otherID := testutil.SeedUser(t, db, otherName)
	strangerID := testutil.SeedUser(t, db, "palstranger_"+suffix)
	t.Cleanup(func() { testutil.DeleteUsers(t, db, ownerID, otherID, strangerID) })

	mkRepo := func(ownerID int64, owner, name string, private bool) int64 {
		t.Helper()
		var id int64
		if err := db.QueryRowContext(ctx,
			`INSERT INTO repositories (owner_id, owner_name, name, private) VALUES ($1, $2, $3, $4) RETURNING id`,
			ownerID, owner, name, private).Scan(&id); err != nil {
			t.Fatalf("insert repo %s: %v", name, err)
		}
		return id
	}
	repoA := mkRepo(ownerID, ownerName, "a_"+suffix, false)
	repoB := mkRepo(ownerID, ownerName, "b_"+suffix, false)
	repoOther := mkRepo(otherID, otherName, "c_"+suffix, false)
	repoPrivate := mkRepo(ownerID, ownerName, "priv_"+suffix, true)

	mkIssue := func(repoID int64, number int, title, visibility string) {
		t.Helper()
		testutil.Exec(t, db,
			`INSERT INTO issues (repo_id, number, author_id, title, body, state, visibility) VALUES ($1, $2, $3, $4, '', 'open', $5)`,
			repoID, number, ownerID, title, visibility)
	}
	mkPull := func(repoID int64, number int, title string) {
		t.Helper()
		testutil.Exec(t, db,
			`INSERT INTO pull_requests (repo_id, number, author_id, title, body, head_branch, base_branch) VALUES ($1, $2, $3, $4, '', 'feature', 'main')`,
			repoID, number, ownerID, title)
	}
	mkIssue(repoA, 351, word+" in a", "public")
	mkPull(repoA, 352, word+" pull in a")
	mkIssue(repoB, 351, word+" in b", "public")
	mkIssue(repoOther, 351, word+" in other", "public")
	mkIssue(repoA, 7, word+" secret", "private")
	mkIssue(repoPrivate, 351, word+" in private repo", "public")
	mkPull(repoPrivate, 352, word+" pull in private repo")

	search := store.NewSearchStore(db)
	titles := func(t *testing.T, query string, number int, scope store.PaletteScope, viewer *int64) []string {
		t.Helper()
		issues, err := search.PaletteIssues(ctx, query, number, scope, viewer, 20)
		if err != nil {
			t.Fatalf("PaletteIssues: %v", err)
		}
		pulls, err := search.PalettePulls(ctx, query, number, scope, viewer, 20)
		if err != nil {
			t.Fatalf("PalettePulls: %v", err)
		}
		var out []string
		for _, i := range issues {
			out = append(out, i.Title)
		}
		for _, p := range pulls {
			out = append(out, p.Title)
		}
		slices.Sort(out)
		return out
	}
	eq := func(t *testing.T, got []string, want ...string) {
		t.Helper()
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	}

	t.Run("repository scope", func(t *testing.T) {
		got := titles(t, word, 0, store.PaletteScope{Owner: ownerName, Repo: "a_" + suffix}, &strangerID)
		eq(t, got, word+" in a", word+" pull in a")
	})
	t.Run("owner scope", func(t *testing.T) {
		got := titles(t, word, 0, store.PaletteScope{Owner: ownerName}, &strangerID)
		eq(t, got, word+" in a", word+" pull in a", word+" in b")
	})
	t.Run("no scope reaches every readable repository", func(t *testing.T) {
		got := titles(t, word, 0, store.PaletteScope{}, &strangerID)
		eq(t, got, word+" in a", word+" pull in a", word+" in b", word+" in other")
	})
	t.Run("prefix match", func(t *testing.T) {
		got := titles(t, word[:len(word)-2], 0, store.PaletteScope{Owner: otherName}, nil)
		eq(t, got, word+" in other")
	})
	t.Run("number in a repository", func(t *testing.T) {
		got := titles(t, "351", 351, store.PaletteScope{Owner: ownerName, Repo: "b_" + suffix}, nil)
		eq(t, got, word+" in b")
	})
	t.Run("number in an owner", func(t *testing.T) {
		got := titles(t, "351", 351, store.PaletteScope{Owner: ownerName}, &strangerID)
		eq(t, got, word+" in a", word+" in b")
	})
	t.Run("a private issue shows to its author only", func(t *testing.T) {
		scope := store.PaletteScope{Owner: ownerName, Repo: "a_" + suffix}
		if got := titles(t, "7", 7, scope, &strangerID); len(got) != 0 {
			t.Errorf("stranger saw %v", got)
		}
		eq(t, titles(t, "7", 7, scope, &ownerID), word+" secret")
	})
	t.Run("a private repository is hidden from a stranger", func(t *testing.T) {
		scope := store.PaletteScope{Owner: ownerName, Repo: "priv_" + suffix}
		if got := titles(t, word, 0, scope, &strangerID); len(got) != 0 {
			t.Errorf("stranger saw %v", got)
		}
		if got := titles(t, "352", 352, store.PaletteScope{}, nil); slices.Contains(got, word+" pull in private repo") {
			t.Errorf("anonymous number match leaked %v", got)
		}
		eq(t, titles(t, word, 0, scope, &ownerID), word+" in private repo", word+" pull in private repo")
	})
}
