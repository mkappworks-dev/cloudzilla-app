package router_test

import (
	"net/http"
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
	target := "/api/users/" + e.owner.name + "/follow"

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
	if code := e.send(t, http.MethodPost, "/api/users/"+e.owner.name+"/follow", e.owner.token, false).StatusCode; code != http.StatusUnprocessableEntity {
		t.Errorf("self-follow = %d, want 422", code)
	}
	if code := e.send(t, http.MethodPost, "/api/users/nobody_"+e.suffix+"/follow", e.owner.token, false).StatusCode; code != http.StatusNotFound {
		t.Errorf("unknown user = %d, want 404", code)
	}
}

func TestFollowRoutes_HTMXSwapsButtonAndCounts(t *testing.T) {
	e := newProfileEnv(t)
	target := "/api/users/" + e.owner.name + "/follow"

	rr := serve(e.h, htmxRequest(browserRequest(http.MethodPost, target, e.viewer.token, nil)))
	wantStatus(t, rr, http.StatusOK)
	body := rr.Body.String()
	for _, want := range []string{
		`id="follow-` + e.owner.name + `"`, `aria-pressed="true"`, `hx-delete="` + target + `"`, "Following", "Unfollow",
		`id="followers-count-` + e.owner.name + `" hx-swap-oob="true"`, `>1</span> follower</span>`,
		`id="following-count-` + e.viewer.name + `" hx-swap-oob="true"`, `>1</span> following</span>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("follow response lacks %q: %s", want, body)
		}
	}

	rr = serve(e.h, htmxRequest(browserRequest(http.MethodDelete, target, e.viewer.token, nil)))
	wantStatus(t, rr, http.StatusOK)
	body = rr.Body.String()
	for _, want := range []string{`aria-pressed="false"`, `hx-post="` + target + `"`, `>0</span> followers</span>`, `>0</span> following</span>`} {
		if !strings.Contains(body, want) {
			t.Errorf("unfollow response lacks %q: %s", want, body)
		}
	}
	if strings.Contains(body, "failed sanitization") {
		t.Error("the fragment holds a blanked attribute")
	}
}

func TestProfilePages_FollowButtonAndCounts(t *testing.T) {
	e := newProfileEnv(t)
	testutil.Exec(t, e.db, `INSERT INTO user_follows (follower_id, followee_id) VALUES ($1, $2), ($3, $2), ($2, $3)`, e.viewer.id, e.owner.id, e.other.id)
	profile := "/" + e.owner.name
	followURL := `/api/users/` + e.owner.name + `/follow"`

	own := e.get(t, profile, e.owner.token).Body.String()
	if strings.Contains(own, "data-follow") {
		t.Error("your own profile shows a Follow button")
	}
	for _, want := range []string{
		`href="` + profile + `?tab=followers"`, `href="` + profile + `?tab=following"`,
		`id="followers-count-` + e.owner.name + `"><span class="font-semibold text-foreground">2</span> followers`,
		`id="following-count-` + e.owner.name + `"><span class="font-semibold text-foreground">1</span> following`,
		"Edit profile",
	} {
		if !strings.Contains(own, want) {
			t.Errorf("own profile lacks %q", want)
		}
	}

	following := e.get(t, profile, e.viewer.token).Body.String()
	if !strings.Contains(following, `hx-delete="`+followURL) || !strings.Contains(following, `aria-pressed="true"`) {
		t.Error("a follower's view lacks the pressed Following button")
	}
	if strings.Contains(following, "Edit profile") {
		t.Error("another user's profile shows Edit profile")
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
