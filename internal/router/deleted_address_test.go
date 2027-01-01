package router_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const deletedNumber, neverNumber = 40404, 50505

var itemLists = map[string]string{model.ThreadKindIssue: "issues", model.ThreadKindPull: "pulls", model.ThreadKindDiscussion: "discussions"}

func (p *privateRepo) deletedRecord(kind string, hidden bool) {
	p.t.Helper()
	testutil.Exec(p.t, p.db, `INSERT INTO deleted_conversations (repo_id, kind, number, was_hidden, deleted_by, deleted_at) VALUES ($1, $2, $3, $4, $5, '2026-03-04')`,
		p.repo.ID, kind, deletedNumber, hidden, p.repo.OwnerID)
}

func TestDeletedAddress_SaysWhatTheViewerMayKnow(t *testing.T) {
	p := newPrivateRepo(t)
	_, _, reader := p.user("dr", model.RoleReader)
	owner := p.username(p.repo.OwnerID)
	for kind, list := range itemLists {
		p.deletedRecord(kind, false)
		page := fmt.Sprintf("%s/%s/%d", p.path, list, deletedNumber)
		for _, v := range []viewerCookie{{"signed out", nil}, {"a reader", reader}} {
			rr := p.get(page, v.cookie)
			p.want(rr, http.StatusGone, kind+" as "+v.who)
			if body := rr.Body.String(); !strings.Contains(body, "#40404 was deleted") || !strings.Contains(body, "Mar 4, 2026") || strings.Contains(body, "Only administrators") {
				t.Errorf("%s as %s: %s", kind, v.who, clip(body))
			}
		}
		if body := p.get(page, p.owner).Body.String(); !strings.Contains(body, `by <a href="/`+owner+`"`) {
			t.Errorf("%s: an administrator isn't told who deleted it", kind)
		}
		// A discussion has no JSON route to read it.
		method := map[bool]string{true: http.MethodPatch, false: http.MethodGet}[kind == model.ThreadKindDiscussion]
		api := p.send(method, p.api("/"+list+"/%d", deletedNumber), map[string]any{}, reader)
		if p.want(api, http.StatusGone, kind+" JSON"); !strings.Contains(api.Body.String(), `was deleted"`) {
			t.Errorf("%s JSON: %s", kind, api.Body)
		}
	}
	testutil.Exec(t, p.db, `UPDATE repositories SET private = TRUE WHERE id = $1`, p.repo.ID)
	if rr := p.get(fmt.Sprintf("%s/issues/%d", p.path, deletedNumber), nil); rr.Code != http.StatusNotFound {
		t.Errorf("a deleted issue tells of a private repository: %d", rr.Code)
	}
}

func TestDeletedAddress_HiddenItemIsLikeANumberNeverUsed(t *testing.T) {
	testutil.Parallel(t)
	w := newLeakWorld(t)
	for kind := range itemLists {
		w.deletedRecord(kind, true)
	}
	narrow, _, err := w.svc.AccessToken.Create(context.Background(), w.strangerID, service.NewToken{Name: "narrow", Scopes: []string{"packages:read"}})
	if err != nil {
		t.Fatal(err)
	}
	viewers := []viewerCookie{
		{"signed out", nil}, {"a reader", w.reader}, {"a writer", w.privateRepo.stranger},
		{"a token without the scope", &http.Cookie{Name: w.reader.Name, Value: narrow}},
	}
	named := func(pattern string) string {
		for _, list := range itemLists {
			if strings.Contains(pattern, "/{owner}/{repo}/"+list+"/{number}") {
				return list
			}
		}
		return ""
	}
	seen := map[string]bool{}
	for _, r := range w.routes(func(_, pattern string) bool { return named(pattern) != "" }) {
		list := named(r[1])
		seen[list] = true
		at := func(number int) string {
			path, _ := w.fill(strings.Replace(r[1], "/"+list+"/{number}", "/"+list+"/@", 1), absentTarget(), false)
			return strings.Replace(path, "/@", fmt.Sprintf("/%d", number), 1)
		}
		var body any
		if r[0] != http.MethodGet {
			body = map[string]any{}
		}
		normal := func(number int, who *http.Cookie) string {
			rr := w.send(r[0], at(number), body, who)
			return strings.ReplaceAll(answer(rr, at(number)), fmt.Sprint(number), "NUMBER")
		}
		for _, v := range viewers {
			if got, want := normal(deletedNumber, v.cookie), normal(neverNumber, v.cookie); got != want {
				t.Errorf("%s %s as %s: a hidden deleted item differs from a number never used\n%s", r[0], r[1], v.who, firstDifference(got, want))
			}
		}
		if rr := w.send(r[0], at(deletedNumber), body, w.owner); rr.Code != http.StatusGone {
			t.Errorf("%s %s as the owner: status %d, want 410", r[0], r[1], rr.Code)
		}
	}
	for _, list := range itemLists {
		for _, path := range []string{w.path + "/" + list + "/%d/no-such-page", w.path + "/" + list + "/%d"} {
			for _, v := range viewers {
				normal := func(number int) string {
					rr := w.send(http.MethodDelete, fmt.Sprintf(path, number), nil, v.cookie)
					return strings.ReplaceAll(answer(rr), fmt.Sprint(number), "NUMBER")
				}
				if got, want := normal(deletedNumber), normal(neverNumber); got != want {
					t.Errorf("DELETE %s as %s: an address without a route tells of a hidden deleted item\n%s", path, v.who, firstDifference(got, want))
				}
			}
		}
	}
	if len(seen) != len(itemLists) {
		t.Errorf("only looked at %v", seen)
	}
}

func TestDeletedNumber_IsNeverGivenOutAgain(t *testing.T) {
	p := newPrivateRepo(t)
	for kind := range itemLists {
		p.deletedRecord(kind, false)
	}
	p.branch("fresh", "main", p.strangerID)
	if n := p.openPull("fresh", "main", p.stranger); n != deletedNumber+1 {
		t.Errorf("pull request number %d, want %d", n, deletedNumber+1)
	}
	issue, err := p.svc.Issue.Create(context.Background(), p.repo.OwnerName, p.repo.Name, p.strangerID, "x", "", "public")
	if err != nil || issue.Number != deletedNumber+1 {
		t.Errorf("issue %+v, %v; want number %d", issue, err, deletedNumber+1)
	}
	if n, err := store.NewDiscussionStore(p.db).NextNumber(context.Background(), p.repo.ID); err != nil || n != deletedNumber+1 {
		t.Errorf("discussion number %d, %v; want %d", n, err, deletedNumber+1)
	}
}
