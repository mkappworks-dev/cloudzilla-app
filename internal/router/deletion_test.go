package router_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const goneMarker = "zqgonezq"

type stubbornStorage struct {
	storage.Backend
	refuses atomic.Bool
}

func (s *stubbornStorage) Delete(ctx context.Context, key string) error {
	if s.refuses.Load() {
		return errors.New("storage is down")
	}
	return s.Backend.Delete(ctx, key)
}

type deletionWorld struct {
	*privateRepo
	objects *stubbornStorage
}

func newDeletionWorld(t *testing.T) *deletionWorld {
	t.Helper()
	return deletionWorldIn(newPrivateRepo(t))
}

func deletionWorldIn(p *privateRepo) *deletionWorld {
	t := p.t
	t.Helper()
	local, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := &deletionWorld{p, &stubbornStorage{Backend: local}}
	p.svc.WithStorage(w.objects)
	from, _ := testutil.SeedUserWithPassword(t, p.db, "pw"+testutil.UniqueSuffix(t), "password1")
	testutil.Exec(t, p.db, `UPDATE users SET password_hash = (SELECT password_hash FROM users WHERE id = $1) WHERE id = $2`, from, p.repo.OwnerID)
	return w
}

func (w *deletionWorld) image() *model.Attachment {
	w.t.Helper()
	const pixel = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="
	raw, _ := base64.StdEncoding.DecodeString(pixel)
	a, err := w.svc.Attachment.Upload(context.Background(), w.repo.ID, w.repo.OwnerID, bytes.NewReader(raw))
	if err != nil {
		w.t.Fatal(err)
	}
	return a
}

func (w *deletionWorld) stored(a *model.Attachment) bool {
	r, err := w.objects.Get(context.Background(), a.StorageKey)
	if err != nil {
		return false
	}
	_ = r.Close()
	return true
}

func (w *deletionWorld) issue(title, body, visibility string) *model.Issue {
	w.t.Helper()
	i, err := w.svc.Issue.Create(context.Background(), w.repo.OwnerName, w.repo.Name, w.strangerID, title, body, visibility)
	if err != nil {
		w.t.Fatal(err)
	}
	return i
}

func (w *deletionWorld) delete(list string, number int, typed, password string, who *http.Cookie) *httptest.ResponseRecorder {
	w.t.Helper()
	return w.post(fmt.Sprintf("%s/%s/%d/delete", w.path, list, number), url.Values{"confirm_number": {typed}, "password": {password}}, who)
}

// columnsWith names every column of the database that holds marker.
func (w *deletionWorld) columnsWith(marker string) []string {
	w.t.Helper()
	rows, err := w.db.Query(`SELECT c.table_name, c.column_name, c.data_type FROM information_schema.columns c JOIN information_schema.tables t USING (table_schema, table_name)
		WHERE c.table_schema = 'public' AND t.table_type = 'BASE TABLE' AND c.data_type IN ('text', 'character varying', 'json', 'jsonb', 'tsvector', 'bytea', 'ARRAY')`)
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var tests []string
	for rows.Next() {
		var table, column, kind string
		if err := rows.Scan(&table, &column, &kind); err != nil {
			w.t.Fatal(err)
		}
		text := `"` + column + `"::text`
		if kind == "bytea" {
			text = `encode("` + column + `", 'escape')`
		}
		tests = append(tests, fmt.Sprintf(`SELECT '%s.%s' WHERE EXISTS (SELECT 1 FROM "%s" WHERE %s ILIKE $1)`, table, column, table, text))
	}
	if err := rows.Err(); err != nil {
		w.t.Fatal(err)
	}
	found, err := w.db.Query(strings.Join(tests, " UNION ALL "), "%"+marker+"%")
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() { _ = found.Close() }()
	var out []string
	for found.Next() {
		var name string
		if err := found.Scan(&name); err != nil {
			w.t.Fatal(err)
		}
		out = append(out, name)
	}
	if err := found.Err(); err != nil {
		w.t.Fatal(err)
	}
	return out
}

func TestDeleteIssue_LeavesNothingOfItsText(t *testing.T) {
	w := newDeletionWorld(t)
	ctx, marker := context.Background(), goneMarker+testutil.UniqueSuffix(t)
	marker = strings.ReplaceAll(marker, "_", "")
	w.listen()
	own, shared, quoted, elsewhere := w.image(), w.image(), w.image(), w.image()
	other := testutil.SeedRepo(t, w.db, w.strangerID, w.username(w.strangerID), testutil.UniqueSuffix(t))
	testutil.Exec(t, w.db, `UPDATE attachments SET repo_id = $1 WHERE token = $2`, other, elsewhere.Token)
	w.issue("keeps an image", shared.URL(), "public")
	issue := w.issue(marker, marker+" "+own.URL()+" "+shared.URL()+" "+elsewhere.URL(), "public")
	testutil.Exec(t, w.db, `UPDATE issues SET search_vector = to_tsvector('english', title || ' ' || body) WHERE id = $1`, issue.ID)
	at := fmt.Sprintf("/issues/%d", issue.Number)
	w.want(w.post(w.api("%s/comments", at), url.Values{"body": {marker + " " + quoted.URL()}}, w.invited), http.StatusSeeOther, "comment")
	testutil.Exec(t, w.db, `INSERT INTO deletion_requests (repo_id, kind, number, requested_by, reason) VALUES ($1, 'issue', $2, $3, $4)`, w.repo.ID, issue.Number, w.strangerID, marker)
	testutil.Exec(t, w.db, `INSERT INTO saved_threads (user_id, repo_id, kind, number) VALUES ($1, $2, 'issue', $3)`, w.strangerID, w.repo.ID, issue.Number)
	w.eventually("the delivery, feed entry and notification of the comment", func() bool {
		return w.scan(`SELECT COUNT(*) FROM webhook_deliveries WHERE subject_repo_id = $1 AND subject_kind = 'issue' AND subject_number = $2`, w.repo.ID, issue.Number) > 0 &&
			w.scan(`SELECT COUNT(*) FROM events WHERE issue_id = $1`, issue.ID) > 0 &&
			w.scan(`SELECT COUNT(*) FROM notifications WHERE repo_id = $1 AND subject_kind = 'issue' AND subject_id = $2`, w.repo.ID, issue.Number) > 0
	})
	if in := w.columnsWith(marker); len(in) < 6 {
		t.Fatalf("the marker is only in %v before the deletion", in)
	}

	number := fmt.Sprint(issue.Number)
	token, _, err := w.svc.AccessToken.Create(ctx, w.repo.OwnerID, service.NewToken{Name: "all", Scopes: []string{"repo:write"}})
	if err != nil {
		t.Fatal(err)
	}
	workflow, _ := testutil.SeedWorkflowToken(t, w.db, testutil.WorkflowJobSeed{RepoID: w.repo.ID})
	w.want(w.delete("issues", issue.Number, number, "password1", w.stranger), http.StatusForbidden, "a writer")
	w.want(w.delete("issues", issue.Number, number, "password1", &http.Cookie{Name: "cz_token", Value: token}), http.StatusForbidden, "an access token as a cookie")
	for who, bearer := range map[string]string{"an access token": token, "the Workflow token": workflow} {
		req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("%s/issues/%s/delete", w.path, number), strings.NewReader("confirm_number="+number+"&password=password1"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Authorization", "Bearer "+bearer)
		if rr := serve(w.h, req); rr.Code != http.StatusForbidden && rr.Code != http.StatusNotFound {
			t.Errorf("%s: %d %s", who, rr.Code, rr.Body)
		}
	}
	w.want(w.delete("issues", issue.Number, "999", "wrong", w.owner), http.StatusUnprocessableEntity, "a wrong number")
	w.want(w.delete("issues", issue.Number, number, "wrong", w.owner), http.StatusForbidden, "a wrong password")
	w.want(w.get(w.path+at, w.owner), http.StatusOK, "the issue after the refusals")

	w.want(w.delete("issues", issue.Number, "#"+number, "password1", w.owner), http.StatusSeeOther, "delete")
	w.want(w.get(w.path+at, nil), http.StatusGone, "the old address")
	if in := w.columnsWith(marker); len(in) > 0 {
		t.Errorf("the marker is still in %v", in)
	}
	if n := w.scan(`SELECT (SELECT COUNT(*) FROM saved_threads WHERE repo_id = $1 AND number = $2) + (SELECT COUNT(*) FROM thread_subscriptions WHERE repo_id = $1 AND kind = 'issue' AND number = $2)`, w.repo.ID, issue.Number); n != 0 {
		t.Errorf("%d subscriptions or saved threads left", n)
	}
	if w.stored(own) || w.stored(quoted) || !w.stored(shared) {
		t.Errorf("images: own %v, in a comment %v, shared %v; want only the shared one", w.stored(own), w.stored(quoted), w.stored(shared))
	}
	if !w.stored(elsewhere) {
		t.Error("an image of another repository that nothing there names yet is gone")
	}
	if n := w.scan(`SELECT COUNT(*) FROM audit_log WHERE action = 'issue.delete' AND target_name = $1 AND metadata->>'author' = $2`, w.repo.OwnerName+"/"+w.repo.Name+"#"+number, w.username(w.strangerID)); n != 1 {
		t.Errorf("%d audit entries", n)
	}
}

func TestDeleteIssue_PrivateLeavesNoNumberInTheAuditLog(t *testing.T) {
	w := newDeletionWorld(t)
	issue := w.issue("quiet", "", "private")
	w.want(w.delete("issues", issue.Number, fmt.Sprint(issue.Number), "password1", w.owner), http.StatusSeeOther, "delete")
	w.want(w.get(fmt.Sprintf("%s/issues/%d", w.path, issue.Number), w.stranger), http.StatusNotFound, "a writer at the old address")
	w.want(w.get(fmt.Sprintf("%s/issues/%d", w.path, issue.Number), w.owner), http.StatusGone, "the owner at the old address")
	if n := w.scan(`SELECT COUNT(*) FROM audit_log WHERE action = 'issue.delete' AND target_id IS NULL AND target_name = $1 AND metadata->>'number' = '(private issue)' AND NOT metadata ? 'author'`, w.repo.OwnerName+"/"+w.repo.Name); n != 1 {
		t.Errorf("%d masked audit entries", n)
	}
}

func TestDeleteDiscussion_FailedCleanupIsDoneByTheSweep(t *testing.T) {
	w := newDeletionWorld(t)
	ctx, marker := context.Background(), strings.ReplaceAll(goneMarker+testutil.UniqueSuffix(t), "_", "")
	image := w.image()
	categories, err := w.svc.Discussion.ListCategories(ctx)
	if err != nil || len(categories) == 0 {
		t.Fatalf("categories: %v, %v", categories, err)
	}
	d, err := w.svc.Discussion.Create(ctx, w.repo.OwnerName, w.repo.Name, w.strangerID, "x", categories[0].ID, marker, marker)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Discussion.CreateReply(ctx, *d, w.strangerID, "x", marker+" "+image.URL(), nil); err != nil {
		t.Fatal(err)
	}

	w.objects.refuses.Store(true)
	w.want(w.delete("discussions", d.Number, fmt.Sprint(d.Number), "password1", w.owner), http.StatusSeeOther, "delete")
	w.want(w.get(image.URL(), w.owner), http.StatusNotFound, "the image while its file is still there")
	if in := w.columnsWith(marker); len(in) > 0 {
		t.Errorf("the marker is still in %v", in)
	}
	if !w.stored(image) || w.svc.Deletion.Sweep(ctx) == nil {
		t.Error("the refused file is gone, or the sweep calls it done")
	}
	w.objects.refuses.Store(false)
	if err := w.svc.Deletion.Sweep(ctx); err != nil || w.stored(image) {
		t.Errorf("after the sweep: %v, file there %v", err, w.stored(image))
	}
	if n := w.scan(`SELECT COUNT(*) FROM deleted_conversations WHERE repo_id = $1 AND cleanup IS NOT NULL`, w.repo.ID); n != 0 {
		t.Error("the cleanup is still queued")
	}
}

func TestDelete_WritersThatRunDuringItLeaveNothing(t *testing.T) {
	w := newDeletionWorld(t)
	ctx := context.Background()
	issue := w.issue("racing", "", "public")
	testutil.Exec(t, w.db, `INSERT INTO webhooks (repo_id, url, events) VALUES ($1, 'http://127.0.0.1:1/hook', 'issues')`, w.repo.ID)
	hook := int64(w.scan(`SELECT id FROM webhooks WHERE repo_id = $1`, w.repo.ID))
	count := func() int {
		return w.scan(`SELECT (SELECT COUNT(*) FROM events WHERE repo_id = $1) + (SELECT COUNT(*) FROM notifications WHERE repo_id = $1) + (SELECT COUNT(*) FROM webhook_deliveries WHERE webhook_id = $2)
			+ (SELECT COUNT(*) FROM thread_subscriptions WHERE repo_id = $1 AND number = $3)`, w.repo.ID, hook, issue.Number)
	}
	testutil.Exec(t, w.db, `DELETE FROM thread_subscriptions WHERE repo_id = $1`, w.repo.ID)
	before := count()

	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, step := range []string{
		`SELECT id FROM issues WHERE id = $1 FOR UPDATE`,
		`INSERT INTO deleted_conversations (repo_id, kind, number, was_hidden) SELECT repo_id, 'issue', number, FALSE FROM issues WHERE id = $1`,
		`DELETE FROM issues WHERE id = $1`,
	} {
		if _, err := tx.ExecContext(ctx, step, issue.ID); err != nil {
			t.Fatal(err)
		}
	}
	subject := model.WebhookSubject{RepoID: w.repo.ID, Kind: model.ThreadKindIssue, Number: int64(issue.Number)}
	writers := map[string]func() error{
		"feed": func() error {
			return store.NewEventStore(w.db).Record(ctx, &model.Event{ActorID: w.strangerID, ActorName: "x", RepoID: &w.repo.ID, EventType: model.EventIssueOpened, Payload: []byte(fmt.Sprintf(`{"number":%d}`, issue.Number))})
		},
		"notification": func() error {
			err := store.NewNotificationStore(w.db).Create(ctx, &model.Notification{UserID: w.repo.OwnerID, ActorID: w.strangerID, Type: model.NotifIssueClosed, RepoID: w.repo.ID, SubjectID: int64(issue.Number), SubjectKind: model.ThreadKindIssue})
			if errors.Is(err, store.ErrNoInbox) {
				return nil
			}
			return err
		},
		"delivery": func() error {
			return store.NewWebhookStore(w.db).LogDelivery(ctx, &model.WebhookDelivery{WebhookID: hook, Event: "issues", Payload: "{}", Subject: subject})
		},
		"subscription": func() error {
			return w.svc.ThreadSubscription.Set(ctx, w.strangerID, w.repo.ID, model.ThreadKindIssue, int64(issue.Number), model.ThreadStateSubscribed)
		},
	}
	type outcome struct {
		who string
		err error
	}
	done := make(chan outcome, len(writers))
	for who, write := range writers {
		go func() { done <- outcome{who, write()} }()
	}
	select {
	case o := <-done:
		t.Errorf("%s didn't wait for the deletion: %v", o.who, o.err)
		done <- o
	case <-time.After(200 * time.Millisecond):
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	for range writers {
		if o := <-done; o.err != nil {
			t.Errorf("%s: %v", o.who, o.err)
		}
	}
	if after := count(); after != before {
		t.Errorf("%d rows about the deleted issue were written", after-before)
	}
}
