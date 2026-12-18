package store_test

import (
	"context"
	"database/sql"
	"slices"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type starFixture struct {
	db      *sql.DB
	s       *store.StarStore
	starrer int64
	owner   string
}

type seededStar struct {
	name, desc, lang string
	daysSinceStar    int
	daysSinceUpdate  int
	extraStars       int
	private          bool
	trashed          bool
}

// newStarFixture seeds one repo per entry, starred by a fresh user, and returns the names by their key.
func newStarFixture(t *testing.T, stars []seededStar) starFixture {
	t.Helper()
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, "owner"+suffix)
	f := starFixture{db: db, s: store.NewStarStore(db), starrer: testutil.SeedUser(t, db, "starrer"+suffix), owner: "own" + suffix}
	for _, st := range stars {
		id := testutil.SeedRepo(t, db, ownerID, f.owner, st.name+suffix)
		testutil.Exec(t, db, `UPDATE repositories SET name = $2, description = $3, primary_language = NULLIF($4, ''),
			private = $5, updated_at = NOW() - make_interval(days => $6), deleted_at = CASE WHEN $7 THEN NOW() END WHERE id = $1`,
			id, st.name, st.desc, st.lang, st.private, st.daysSinceUpdate, st.trashed)
		testutil.Exec(t, db, `INSERT INTO stars (user_id, repo_id, created_at) VALUES ($1, $2, NOW() - make_interval(days => $3))`,
			f.starrer, id, st.daysSinceStar)
		for i := 0; i < st.extraStars; i++ {
			fan := testutil.SeedUser(t, db, testutil.UniqueSuffix(t))
			testutil.Exec(t, db, `INSERT INTO stars (user_id, repo_id) VALUES ($1, $2)`, fan, id)
		}
	}
	return f
}

func (f starFixture) list(t *testing.T, filter model.StarFilter, limit, offset int) []string {
	t.Helper()
	repos, err := f.s.ListStarred(context.Background(), f.starrer, filter, limit, offset)
	if err != nil {
		t.Fatalf("ListStarred(%+v): %v", filter, err)
	}
	names := make([]string, len(repos))
	for i, r := range repos {
		names[i] = r.Name
	}
	return names
}

func (f starFixture) count(t *testing.T, filter model.StarFilter) int {
	t.Helper()
	n, err := f.s.CountStarred(context.Background(), f.starrer, filter)
	if err != nil {
		t.Fatalf("CountStarred(%+v): %v", filter, err)
	}
	return n
}

var starRows = []seededStar{
	{name: "alpha", desc: "A Go web framework", lang: "Go", daysSinceStar: 3, daysSinceUpdate: 10, extraStars: 1},
	{name: "Bravo", desc: "100% pure Rust tracing", lang: "Rust", daysSinceStar: 1, daysSinceUpdate: 30, extraStars: 3},
	{name: "charlie", desc: "Tiny HTMX toolkit", lang: "TypeScript", daysSinceStar: 2, daysSinceUpdate: 1},
	{name: "delta_go", desc: "Go benchmarks", lang: "Go", daysSinceStar: 5, daysSinceUpdate: 5, extraStars: 2},
	{name: "secret", desc: "Go internals", lang: "Go", daysSinceStar: 0, private: true},
}

func TestStarStore_ListStarredSorts(t *testing.T) {
	f := newStarFixture(t, starRows)
	for sort, want := range map[string][]string{
		"":                    {"Bravo", "charlie", "alpha", "delta_go"},
		model.StarSortStarred: {"Bravo", "charlie", "alpha", "delta_go"},
		model.StarSortName:    {"alpha", "Bravo", "charlie", "delta_go"},
		model.StarSortUpdated: {"charlie", "delta_go", "alpha", "Bravo"},
		model.StarSortStars:   {"Bravo", "delta_go", "alpha", "charlie"},
	} {
		if got := f.list(t, model.StarFilter{Sort: sort}, 50, 0); !slices.Equal(got, want) {
			t.Errorf("sort %q = %v, want %v", sort, got, want)
		}
	}
}

func TestStarStore_ListStarredFilters(t *testing.T) {
	f := newStarFixture(t, starRows)
	for _, tc := range []struct {
		name   string
		filter model.StarFilter
		want   []string
	}{
		{"name contains, any case", model.StarFilter{Query: "RAV"}, []string{"Bravo"}},
		{"owner/name", model.StarFilter{Query: f.owner + "/char"}, []string{"charlie"}},
		{"description", model.StarFilter{Query: "htmx"}, []string{"charlie"}},
		{"percent is literal", model.StarFilter{Query: "100%"}, []string{"Bravo"}},
		{"percent is no wildcard", model.StarFilter{Query: "o%k"}, nil},
		{"underscore is literal", model.StarFilter{Query: "a_g"}, []string{"delta_go"}},
		{"language", model.StarFilter{Language: "Go"}, []string{"alpha", "delta_go"}},
		{"search and language", model.StarFilter{Query: "bench", Language: "Go"}, []string{"delta_go"}},
		{"search, language and sort", model.StarFilter{Query: "go", Language: "Go", Sort: model.StarSortStars}, []string{"delta_go", "alpha"}},
		{"private repos never match", model.StarFilter{Query: "internals"}, nil},
		{"nothing matches", model.StarFilter{Query: "zzz"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := f.list(t, tc.filter, 50, 0); !slices.Equal(got, tc.want) {
				t.Errorf("ListStarred = %v, want %v", got, tc.want)
			}
			if got := f.count(t, tc.filter); got != len(tc.want) {
				t.Errorf("CountStarred = %d, want %d", got, len(tc.want))
			}
		})
	}
}

func TestStarStore_ListStarredPages(t *testing.T) {
	f := newStarFixture(t, starRows)
	filter := model.StarFilter{Sort: model.StarSortName}
	if got, want := f.list(t, filter, 3, 0), []string{"alpha", "Bravo", "charlie"}; !slices.Equal(got, want) {
		t.Errorf("page 1 = %v, want %v", got, want)
	}
	if got, want := f.list(t, filter, 3, 3), []string{"delta_go"}; !slices.Equal(got, want) {
		t.Errorf("page 2 = %v, want %v", got, want)
	}
}

func TestStarStore_StarredLanguagesCoverEveryPublicStar(t *testing.T) {
	f := newStarFixture(t, append(starRows, seededStar{name: "elixirish", lang: "Elixir", private: true}, seededStar{name: "nolang"}))
	got, err := f.s.StarredLanguages(context.Background(), f.starrer)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Go", "Rust", "TypeScript"}; !slices.Equal(got, want) {
		t.Errorf("StarredLanguages = %v, want %v", got, want)
	}
}

func TestStarStore_TrashedReposDropOutOfEveryListAndCount(t *testing.T) {
	f := newStarFixture(t, []seededStar{
		{name: "kept", lang: "Go", daysSinceStar: 1},
		{name: "binned", desc: "kept in name only", lang: "Elixir", trashed: true},
	})
	ctx := context.Background()
	if got := f.list(t, model.StarFilter{}, 50, 0); !slices.Equal(got, []string{"kept"}) {
		t.Errorf("ListStarred = %v, want just kept", got)
	}
	if got := f.list(t, model.StarFilter{Query: "kept"}, 50, 0); !slices.Equal(got, []string{"kept"}) {
		t.Errorf("ListStarred(q=kept) = %v, want just kept", got)
	}
	if n := f.count(t, model.StarFilter{}); n != 1 {
		t.Errorf("CountStarred = %d, want 1", n)
	}
	if langs, err := f.s.StarredLanguages(ctx, f.starrer); err != nil || !slices.Equal(langs, []string{"Go"}) {
		t.Errorf("StarredLanguages = %v, %v; want [Go]", langs, err)
	}
	if n, err := f.s.CountByUser(ctx, f.starrer); err != nil || n != 1 {
		t.Errorf("CountByUser = %d, %v; want 1", n, err)
	}
	if repos, err := f.s.ListByUser(ctx, f.starrer); err != nil || len(repos) != 1 || repos[0].Name != "kept" {
		t.Errorf("ListByUser = %+v, %v; want just kept", repos, err)
	}
}
