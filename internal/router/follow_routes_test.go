package router_test

import (
	"net/http"
	"testing"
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
