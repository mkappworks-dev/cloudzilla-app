package requester

import (
	"context"
	"testing"
)

func TestFor(t *testing.T) {
	from := Requester{IP: "203.0.113.9", UserAgent: "ua"}
	anonymous := With(context.Background(), from)
	signedIn := WithUser(anonymous, 7)
	for _, tc := range []struct {
		name  string
		ctx   context.Context
		actor int64
		want  string
	}{
		{"the person who sent it", signedIn, 7, from.IP},
		{"the same work once the request is over", context.WithoutCancel(signedIn), 7, from.IP},
		{"somebody else", signedIn, 8, ""},
		{"no account", signedIn, 0, from.IP},
		{"an account in a request that isn't signed in", anonymous, 7, ""},
		{"background work", context.Background(), 7, ""},
		{"a user without a request", WithUser(context.Background(), 7), 7, ""},
	} {
		if got := For(tc.ctx, tc.actor); got.IP != tc.want || (got.UserAgent != "") != (tc.want != "") {
			t.Errorf("%s: %+v, want %q", tc.name, got, tc.want)
		}
	}
}
