package router_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (e profileEnv) follows(t *testing.T, follower, followee int64) int {
	t.Helper()
	var n int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM user_follows WHERE follower_id = $1 AND followee_id = $2`, follower, followee).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (e profileEnv) send(t *testing.T, method, target, token string, htmx bool) *http.Response {
	t.Helper()
	req := browserRequest(method, target, token, nil)
	if htmx {
		req.Header.Set("HX-Request", "true")
	}
	return serve(e.h, req).Result()
}

func TestFollowRoutes_FollowAndUnfollow(t *testing.T) {
	e := newProfileEnv(t)
	target := "/api/v1/users/" + e.owner.name + "/follow"

	if code := e.send(t, http.MethodPost, target, "", false).StatusCode; code != http.StatusUnauthorized {
		t.Fatalf("signed-out follow = %d, want 401", code)
	}
	for range 2 {
		if code := e.send(t, http.MethodPost, target, e.viewer.token, false).StatusCode; code != http.StatusNoContent {
			t.Fatalf("follow = %d, want 204", code)
		}
	}
	if n := e.follows(t, e.viewer.id, e.owner.id); n != 1 {
		t.Fatalf("%d follow rows after two follows, want 1", n)
	}
	for range 2 {
		if code := e.send(t, http.MethodDelete, target, e.viewer.token, false).StatusCode; code != http.StatusNoContent {
			t.Fatalf("unfollow = %d, want 204", code)
		}
	}
	if n := e.follows(t, e.viewer.id, e.owner.id); n != 0 {
		t.Fatalf("%d follow rows after unfollow, want 0", n)
	}
}

func TestFollowRoutes_Refusals(t *testing.T) {
	e := newProfileEnv(t)
	if code := e.send(t, http.MethodPost, "/api/v1/users/"+e.owner.name+"/follow", e.owner.token, false).StatusCode; code != http.StatusUnprocessableEntity {
		t.Errorf("self-follow = %d, want 422", code)
	}
	if code := e.send(t, http.MethodPost, "/api/v1/users/nobody_"+e.suffix+"/follow", e.owner.token, false).StatusCode; code != http.StatusNotFound {
		t.Errorf("unknown user = %d, want 404", code)
	}
}

func TestFollowRoutes_HTMXSwapsButtonAndCounts(t *testing.T) {
	e := newProfileEnv(t)
	target := "/api/v1/users/" + e.owner.name + "/follow"
	from := func(method, page string) string {
		t.Helper()
		req := htmxRequest(browserRequest(method, target, e.viewer.token, nil))
		req.Header.Set("HX-Current-URL", "http://localhost:8080"+page)
		rr := serve(e.h, req)
		wantStatus(t, rr, http.StatusOK)
		if strings.Contains(rr.Body.String(), "failed sanitization") {
			t.Error("the fragment holds a blanked attribute")
		}
		return rr.Body.String()
	}
	followersOOB := `id="followers-count-` + e.owner.name + `" hx-swap-oob="true"`

	body := from(http.MethodPost, "/"+e.owner.name)
	for _, want := range []string{
		`id="follow-` + e.owner.name + `"`, `aria-pressed="true"`, `hx-delete="` + target + `"`, "Following", "Unfollow",
		followersOOB, `>1</span> follower</span>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("follow from the followee's profile lacks %q: %s", want, body)
		}
	}

	// Only the Overview shows the follower count; the tab shows it as a sentence.
	body = from(http.MethodPost, "/"+e.owner.name+"?tab=followers")
	if !strings.Contains(body, "1 person follows "+e.owner.name+".") || strings.Contains(body, followersOOB) {
		t.Errorf("follow from the followee's Followers tab: want its summary, not the Overview count: %s", body)
	}
	body = from(http.MethodPost, "/"+e.owner.name+"?tab=stars")
	if strings.Contains(body, "hx-swap-oob") {
		t.Errorf("follow from the followee's Stars tab updates a count that isn't there: %s", body)
	}

	body = from(http.MethodDelete, "/"+e.viewer.name+"?tab=following")
	for _, want := range []string{`aria-pressed="false"`, `hx-post="` + target + `"`, `id="following-summary"`, `hx-swap-oob="true"`, e.viewer.name + " follows 0 people."} {
		if !strings.Contains(body, want) {
			t.Errorf("unfollow from the follower's own profile lacks %q: %s", want, body)
		}
	}
	if strings.Contains(body, followersOOB) {
		t.Error("unfollow from the follower's own profile updates the followee's count, which isn't on that page")
	}

	body = from(http.MethodPost, "/"+e.other.name+"?tab=followers")
	if !strings.Contains(body, `aria-pressed="true"`) || strings.Contains(body, "hx-swap-oob") {
		t.Errorf("follow from a third profile: want the button alone: %s", body)
	}
}

func TestProfilePages_FollowButtonAndCounts(t *testing.T) {
	e := newProfileEnv(t)
	testutil.Exec(t, e.db, `INSERT INTO user_follows (follower_id, followee_id) VALUES ($1, $2), ($3, $2), ($2, $3)`, e.viewer.id, e.owner.id, e.other.id)
	profile := "/" + e.owner.name
	followURL := `/api/v1/users/` + e.owner.name + `/follow"`

	own := e.get(t, profile, e.owner.token).Body.String()
	if strings.Contains(own, "data-follow") {
		t.Error("your own profile shows a Follow button")
	}
	for _, want := range []string{
		`href="` + profile + `?tab=followers"`, `href="` + profile + `?tab=following"`,
		`id="followers-count-` + e.owner.name + `"><span class="font-medium text-foreground">2</span> followers`,
		`<span class="font-medium text-foreground">1</span> following`,
		`ml-auto">Settings`,
	} {
		if !strings.Contains(own, want) {
			t.Errorf("own profile lacks %q", want)
		}
	}

	following := e.get(t, profile, e.viewer.token).Body.String()
	if !strings.Contains(following, `hx-delete="`+followURL) || !strings.Contains(following, `aria-pressed="true"`) {
		t.Error("a follower's view lacks the pressed Following button")
	}
	if strings.Contains(following, `ml-auto">Settings`) {
		t.Error("another user's profile shows a Settings tab")
	}

	testutil.Exec(t, e.db, `DELETE FROM user_follows WHERE follower_id = $1`, e.viewer.id)
	notFollowing := e.get(t, profile, e.viewer.token).Body.String()
	if !strings.Contains(notFollowing, `hx-post="`+followURL) || !strings.Contains(notFollowing, `aria-pressed="false"`) {
		t.Error("a non-follower's view lacks the Follow button")
	}

	anon := e.get(t, profile, "").Body.String()
	if !strings.Contains(anon, `<div id="follow-`+e.owner.name+`" class="shrink-0" data-follow><a href="/login"`) {
		t.Error("signed out, Follow does not link to /login")
	}
	for _, page := range []string{own, following, notFollowing, anon} {
		if strings.Contains(page, "failed sanitization") {
			t.Error("the profile holds a blanked attribute")
		}
	}
}

func TestProfilePages_FollowTabsListInOrderAndPage(t *testing.T) {
	e := newProfileEnv(t)
	var names []string
	for i := range 21 {
		tag := fmt.Sprintf("f%02d", i)
		id := testutil.SeedUser(t, e.db, tag+e.suffix)
		names = append(names, "testuser_"+tag+e.suffix)
		testutil.Exec(t, e.db, `INSERT INTO user_follows (follower_id, followee_id, created_at) VALUES ($1, $2, NOW() - $3 * interval '1 minute')`, id, e.owner.id, 100-i)
	}
	testutil.Exec(t, e.db, `UPDATE users SET name = 'Newest Name', location = 'Lisbon' WHERE username = $1`, names[20])
	testutil.Exec(t, e.db, `INSERT INTO user_follows (follower_id, followee_id) VALUES ($1, $2)`, e.viewer.id, userIDByName(t, e, names[19]))
	testutil.Exec(t, e.db, `INSERT INTO user_follows (follower_id, followee_id) VALUES ($1, $2), ($1, $3)`, e.owner.id, e.other.id, e.viewer.id)

	page1 := e.get(t, "/"+e.owner.name+"?tab=followers", e.viewer.token).Body.String()
	if !strings.Contains(page1, "21 people follow "+e.owner.name+".") {
		t.Error("followers tab lacks its summary")
	}
	last := -1
	for i := 20; i >= 1; i-- {
		at := strings.Index(page1, `href="/`+names[i]+`"`)
		if at < 0 {
			t.Fatalf("page 1 lacks %s", names[i])
		}
		if at < last {
			t.Errorf("%s is out of order", names[i])
		}
		last = at
	}
	if strings.Contains(page1, `href="/`+names[0]+`"`) {
		t.Error("page 1 holds the oldest follower, who belongs on page 2")
	}
	if !strings.Contains(page1, "Newest Name · Lisbon") {
		t.Error("the row lacks the name and location line")
	}
	if !strings.Contains(page1, `hx-delete="/api/v1/users/`+names[19]+`/follow"`) || !strings.Contains(page1, `hx-post="/api/v1/users/`+names[18]+`/follow"`) {
		t.Error("row buttons don't show the viewer's follow state")
	}
	page2 := e.get(t, "/"+e.owner.name+"?tab=followers&page=2", e.viewer.token).Body.String()
	if !strings.Contains(page2, `href="/`+names[0]+`"`) || strings.Contains(page2, `href="/`+names[1]+`"`) {
		t.Error("page 2 does not hold just the oldest follower")
	}

	following := e.get(t, "/"+e.owner.name+"?tab=following", e.viewer.token).Body.String()
	if !strings.Contains(following, e.owner.name+" follows 2 people.") {
		t.Error("following tab lacks its summary")
	}
	if !strings.Contains(following, `href="/`+e.viewer.name+`"`) || !strings.Contains(following, `href="/`+e.other.name+`"`) {
		t.Error("following tab lacks the followed users")
	}
	if strings.Contains(following, `id="follow-`+e.viewer.name+`"`) {
		t.Error("the viewer's own row has a Follow button")
	}
	if !strings.Contains(following, `id="follow-`+e.other.name+`"`) {
		t.Error("another user's row lacks its Follow button")
	}
	for _, page := range []string{page1, page2, following} {
		if strings.Contains(page, "failed sanitization") {
			t.Error("a follow tab holds a blanked attribute")
		}
	}
}

func userIDByName(t *testing.T, e profileEnv, name string) int64 {
	t.Helper()
	var id int64
	if err := e.db.QueryRow(`SELECT id FROM users WHERE username = $1`, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestProfilePages_FollowTabsEmptyStates(t *testing.T) {
	e := newProfileEnv(t)
	if body := e.get(t, "/"+e.owner.name+"?tab=followers", "").Body.String(); !strings.Contains(body, "No followers yet.") {
		t.Error("followers tab lacks its empty state")
	}
	if body := e.get(t, "/"+e.owner.name+"?tab=following", "").Body.String(); !strings.Contains(body, "Not following anyone.") {
		t.Error("following tab lacks its empty state")
	}
}

func TestFollowRoutes_FollowedNotificationInTheInbox(t *testing.T) {
	e := newProfileEnv(t)
	if code := e.send(t, http.MethodPost, "/api/v1/users/"+e.owner.name+"/follow", e.viewer.token, false).StatusCode; code != http.StatusNoContent {
		t.Fatalf("follow = %d", code)
	}
	var id int64
	if err := e.db.QueryRow(`SELECT id FROM notifications WHERE user_id = $1 AND type = 'followed'`, e.owner.id).Scan(&id); err != nil {
		t.Fatalf("no followed notification: %v", err)
	}

	inbox := e.get(t, "/notifications", e.owner.token)
	wantStatus(t, inbox, http.StatusOK)
	body := inbox.Body.String()
	for _, want := range []string{
		`href="/` + e.viewer.name + `"`, "@" + e.viewer.name + " started following you", ">People</h2>",
		`aria-label="Notifications, 1 unread"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("inbox lacks %q", want)
		}
	}
	if strings.Contains(body, ">/</h2>") || strings.Contains(body, "failed sanitization") {
		t.Error("the inbox draws an empty repository heading or a blanked attribute")
	}

	for _, q := range []string{"?q=" + e.viewer.name, "?filter=unread"} {
		if body := e.get(t, "/notifications"+q, e.owner.token).Body.String(); !strings.Contains(body, "started following you") {
			t.Errorf("/notifications%s lacks the followed row", q)
		}
	}
	for _, q := range []string{"?reason=mention", "?repo=" + e.owner.name + "/x", "?filter=saved"} {
		rr := e.get(t, "/notifications"+q, e.owner.token)
		wantStatus(t, rr, http.StatusOK)
		if strings.Contains(rr.Body.String(), "started following you") {
			t.Errorf("/notifications%s lists the followed row", q)
		}
	}

	ids := url.Values{"ids": {strconv.FormatInt(id, 10)}}
	for _, action := range []string{"save", "unsubscribe"} {
		if rr := serve(e.h, browserRequest(http.MethodPost, "/api/v1/notifications/"+action, e.owner.token, ids)); rr.Code != http.StatusNoContent {
			t.Errorf("%s on the followed row = %d, want 204", action, rr.Code)
		}
	}
	if rr := serve(e.h, browserRequest(http.MethodPost, "/api/v1/notifications/done", e.owner.token, ids)); rr.Code != http.StatusNoContent {
		t.Fatalf("mark read = %d, want 204", rr.Code)
	}
	read := e.get(t, "/notifications?filter=read", e.owner.token).Body.String()
	if !strings.Contains(read, "started following you") || !strings.Contains(read, `aria-label="Notifications, none unread"`) {
		t.Error("the read row is missing from the Read filter, or the bell still counts it")
	}
}
