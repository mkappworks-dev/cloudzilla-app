package handler_test

import (
	"html"
	"net/http"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/gitref"
)

func TestPullPage_APushWhileItLoadsDoesNotMixTwoHeads(t *testing.T) {
	f := newStackFixture(t)
	path := f.path + "/pulls/1"
	before := branchHash(t, f.git, "a")
	f.commit(t, "a", "pushed.txt", "pushed\n")
	after := branchHash(t, f.git, "a")

	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for from, to := after, before; ; from, to = to, from {
			if err := gitref.Move(f.git.Storer, "refs/heads/a", from, to); err != nil {
				t.Errorf("move a: %v", err)
				return
			}
			select {
			case <-stop:
				return
			default:
			}
		}
	}()
	defer func() { close(stop); <-done }()

	for range 25 {
		page := html.UnescapeString(requestAPI(f.api, http.MethodGet, path, f.owner.token).Body.String())
		m := mergeValsRE.FindStringSubmatch(page)
		if m == nil {
			t.Fatal("no merge button that names its commits")
		}
		if lists := strings.Contains(page, "a pushed.txt"); lists != (m[1] == after.String()) {
			t.Fatalf("the button names %s, and the page shows the pushed commit: %v", m[1], lists)
		}
	}
}
