package service_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/adminmode"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type visibleListEnv struct {
	repos             *service.RepoService
	counter           *testutil.QueryCounter
	owner             string
	ownerID, viewerID int64
	seeded            int
}

func newVisibleListEnv(t *testing.T) *visibleListEnv {
	db, counter := testutil.OpenCountingTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	return &visibleListEnv{
		repos:    service.NewRepoService(store.NewRepoStore(db), store.NewUserStore(db), store.NewOrgStore(db), nil, nil, config.GitConfig{}),
		counter:  counter,
		owner:    "testuser_" + suffix,
		ownerID:  testutil.SeedUser(t, db, suffix),
		viewerID: testutil.SeedUser(t, db, testutil.UniqueSuffix(t)),
	}
}

func (e *visibleListEnv) count(f func()) int64 {
	before := e.counter.Count()
	f()
	return e.counter.Count() - before
}

func TestListByOwnerVisibleTo_QueryCountIndependentOfRepoCount(t *testing.T) {
	db := testutil.OpenTestDB(t)
	e := newVisibleListEnv(t)
	addRepos := func(rounds int) {
		for range rounds {
			e.seeded++
			for _, kind := range []string{"pub", "hidden", "shared"} {
				id := testutil.SeedRepo(t, db, e.ownerID, e.owner, fmt.Sprintf("%s%d_%s", kind, e.seeded, testutil.UniqueSuffix(t)))
				if kind != "pub" {
					testutil.Exec(t, db, `UPDATE repositories SET private = true WHERE id = $1`, id)
				}
				if kind == "shared" {
					testutil.Exec(t, db, `INSERT INTO permissions (repo_id, user_id, role) VALUES ($1, $2, 'reader')`, id, e.viewerID)
				}
			}
		}
	}
	ctx := context.Background()
	list := func() []string {
		repos, err := e.repos.ListByOwnerVisibleTo(ctx, e.owner, &e.viewerID)
		if err != nil {
			t.Fatalf("ListByOwnerVisibleTo: %v", err)
		}
		var names []string
		for _, r := range repos {
			names = append(names, r.Name)
		}
		return names
	}

	addRepos(2)
	small := e.count(func() { list() })
	addRepos(20)
	var names []string
	large := e.count(func() { names = list() })
	if small != large || large != 1 {
		t.Errorf("queries with 6 repos = %d, with 66 = %d; want 1 for both", small, large)
	}
	if len(names) != 44 {
		t.Fatalf("visible repos = %d, want 44 (22 public + 22 shared)", len(names))
	}
	for _, n := range names {
		if strings.HasPrefix(n, "testrepo_hidden") {
			t.Errorf("viewer sees private repo %s they hold no grant on", n)
		}
	}

	switcher := e.count(func() {
		got, total, err := e.repos.ListSwitcherNames(ctx, e.owner, &e.viewerID, 10)
		if err != nil {
			t.Fatalf("ListSwitcherNames: %v", err)
		}
		if len(got) != 10 || total != 44 {
			t.Errorf("switcher = %d names of %d, want 10 of 44", len(got), total)
		}
		if !slices.Equal(got, names[:10]) {
			t.Errorf("switcher names %v are not the newest of %v", got, names[:10])
		}
	})
	if switcher != 1 {
		t.Errorf("switcher queries = %d, want 1", switcher)
	}

	anon, err := e.repos.ListByOwnerVisibleTo(ctx, e.owner, nil)
	if err != nil || len(anon) != 22 {
		t.Errorf("anonymous sees %d repos (err %v), want the 22 public", len(anon), err)
	}

	adminCtx, st := adminmode.With(ctx, e.viewerID, time.Now().Add(time.Hour))
	all, err := e.repos.ListByOwnerVisibleTo(adminCtx, e.owner, &e.viewerID)
	if err != nil || len(all) != 66 || !st.Used() {
		t.Errorf("admin mode lists %d repos (err %v, used %v), want all 66 and the override recorded", len(all), err, st.Used())
	}
	_, total, err := e.repos.ListSwitcherNames(adminCtx, e.owner, &e.viewerID, 10)
	if err != nil || total != 66 {
		t.Errorf("admin-mode switcher total = %d (err %v), want 66", total, err)
	}
}
