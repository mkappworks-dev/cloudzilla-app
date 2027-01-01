package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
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
		res, err := env.svc.Follow(ctx, env.ids[0], env.names[1])
		if err != nil {
			t.Fatalf("Follow: %v", err)
		}
		if want := (model.FollowResult{Followee: env.names[1], Following: true, FolloweeFollowers: 1, FollowerFollowing: 1}); res != want {
			t.Errorf("Follow = %+v, want %+v", res, want)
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
		res, err := env.svc.Unfollow(ctx, env.ids[0], env.names[1])
		if err != nil {
			t.Fatalf("Unfollow: %v", err)
		}
		if want := (model.FollowResult{Followee: env.names[1]}); res != want {
			t.Errorf("Unfollow = %+v, want %+v", res, want)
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
	for _, e := range append(page1.Entries, page2.Entries...) {
		got = append(got, e.Username)
	}
	want := []string{env.names[2], env.names[1], env.names[0]}
	if len(page1.Entries) != 2 || len(page2.Entries) != 1 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Errorf("followers pages = %v / %d+%d rows, want %v", got, len(page1.Entries), len(page2.Entries), want)
	}
	if page2.Page != 2 || page2.TotalPages != 2 {
		t.Errorf("page 2 = %d of %d, want 2 of 2", page2.Page, page2.TotalPages)
	}
	if past, err := env.svc.ListFollowers(ctx, env.ids[3], 9, 2); err != nil || past.Page != 2 || len(past.Entries) != 1 {
		t.Errorf("page 9 = page %d with %d rows, %v; want it clamped to page 2", past.Page, len(past.Entries), err)
	}

	following, err := env.svc.ListFollowing(ctx, env.ids[0], 1, 20)
	if err != nil || len(following.Entries) != 1 || following.Entries[0].Username != env.names[3] || following.TotalPages != 1 {
		t.Errorf("ListFollowing(a) = %+v, %v; want just d", following, err)
	}
	if none, err := env.svc.ListFollowing(ctx, env.ids[1], 0, 20); err != nil || none.Page != 1 || none.TotalPages != 1 {
		t.Errorf("ListFollowing(b) = %+v, %v; want page 1 of 1", none, err)
	}

	among, err := env.svc.FollowedAmong(ctx, env.ids[0], []int64{env.ids[1], env.ids[3]})
	if err != nil || among[env.ids[1]] || !among[env.ids[3]] {
		t.Errorf("FollowedAmong = %v, %v; want only d", among, err)
	}
}

func TestFollowService_NotifiesOncePerNewFollow(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	followee := testutil.SeedUser(t, db, "e"+suffix)
	follower := testutil.SeedUser(t, db, "r"+suffix)
	stores := store.New(db)
	users := service.NewUserService(stores.User, config.AuthConfig{})
	notifs := service.NewNotificationService(stores.Notification, stores.Watch, nil, service.NewEmailService(config.SMTPConfig{}), users)
	svc := service.NewFollowService(stores.Follow, stores.User).WithNotifications(notifs)
	ctx := context.Background()
	counts := func() (all, unread int) {
		t.Helper()
		if err := db.QueryRow(`SELECT COUNT(*), COUNT(*) FILTER (WHERE NOT read) FROM notifications WHERE user_id = $1 AND type = 'followed'`, followee).Scan(&all, &unread); err != nil {
			t.Fatal(err)
		}
		return all, unread
	}
	count := func() int { n, _ := counts(); return n }
	unread := func() int { _, n := counts(); return n }
	follow := func() {
		t.Helper()
		if _, err := svc.Follow(ctx, follower, "testuser_e"+suffix); err != nil {
			t.Fatalf("Follow: %v", err)
		}
	}

	follow()
	if n := count(); n != 1 {
		t.Fatalf("%d notifications after the first follow, want 1", n)
	}
	follow()
	if n := count(); n != 1 {
		t.Fatalf("%d notifications after a repeated follow, want 1", n)
	}
	if _, err := svc.Unfollow(ctx, follower, "testuser_e"+suffix); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, db, `UPDATE notifications SET read = TRUE, created_at = NOW() - interval '23 hours' WHERE user_id = $1`, followee)
	follow()
	if n, fresh := count(), unread(); n != 1 || fresh != 1 {
		t.Fatalf("%d notifications, %d of them unread, after unfollow then follow; want one", n, fresh)
	}
	if _, err := svc.Unfollow(ctx, follower, "testuser_e"+suffix); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, db, `UPDATE notifications SET created_at = NOW() - interval '25 hours' WHERE user_id = $1`, followee)
	follow()
	if n := count(); n != 2 {
		t.Fatalf("%d notifications after following again a day later, want 2", n)
	}
	other := testutil.SeedUser(t, db, "o"+suffix)
	if _, err := svc.Follow(ctx, other, "testuser_e"+suffix); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 3 {
		t.Fatalf("%d notifications after somebody else followed, want 3", n)
	}

	var actor int64
	var actorName, url string
	var repoID *int64
	var kind *string
	if err := db.QueryRow(`SELECT actor_id, actor_name, subject_url, repo_id, subject_kind FROM notifications WHERE user_id = $1 AND actor_id = $2 ORDER BY id DESC LIMIT 1`, followee, follower).
		Scan(&actor, &actorName, &url, &repoID, &kind); err != nil {
		t.Fatal(err)
	}
	if actor != follower || actorName != "testuser_r"+suffix || url != "/testuser_r"+suffix || repoID != nil || kind != nil {
		t.Errorf("notification = actor %d %q, url %q, repo %v, kind %v; want the follower, their profile, no repo, no thread", actor, actorName, url, repoID, kind)
	}
	var mine int
	if err := db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE user_id = $1`, follower).Scan(&mine); err != nil || mine != 0 {
		t.Errorf("the follower got %d notifications, want 0", mine)
	}
}
