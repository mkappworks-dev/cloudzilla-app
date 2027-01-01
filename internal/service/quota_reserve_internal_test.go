package service

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/gittransport"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestQuotaReserve_SimultaneousPushesShareTheSpace(t *testing.T) {
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	suffix := testutil.UniqueSuffix(t)
	userID := testutil.SeedUser(t, db, suffix)
	repo := &model.Repository{OwnerID: userID, OwnerName: "testuser_" + suffix, Name: "testrepo_" + suffix}
	repo.ID = testutil.SeedRepo(t, db, userID, repo.OwnerName, suffix)
	testutil.Exec(t, db, `UPDATE repositories SET size_bytes = 100 WHERE id = $1`, repo.ID)
	q := NewQuotaService(store.NewRepoStore(db), store.NewUserStore(db), config.QuotaConfig{User: config.QuotaLimits{StorageBytes: 1000}}, t.TempDir())
	limits := q.limitPacks(gittransport.PackLimits{}, repo, 0)

	var passed atomic.Int32
	var mu sync.Mutex
	var dones []func()
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			done, err := limits.Reserve(ctx, 400)
			if err == nil {
				passed.Add(1)
				mu.Lock()
				dones = append(dones, done)
				mu.Unlock()
				return
			}
			var full *gittransport.NoRoomError
			if !errors.As(err, &full) || !errors.Is(err, ErrQuotaReached) {
				t.Errorf("err = %v, want the quota's refusal", err)
			}
		}()
	}
	wg.Wait()
	if passed.Load() != 2 {
		t.Errorf("%d pushes of 400 bytes passed on 900 free ones, want 2", passed.Load())
	}
	for _, done := range dones {
		done()
	}
	q.Wait()
	// The repository has no directory, so it measures 0.
	if used, _, err := q.usedStorage(ctx, RepoQuotaOwner(repo)); err != nil || used != 0 {
		t.Errorf("once measured: used = %d, err = %v, want nothing reserved", used, err)
	}
	stored, err := q.reserve(ctx, RepoQuotaOwner(repo), 1000)
	if err != nil {
		t.Fatal(err)
	}
	stored(nil)
	if used, _, _ := q.usedStorage(ctx, RepoQuotaOwner(repo)); used != 0 {
		t.Errorf("after an import that failed: used = %d, want 0", used)
	}
}
