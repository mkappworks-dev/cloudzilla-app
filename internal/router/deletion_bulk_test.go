package router_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (w *deletionWorld) deleteSeveral(list, typed string, who *http.Cookie, ids ...int64) *httptest.ResponseRecorder {
	w.t.Helper()
	form := url.Values{"confirm_count": {typed}, "password": {"password1"}, "return": {w.path + "/" + list + "?q=is%3Aclosed"}}
	for _, id := range ids {
		form.Add("ids", strconv.FormatInt(id, 10))
	}
	return w.post(w.path+"/"+list+"/delete", form, who)
}

func (w *deletionWorld) severalDialog(list string, ids ...int64) string {
	w.t.Helper()
	q := url.Values{}
	for _, id := range ids {
		q.Add("ids", strconv.FormatInt(id, 10))
	}
	rr := w.get("/fragments"+w.path+"/"+list+"/delete?"+q.Encode(), w.owner)
	w.want(rr, http.StatusOK, "the dialog")
	return rr.Body.String()
}

func (w *deletionWorld) left(table string) int {
	w.t.Helper()
	return w.scan(`SELECT COUNT(*) FROM `+table+` WHERE repo_id = $1`, w.repo.ID)
}

func TestDeleteSeveral_Issues(t *testing.T) {
	w := newDeletionWorld(t)
	one, two, kept := w.issue("one", "", "public"), w.issue("two", "", "private"), w.issue("kept", "", "public")
	otherRepo := testutil.SeedRepo(t, w.db, w.repo.OwnerID, w.repo.OwnerName, "other"+testutil.UniqueSuffix(t))
	elsewhere := int64(w.scan(`INSERT INTO issues (repo_id, number, author_id, title) VALUES ($1, 1, $2, 'elsewhere') RETURNING id`, otherRepo, w.strangerID))
	before := w.left("issues")

	w.want(w.deleteSeveral("issues", "2", w.stranger, one.ID, two.ID), http.StatusForbidden, "a writer")
	w.want(w.get(fmt.Sprintf("/fragments%s/issues/delete?ids=%d", w.path, one.ID), w.stranger), http.StatusForbidden, "the dialog for a writer")
	w.want(w.deleteSeveral("issues", "3", w.owner, one.ID, two.ID), http.StatusUnprocessableEntity, "a wrong count")
	w.want(w.deleteSeveral("issues", "0", w.owner), http.StatusBadRequest, "nothing selected")
	many := make([]int64, service.MaxBulkItems+1)
	for i := range many {
		many[i] = one.ID + int64(i)
	}
	w.want(w.deleteSeveral("issues", strconv.Itoa(len(many)), w.owner, many...), http.StatusBadRequest, "too many")
	if w.left("issues") != before {
		t.Fatal("a refused request deleted something")
	}

	if dialog := w.severalDialog("issues", one.ID, two.ID, elsewhere); !strings.Contains(dialog, "Delete 2 issues for good?") || strings.Contains(dialog, "elsewhere") {
		t.Error("the dialog doesn't list the two issues of this repository alone")
	}
	rr := w.deleteSeveral("issues", "3", w.owner, one.ID, two.ID, elsewhere)
	w.want(rr, http.StatusSeeOther, "delete")
	if to := rr.Header().Get("Location"); to != w.path+"/issues?q=is%3Aclosed" {
		t.Errorf("went to %s", to)
	}
	if w.left("issues") != before-2 || w.scan(`SELECT COUNT(*) FROM issues WHERE id = ANY($1)`, []int64{kept.ID, elsewhere}) != 2 {
		t.Error("something else than the two issues went")
	}
	if n := w.scan(`SELECT COUNT(*) FROM audit_log WHERE action = 'issue.delete' AND metadata->>'repo' = $1`, w.repo.OwnerName+"/"+w.repo.Name); n != 2 {
		t.Errorf("%d audit entries, want one for each", n)
	}
}

func TestDeleteSeveral_AFailureIsNamedAndTheOthersGo(t *testing.T) {
	w := newDeletionWorld(t)
	first, stuck, last := w.issue("first", "", "public"), w.issue("stuck", "", "public"), w.issue("last", "", "public")
	testutil.Exec(t, w.db, `INSERT INTO deleted_conversations (repo_id, kind, number, was_hidden) VALUES ($1, 'issue', $2, FALSE)`, w.repo.ID, stuck.Number)

	rr := w.deleteSeveral("issues", "3", w.owner, first.ID, stuck.ID, last.ID)
	w.want(rr, http.StatusInternalServerError, "delete")
	if body := rr.Body.String(); !strings.Contains(body, fmt.Sprintf("2 issues deleted; failed to delete #%d", stuck.Number)) {
		t.Errorf("the answer: %s", body)
	}
	if n := w.scan(`SELECT COUNT(*) FROM issues WHERE id = ANY($1)`, []int64{first.ID, last.ID}); n != 0 {
		t.Errorf("%d of the others are still there", n)
	}
}

func TestDeleteSeveral_AWholeStackMovesNoBranch(t *testing.T) {
	w := newDeletionWorld(t)
	var ids []int64
	tips := map[string]string{}
	base := "main"
	for _, b := range []string{"a", "b", "c"} {
		w.branch(b, base, w.strangerID)
		ids = append(ids, w.pull(w.openPull(b, base, w.stranger)).ID)
		tips[b], base = w.tip(b), b
	}
	above := fmt.Sprintf("#%d is stacked on this selection.", w.scan(`SELECT number FROM pull_requests WHERE id = $1`, ids[2]))
	if dialog := w.severalDialog("pulls", ids[0], ids[1]); !strings.Contains(dialog, above) {
		t.Error("the dialog doesn't warn about the member above")
	}
	if dialog := w.severalDialog("pulls", ids...); strings.Contains(dialog, "stacked on") {
		t.Error("the dialog warns about a member that goes too")
	}

	w.want(w.deleteSeveral("pulls", "3", w.owner, ids...), http.StatusSeeOther, "delete")
	if w.left("pull_requests") != 0 {
		t.Error("a member is still there")
	}
	for b, tip := range tips {
		if w.tip(b) != tip {
			t.Errorf("%s was rewritten", b)
		}
	}
}

func TestDeleteSeveral_OnlyAdministratorsSeeTheButton(t *testing.T) {
	w := newDeletionWorld(t)
	w.issue("one", "", "public")
	w.branch("a", "main", w.strangerID)
	w.openPull("a", "main", w.stranger)
	for _, list := range []string{"issues", "pulls"} {
		for who, want := range map[*http.Cookie]bool{w.owner: true, w.stranger: false} {
			page := w.get(w.path+"/"+list, who).Body.String()
			if !strings.Contains(page, "data-bulk-select") {
				t.Fatalf("%s: no selection", list)
			}
			if got := strings.Contains(page, "/fragments"+w.path+"/"+list+"/delete"); got != want {
				t.Errorf("%s: the button is there: %v, want %v", list, got, want)
			}
		}
	}
}
