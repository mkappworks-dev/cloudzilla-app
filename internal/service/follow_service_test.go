package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type followEnv struct {
	svc   *service.FollowService
	ids   []int64
	names []string
}

// newFollowEnv seeds n users, testuser_<i><suffix>.
func newFollowEnv(t *testing.T, n int) followEnv {
	t.Helper()
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	env := followEnv{svc: service.NewFollowService(store.NewFollowStore(db), store.NewUserStore(db))}
	for i := range n {
		s := string(rune('a'+i)) + suffix
		env.ids = append(env.ids, testutil.SeedUser(t, db, s))
		env.names = append(env.names, "testuser_"+s)
	}
	return env
}

func TestFollowService_FollowTwiceLeavesOneRowAndUnfollowTwiceIsFine(t *testing.T) {
	env := newFollowEnv(t, 2)
	ctx := context.Background()
	for range 2 {
		if _, err := env.svc.Follow(ctx, env.ids[0], env.names[1]); err != nil {
			t.Fatalf("Follow: %v", err)
		}
	}
	c, err := env.svc.Counts(ctx, env.ids[1])
	if err != nil || c.Followers != 1 {
		t.Fatalf("Counts after two follows = %+v, %v; want 1 follower", c, err)
	}
	if ok, _ := env.svc.IsFollowing(ctx, env.ids[0], env.ids[1]); !ok {
		t.Error("IsFollowing = false after Follow")
	}
	for range 2 {
		if _, err := env.svc.Unfollow(ctx, env.ids[0], env.names[1]); err != nil {
			t.Fatalf("Unfollow: %v", err)
		}
	}
	if ok, _ := env.svc.IsFollowing(ctx, env.ids[0], env.ids[1]); ok {
		t.Error("IsFollowing = true after Unfollow")
	}
}

func TestFollowService_RefusesSelfAndUnknownUser(t *testing.T) {
	env := newFollowEnv(t, 1)
	ctx := context.Background()
	if _, err := env.svc.Follow(ctx, env.ids[0], env.names[0]); !errors.Is(err, service.ErrFollowSelf) {
		t.Errorf("Follow(self) = %v, want ErrFollowSelf", err)
	}
	if _, err := env.svc.Follow(ctx, env.ids[0], "no-such-user-"+env.names[0]); !errors.Is(err, service.ErrFollowUnknownUser) {
		t.Errorf("Follow(unknown) = %v, want ErrFollowUnknownUser", err)
	}
	if _, err := env.svc.Unfollow(ctx, env.ids[0], "no-such-user-"+env.names[0]); !errors.Is(err, service.ErrFollowUnknownUser) {
		t.Errorf("Unfollow(unknown) = %v, want ErrFollowUnknownUser", err)
	}
}

func TestFollowService_CountsAndListsNewestFirst(t *testing.T) {
	env := newFollowEnv(t, 4)
	ctx := context.Background()
	// a, b and c follow d in that order; d follows a.
	for i := range 3 {
		if _, err := env.svc.Follow(ctx, env.ids[i], env.names[3]); err != nil {
			t.Fatalf("Follow: %v", err)
		}
	}
	if _, err := env.svc.Follow(ctx, env.ids[3], env.names[0]); err != nil {
		t.Fatalf("Follow: %v", err)
	}

	c, err := env.svc.Counts(ctx, env.ids[3])
	if err != nil || c != (model.FollowCounts{Followers: 3, Following: 1}) {
		t.Fatalf("Counts(d) = %+v, %v; want 3 followers, 1 following", c, err)
	}

	page1, err := env.svc.ListFollowers(ctx, env.ids[3], 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	page2, err := env.svc.ListFollowers(ctx, env.ids[3], 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, e := range append(page1, page2...) {
		got = append(got, e.Username)
	}
	want := []string{env.names[2], env.names[1], env.names[0]}
	if len(page1) != 2 || len(page2) != 1 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Errorf("followers pages = %v / %d+%d rows, want %v", got, len(page1), len(page2), want)
	}

	following, err := env.svc.ListFollowing(ctx, env.ids[0], 1, 20)
	if err != nil || len(following) != 1 || following[0].Username != env.names[3] {
		t.Errorf("ListFollowing(a) = %+v, %v; want just d", following, err)
	}

	among, err := env.svc.FollowedAmong(ctx, env.ids[0], []int64{env.ids[1], env.ids[3]})
	if err != nil || among[env.ids[1]] || !among[env.ids[3]] {
		t.Errorf("FollowedAmong = %v, %v; want only d", among, err)
	}
}
