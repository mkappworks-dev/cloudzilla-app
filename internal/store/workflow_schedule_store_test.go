package store_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestWorkflowSchedules_ClaimsOnceUntilTheLeaseEnds(t *testing.T) {
	db := testutil.OpenFreshTestDB(t)
	ctx := context.Background()
	s := store.NewWorkflowScheduleStore(db)
	suffix := testutil.UniqueSuffix(t)
	repoID := testutil.SeedRepo(t, db, testutil.SeedUser(t, db, suffix), "testuser_"+suffix, suffix)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := s.Sync(ctx, repoID, func(model.Repository) ([]model.WorkflowSchedule, error) {
		return []model.WorkflowSchedule{
			{WorkflowPath: "due.yml", Cron: "* * * * *", NextRunAt: now},
			{WorkflowPath: "later.yml", Cron: "* * * * *", NextRunAt: now.Add(time.Second)},
		}, nil
	}); err != nil {
		t.Fatal(err)
	}
	claim := func(at time.Time) []model.WorkflowSchedule {
		got, err := s.ClaimDue(ctx, at, time.Minute, 10)
		if err != nil {
			t.Error(err)
		}
		return got
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	var claimed []model.WorkflowSchedule
	for range 8 {
		wg.Go(func() {
			got := claim(now)
			mu.Lock()
			defer mu.Unlock()
			claimed = append(claimed, got...)
		})
	}
	wg.Wait()
	if len(claimed) != 1 || claimed[0].WorkflowPath != "due.yml" {
		t.Fatalf("claimed %+v, want due.yml once", claimed)
	}
	if got := claim(now.Add(61 * time.Second)); len(got) != 2 {
		t.Errorf("after the lease claimed %+v, want both", got)
	}
	if err := s.Advance(ctx, claimed[0].ID, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := claim(now.Add(59 * time.Minute)); len(got) != 1 || got[0].WorkflowPath != "later.yml" {
		t.Errorf("after Advance claimed %+v, want only later.yml", got)
	}
	if got := claim(now.Add(time.Hour)); len(got) != 1 || got[0].WorkflowPath != "due.yml" {
		t.Errorf("at the advanced tick claimed %+v, want due.yml", got)
	}
}
