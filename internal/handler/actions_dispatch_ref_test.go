package handler_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestActionsDispatch_AWriterStartsABranchOrATagOnly(t *testing.T) {
	e := newDispatchEnv(t)
	main, err := e.r.git.Reference(mainRef, true)
	if err != nil {
		t.Fatal(err)
	}
	tip := main.Hash()
	c := testutil.NewPushClient(t, e.r.git)
	forked := c.Commit(tip, map[string]string{".cloudzilla/workflows/plain.yml": "on: workflow_dispatch\njobs:\n  go:\n    runs-on: x\n    steps:\n      - run: steal\n"}, "from a fork")
	e.push(t, c, &packp.Command{Name: "refs/heads/theirs", New: forked})
	for name, sha := range map[plumbing.ReferenceName]plumbing.Hash{
		"refs/pull/7/head":                               forked,
		"refs/heads/refs/pull/7/head":                    tip,
		plumbing.NewBranchReferenceName(forked.String()): tip,
		"refs/heads/topic/x":                             tip,
		"refs/tags/light":                                tip,
		"refs/heads/both":                                tip,
		"refs/tags/both":                                 e.r.mainTip,
	} {
		if err := e.r.git.Storer.SetReference(plumbing.NewHashReference(name, sha)); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.r.git.Storer.RemoveReference("refs/heads/theirs"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.r.git.CreateTag("annotated", tip, &gogit.CreateTagOptions{Message: "a", Tagger: &object.Signature{Name: "t", Email: "t@example.test"}}); err != nil {
		t.Fatal(err)
	}

	runs := func() (n int) {
		t.Helper()
		if err := e.db.QueryRow(`SELECT count(*) FROM workflow_runs WHERE repo_id = $1`, e.r.id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	viaAPI := func(ref string) (started bool, says string) {
		t.Helper()
		rr := e.call(t, http.MethodPost, "/api/v1/repos"+e.base()+"/dispatch", e.writer.token, map[string]string{"workflow": "plain.yml", "ref": ref})
		if rr.Code != http.StatusCreated && rr.Code != http.StatusUnprocessableEntity {
			t.Errorf("api %q = %d %s", ref, rr.Code, rr.Body)
		}
		return rr.Code == http.StatusCreated, rr.Body.String()
	}
	viaForm := func(ref string) (started bool, says string) {
		t.Helper()
		rr := e.dispatch(url.Values{"workflow": {"plain.yml"}, "ref": {ref}})
		to := rr.Header().Get("Location")
		if rr.Code != http.StatusSeeOther {
			t.Errorf("form %q = %d %s", ref, rr.Code, rr.Body)
		}
		if strings.HasPrefix(to, e.base()+"/runs/") {
			return true, ""
		}
		return false, e.get(t, to, e.writer.token, http.StatusOK)
	}

	for _, door := range []struct {
		name             string
		dispatch         func(string) (bool, string)
		notARef, unknown string
	}{
		{"api", viaAPI, "you can only dispatch a branch or a tag, by its short name", "unknown branch or tag"},
		{"form", viaForm, "Only a branch or a tag can be run by hand", "That branch or tag does not exist."},
	} {
		for ref, full := range map[string]string{
			"main": "refs/heads/main", "topic/x": "refs/heads/topic/x", "both": "refs/heads/both",
			"light": "refs/tags/light", "annotated": "refs/tags/annotated",
		} {
			before := runs()
			if ok, says := door.dispatch(ref); !ok || runs() != before+1 {
				t.Errorf("%s: %q did not start one run: %.200s", door.name, ref, says)
				continue
			}
			var gotRef, gotSHA string
			if err := e.db.QueryRow(`SELECT ref, sha FROM workflow_runs WHERE repo_id = $1 ORDER BY id DESC LIMIT 1`, e.r.id).Scan(&gotRef, &gotSHA); err != nil {
				t.Fatal(err)
			}
			if gotRef != full || gotSHA != tip.String() {
				t.Errorf("%s: %q ran %s at %s, want %s at %s", door.name, ref, gotRef, gotSHA, full, tip)
			}
		}
		for ref, want := range map[string]string{
			tip.String():                     door.notARef,
			forked.String():                  door.notARef,
			strings.ToUpper(forked.String()): door.notARef,
			"refs/pull/7/head":               door.notARef,
			"refs/heads/main":                door.notARef,
			"../pull/7/head":                 door.unknown,
			"pull/7/head":                    door.unknown,
			forked.String()[:12]:             door.unknown,
			"gone":                           door.unknown,
		} {
			before := runs()
			if ok, says := door.dispatch(ref); ok || runs() != before || !strings.Contains(says, want) {
				t.Errorf("%s: %q started = %v, runs %d -> %d, want it refused with %q", door.name, ref, ok, before, runs(), want)
			}
		}
	}

	rr := e.dispatch(url.Values{"workflow": {"release.yml"}, "ref": {forked.String()}})
	if to := rr.Header().Get("Location"); !strings.HasSuffix(to, "?err=not_a_ref") {
		t.Errorf("release.yml at a commit = %d %q", rr.Code, to)
	}
	fields := e.get(t, e.base()+"/dispatch/fields?workflow=release.yml&ref="+forked.String(), e.writer.token, http.StatusOK)
	mustContain(t, fields, "Only a branch or a tag can be run by hand")
	mustNotContain(t, fields, `name="inputs.`)
}
