package router_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const askReason = "zqreasonzq has my address"

func (w *deletionWorld) ask(list string, number int, who *http.Cookie) *httptest.ResponseRecorder {
	w.t.Helper()
	return w.post(fmt.Sprintf("%s/%s/%d/deletion-request", w.path, list, number), url.Values{"reason": {askReason}}, who)
}

func (w *deletionWorld) decide(list string, number int, what string, form url.Values, who *http.Cookie) *httptest.ResponseRecorder {
	w.t.Helper()
	if form == nil {
		form = url.Values{}
	}
	return w.post(fmt.Sprintf("%s/%s/%d/deletion-request/%s", w.path, list, number, what), form, who)
}

func (w *deletionWorld) openedBy(who int64, title, visibility string) *model.Issue {
	w.t.Helper()
	i, err := w.svc.Issue.Create(context.Background(), w.repo.OwnerName, w.repo.Name, who, title, "", visibility)
	if err != nil {
		w.t.Fatal(err)
	}
	return i
}

func (w *deletionWorld) requests() int {
	w.t.Helper()
	return w.scan(`SELECT COUNT(*) FROM deletion_requests WHERE repo_id = $1`, w.repo.ID)
}

func TestDeletionRequest_WhoCanAsk(t *testing.T) {
	w := newDeletionWorld(t)
	outsiderID, outsider := w.outsider("author")
	issue := w.openedBy(outsiderID, "mine", "public")
	hidden := w.openedBy(outsiderID, "became private", "public")
	testutil.Exec(t, w.db, `UPDATE issues SET visibility = 'private' WHERE id = $1`, hidden.ID)

	w.want(w.ask("issues", issue.Number, w.stranger), http.StatusForbidden, "a writer who didn't open it")
	w.want(w.ask("issues", issue.Number, w.owner), http.StatusForbidden, "an administrator who didn't open it")
	w.want(w.ask("issues", 9999, outsider), http.StatusNotFound, "a number never used")

	_, other := w.outsider("other")
	missing := w.ask("issues", 9999, other)
	if got := w.ask("issues", hidden.Number, other); got.Code != missing.Code || got.Body.String() != missing.Body.String() {
		t.Errorf("a private issue answers %d %s, a missing one %d %s", got.Code, got.Body, missing.Code, missing.Body)
	}

	off := model.DefaultContributionLevels()
	off.DeletionRequests = false
	if err := w.svc.Contribution.SetLevels(context.Background(), w.repo.ID, off); err != nil {
		t.Fatal(err)
	}
	w.want(w.ask("issues", issue.Number, outsider), http.StatusUnprocessableEntity, "with the setting off")
	if strings.Contains(w.get(fmt.Sprintf("%s/issues/%d", w.path, issue.Number), outsider).Body.String(), "Request deletion") {
		t.Error("the page offers what the setting refuses")
	}
	if err := w.svc.Contribution.SetLevels(context.Background(), w.repo.ID, model.DefaultContributionLevels()); err != nil {
		t.Fatal(err)
	}

	w.ban(outsiderID)
	w.want(w.ask("issues", issue.Number, outsider), http.StatusForbidden, "a banned author")
	if strings.Contains(w.get(fmt.Sprintf("%s/issues/%d", w.path, issue.Number), outsider).Body.String(), "Request deletion") {
		t.Error("the page offers a banned author to ask")
	}
	if n := w.requests(); n != 0 {
		t.Fatalf("%d requests were stored", n)
	}

	own := w.openedBy(w.repo.OwnerID, "the owner's", "public")
	w.want(w.ask("issues", own.Number, w.owner), http.StatusUnprocessableEntity, "an administrator, who deletes directly")
	long := w.post(fmt.Sprintf("%s/issues/%d/deletion-request", w.path, w.openedBy(w.strangerID, "x", "public").Number), url.Values{"reason": {strings.Repeat("é", 501)}}, w.stranger)
	w.want(long, http.StatusUnprocessableEntity, "a reason of 501 characters")
}

func TestDeletionRequest_NoTokenCanAskOrDecide(t *testing.T) {
	w := newDeletionWorld(t)
	issue := w.issue("mine", "", "public")
	for _, tc := range []struct {
		path string
		who  int64
	}{{"", w.strangerID}, {"/withdraw", w.strangerID}, {"/decline", w.repo.OwnerID}} {
		r := httptest.NewRequest(http.MethodPost, fmt.Sprintf("%s/issues/%d/deletion-request%s", w.path, issue.Number, tc.path), nil)
		r.Header.Set("Authorization", "Bearer "+makeJWT(t, tc.who, w.username(tc.who)))
		rr := httptest.NewRecorder()
		w.h.ServeHTTP(rr, r)
		if rr.Code < 400 || w.requests() != 0 {
			t.Errorf("%q with a bearer token: %d, %d requests", tc.path, rr.Code, w.requests())
		}
	}
}

func TestDeletionRequest_OnlyTheAuthorAndAdministratorsKnow(t *testing.T) {
	w := newDeletionWorld(t)
	authorID, author := w.outsider("author")
	issue := w.openedBy(authorID, "zqtitlezq", "public")
	page := fmt.Sprintf("%s/issues/%d", w.path, issue.Number)
	_, visitor := w.outsider("visitor")
	notice := `aria-label="Deletion request"`

	before := map[string]string{}
	for name, who := range map[string]*http.Cookie{"visitor": visitor, "writer": w.stranger, "signed out": nil} {
		before[name] = w.get(page, who).Body.String()
	}
	w.want(w.ask("issues", issue.Number, author), http.StatusSeeOther, "ask")

	for name, who := range map[string]*http.Cookie{"visitor": visitor, "writer": w.stranger, "signed out": nil} {
		body := w.get(page, who).Body.String()
		if strings.Contains(body, notice) || strings.Contains(body, "zqreasonzq") || strings.Contains(body, "asked to delete") {
			t.Errorf("%s learns of the request", name)
		}
		if strings.Contains(before[name], "Request deletion") {
			t.Errorf("%s is offered to ask", name)
		}
	}
	own := w.get(page, author).Body.String()
	if !strings.Contains(own, notice) || !strings.Contains(own, "Withdraw request") || strings.Contains(own, "Decline") {
		t.Error("the author's page doesn't show their request as theirs")
	}
	for name, body := range map[string]string{"the issue": w.get(page, w.owner).Body.String(), "Settings": w.get(w.path+"/settings", w.owner).Body.String()} {
		if !strings.Contains(body, "zqreasonzq") || !strings.Contains(body, page+"/deletion-request/decline") {
			t.Errorf("%s doesn't let the owner decide", name)
		}
	}
	if w.get("/fragments"+page+"/deletion-request/decline", w.stranger).Code != http.StatusForbidden {
		t.Error("a writer opens the dialog to decline")
	}

	var actor, title, address string
	w.scanInto(`SELECT actor_name, subject_title, subject_url FROM notifications WHERE repo_id = $1 AND user_id = $2 AND type = 'deletion_requested'`, []any{w.repo.ID, w.repo.OwnerID}, &actor, &title, &address)
	if title != fmt.Sprintf("issue #%d", issue.Number) || address != page || actor != w.username(authorID) {
		t.Errorf("notification = %q %q %q", actor, title, address)
	}
	if n := w.scan(`SELECT COUNT(*) FROM notifications WHERE repo_id = $1 AND type = 'deletion_requested'`, w.repo.ID); n != 1 {
		t.Errorf("%d notifications, want the owner's only", n)
	}
	inbox := w.get("/notifications", w.owner).Body.String()
	if !strings.Contains(inbox, "asked to delete it") || strings.Contains(inbox, "zqreasonzq") {
		t.Error("the inbox doesn't tell of the request, or tells its reason")
	}
}

func (w *deletionWorld) scanInto(query string, args []any, into ...any) {
	w.t.Helper()
	if err := w.db.QueryRow(query, args...).Scan(into...); err != nil {
		w.t.Fatal(err)
	}
}

func TestDeletionRequest_AskingAgainRenewsTheNotification(t *testing.T) {
	w := newDeletionWorld(t)
	n := w.issue("mine", "", "public").Number
	told := func(where string) int {
		return w.scan(`SELECT COUNT(*) FROM notifications WHERE user_id = $1 AND repo_id = $2 AND type = 'deletion_requested' AND `+where, w.repo.OwnerID, w.repo.ID)
	}
	askAgain := func() {
		w.want(w.decide("issues", n, "withdraw", nil, w.stranger), http.StatusSeeOther, "withdraw")
		w.want(w.ask("issues", n, w.stranger), http.StatusSeeOther, "ask again")
	}
	w.want(w.ask("issues", n, w.stranger), http.StatusSeeOther, "ask")
	testutil.Exec(t, w.db, `UPDATE notifications SET read = TRUE, created_at = NOW() - interval '23 hours' WHERE repo_id = $1`, w.repo.ID)
	askAgain()
	if all, fresh := told("TRUE"), told("NOT read AND created_at > NOW() - interval '1 hour'"); all != 1 || fresh != 1 {
		t.Errorf("%d notifications, %d of them unread and new; want one", all, fresh)
	}

	second := w.issue("also mine", "", "public").Number
	w.want(w.ask("issues", second, w.stranger), http.StatusSeeOther, "ask about another")
	testutil.Exec(t, w.db, `INSERT INTO discussions (repo_id, number, author_id, author_name, category_id, title)
		SELECT $1, $2, $3, 'x', MIN(id), 'same number' FROM discussion_categories`, w.repo.ID, n, w.strangerID)
	w.want(w.ask("discussions", n, w.stranger), http.StatusSeeOther, "ask about a discussion with the number of the issue")
	if all := told("TRUE"); all != 3 {
		t.Errorf("%d notifications about three items", all)
	}

	testutil.Exec(t, w.db, `UPDATE notifications SET created_at = NOW() - interval '25 hours' WHERE repo_id = $1`, w.repo.ID)
	askAgain()
	if all := told("TRUE"); all != 4 {
		t.Errorf("%d notifications after a day, want a new one", all)
	}
}

func TestDeletionRequest_WithdrawnMayAskAgainAndDeclinedMayNot(t *testing.T) {
	w := newDeletionWorld(t)
	issue := w.issue("zqtitlezq", "", "public")
	n := issue.Number

	w.want(w.ask("issues", n, w.stranger), http.StatusSeeOther, "ask")
	w.want(w.ask("issues", n, w.stranger), http.StatusUnprocessableEntity, "ask twice")
	w.want(w.decide("issues", n, "withdraw", nil, w.invited), http.StatusForbidden, "somebody else withdraws")
	w.want(w.decide("issues", n, "withdraw", nil, w.stranger), http.StatusSeeOther, "withdraw")
	w.want(w.decide("issues", n, "withdraw", nil, w.stranger), http.StatusUnprocessableEntity, "withdraw twice")
	w.want(w.ask("issues", n, w.stranger), http.StatusSeeOther, "ask again")

	w.want(w.decide("issues", n, "decline", url.Values{"answer": {"zqanswerzq"}}, w.stranger), http.StatusForbidden, "the author declines")
	w.want(w.decide("issues", n, "decline", url.Values{"answer": {"zqanswerzq"}, "from": {"settings"}}, w.owner), http.StatusSeeOther, "decline")
	w.want(w.decide("issues", n, "decline", nil, w.owner), http.StatusUnprocessableEntity, "decline twice")
	w.want(w.ask("issues", n, w.stranger), http.StatusUnprocessableEntity, "ask after a decline")
	w.want(w.decide("issues", n, "withdraw", nil, w.stranger), http.StatusUnprocessableEntity, "withdraw after a decline")

	page := fmt.Sprintf("%s/issues/%d", w.path, n)
	if body := w.get(page, w.stranger).Body.String(); !strings.Contains(body, "zqanswerzq") || strings.Contains(body, "Request deletion") {
		t.Error("the author doesn't read the answer, or may ask again")
	}
	if strings.Contains(w.get(page, w.invited).Body.String(), "zqanswerzq") {
		t.Error("another writer reads the answer")
	}

	var actorID, userID int64
	var actor, title string
	w.scanInto(`SELECT actor_id, user_id, actor_name, subject_title FROM notifications WHERE repo_id = $1 AND type = 'deletion_declined'`, []any{w.repo.ID}, &actorID, &userID, &actor, &title)
	if userID != w.strangerID || actorID == w.repo.OwnerID || actor == w.username(w.repo.OwnerID) || title != fmt.Sprintf("issue #%d", n) {
		t.Errorf("notification to %d by %d %q about %q", userID, actorID, actor, title)
	}

	w.want(w.delete("issues", n, fmt.Sprint(n), "password1", w.owner), http.StatusSeeOther, "delete after a decline")
	if w.scan(`SELECT COUNT(*) FROM notifications WHERE repo_id = $1 AND type = 'deletion_approved'`, w.repo.ID) != 0 {
		t.Error("a declined request was approved")
	}
	for _, marker := range []string{"zqtitlezq", "zqreasonzq", "zqanswerzq"} {
		if in := w.columnsWith(marker); len(in) > 0 {
			t.Errorf("%s is still in %v", marker, in)
		}
	}
	for _, action := range []string{model.AuditActionDeletionRequest, model.AuditActionDeletionWithdraw, model.AuditActionDeletionDecline} {
		if w.scan(`SELECT COUNT(*) FROM audit_log WHERE action = $1 AND target_id = $2`, action, issue.ID) == 0 {
			t.Errorf("%s isn't in the audit log", action)
		}
	}
}

func TestDeletionRequest_DeletingApprovesIt(t *testing.T) {
	w := newDeletionWorld(t)
	for _, visibility := range []string{"public", "private"} {
		issue := w.issue("zqtitlezq", "", visibility)
		w.want(w.ask("issues", issue.Number, w.stranger), http.StatusSeeOther, "ask")
		rr := w.post(fmt.Sprintf("%s/issues/%d/delete", w.path, issue.Number), url.Values{"confirm_number": {fmt.Sprint(issue.Number)}, "password": {"password1"}, "from": {"settings"}}, w.owner)
		if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != w.path+"/settings#contributions" {
			t.Fatalf("delete from Settings: %d to %q", rr.Code, rr.Header().Get("Location"))
		}
		want := fmt.Sprintf("%s/issues/%d", w.path, issue.Number)
		if visibility == "private" {
			want = w.path + "/issues"
		}
		var address string
		w.scanInto(`SELECT subject_url FROM notifications WHERE repo_id = $1 AND user_id = $2 AND type = 'deletion_approved' AND subject_id = $3`, []any{w.repo.ID, w.strangerID, issue.Number}, &address)
		if address != want {
			t.Errorf("%s: the author is sent to %s, want %s", visibility, address, want)
		}
		if w.requests() != 0 {
			t.Error("the request outlives the issue")
		}
		if visibility == "private" && w.scan(`SELECT COUNT(*) FROM audit_log WHERE action LIKE 'deletion.%' AND metadata->>'repo' = $1 AND (metadata->>'number' = $2 OR target_name LIKE '%#' || $2)`, strings.TrimPrefix(w.path, "/"), fmt.Sprint(issue.Number)) != 0 {
			t.Error("the audit log numbers a request about a private issue")
		}
	}
	for _, marker := range []string{"zqtitlezq", "zqreasonzq"} {
		if in := w.columnsWith(marker); len(in) > 0 {
			t.Errorf("%s is still in %v", marker, in)
		}
	}
	unasked := w.issue("nobody asked", "", "public")
	w.want(w.delete("issues", unasked.Number, fmt.Sprint(unasked.Number), "password1", w.owner), http.StatusSeeOther, "delete")
	if w.scan(`SELECT COUNT(*) FROM notifications WHERE repo_id = $1 AND subject_id = $2 AND type LIKE 'deletion%'`, w.repo.ID, unasked.Number) != 0 {
		t.Error("a deletion nobody asked for notifies")
	}
}

func TestDeletionRequest_EveryKind(t *testing.T) {
	w := newDeletionWorld(t)
	ctx := context.Background()
	testutil.Exec(t, w.db, `UPDATE repositories SET allow_discussions = true WHERE id = $1`, w.repo.ID)
	d, err := w.svc.Discussion.Create(ctx, w.repo.OwnerName, w.repo.Name, w.strangerID, w.username(w.strangerID), int64(w.scan(`SELECT MIN(id) FROM discussion_categories`)), "talk", "")
	if err != nil {
		t.Fatal(err)
	}
	w.branch("work", "main", w.strangerID)
	w.want(w.send(http.MethodPost, w.api("/pulls"), map[string]any{"title": "change", "head_branch": "work", "base_branch": "main"}, w.stranger), http.StatusCreated, "open a pull request")
	pull := w.scan(`SELECT MAX(number) FROM pull_requests WHERE repo_id = $1`, w.repo.ID)

	for _, item := range []struct {
		list   string
		number int
		tabs   []string
	}{{"discussions", d.Number, []string{""}}, {"pulls", pull, []string{"", "/conversation"}}} {
		at := fmt.Sprintf("%s/%s/%d", w.path, item.list, item.number)
		if body := w.get(at, w.stranger).Body.String(); !strings.Contains(body, at+`/deletion-request"`) || !strings.Contains(body, `id="deletion-slot"`) {
			t.Errorf("%s doesn't offer its author to ask", at)
		}
		w.want(w.get("/fragments"+at+"/deletion-request", w.stranger), http.StatusOK, "the dialog")
		w.want(w.ask(item.list, item.number, w.stranger), http.StatusSeeOther, "ask")
		for _, tab := range item.tabs {
			for name, who := range map[string]*http.Cookie{"author": w.stranger, "owner": w.owner} {
				if !strings.Contains(w.get(at+tab, who).Body.String(), `aria-label="Deletion request"`) {
					t.Errorf("%s%s doesn't tell the %s of the request", at, tab, name)
				}
			}
		}
		w.want(w.get("/fragments"+at+"/deletion-request/decline?from=settings", w.owner), http.StatusOK, "the dialog to decline")
	}
	settings := w.get(w.path+"/settings", w.owner).Body.String()
	if !strings.Contains(settings, "Discussion · ") || !strings.Contains(settings, "Pull request · ") {
		t.Error("Settings doesn't list both requests")
	}
}
