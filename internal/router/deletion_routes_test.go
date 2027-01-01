package router_test

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// export is every file of a new account export.
func (w *deletionWorld) export(user int64) string {
	w.t.Helper()
	ctx := context.Background()
	testutil.Exec(w.t, w.db, `DELETE FROM account_exports WHERE user_id = $1`, user)
	if _, err := w.svc.Export.Request(ctx, user); err != nil {
		w.t.Fatal(err)
	}
	run, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { w.svc.Export.Run(run); close(done) }()
	defer func() { cancel(); <-done }()
	var e *model.AccountExport
	w.eventually("the export", func() bool {
		e, _ = w.svc.Export.Latest(ctx, user)
		return e != nil && e.Status == model.ExportReady
	})
	r, err := w.svc.Export.Open(ctx, user, e.ID)
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	b, err := io.ReadAll(r)
	if err != nil {
		w.t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		w.t.Fatal(err)
	}
	var out strings.Builder
	for _, f := range z.File {
		c, err := f.Open()
		if err != nil {
			w.t.Fatal(err)
		}
		_, err = io.Copy(&out, c)
		_ = c.Close()
		if err != nil {
			w.t.Fatal(err)
		}
	}
	return out.String()
}

func TestDelete_NoRouteTellsOfIt(t *testing.T) {
	testutil.Parallel(t)
	leak := newLeakWorld(t)
	w := deletionWorldIn(leak.privateRepo)
	ctx := context.Background()
	// Searched for by the first word and found by the second, because a page repeats what was asked for.
	const asked = "zqaskedzq"
	marker := "zqtoldzq" + strings.ReplaceAll(testutil.UniqueSuffix(t), "_", "")
	text := asked + " " + marker

	issue := w.issue(text, text, "public")
	w.want(w.post(w.api("/issues/%d/comments", issue.Number), url.Values{"body": {text}}, w.invited), http.StatusSeeOther, "comment on the issue")
	d, err := w.svc.Discussion.Create(ctx, w.repo.OwnerName, w.repo.Name, w.strangerID, w.username(w.strangerID), int64(w.scan(`SELECT MIN(id) FROM discussion_categories`)), text, text)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Discussion.CreateReply(ctx, *d, w.invitedID, "x", text, nil); err != nil {
		t.Fatal(err)
	}
	w.branch("gone", "main", w.strangerID)
	rr := w.send(http.MethodPost, w.api("/pulls"), map[string]any{"title": text, "body": text, "head_branch": "gone", "base_branch": "main"}, w.stranger)
	w.want(rr, http.StatusCreated, "open")
	pull := w.pull(w.scan(`SELECT number FROM pull_requests WHERE repo_id = $1 AND title = $2`, w.repo.ID, text))
	w.want(w.post(w.api("/pulls/%d/comments", pull.Number), url.Values{"body": {text}}, w.invited), http.StatusSeeOther, "comment on the pull request")
	w.want(w.post(w.api("/pulls/%d/line_comments", pull.Number), url.Values{"path": {"gone.txt"}, "line": {"1"}, "body": {text}}, w.invited), http.StatusCreated, "line comment")
	milestone := int64(w.scan(`SELECT id FROM milestones WHERE repo_id = $1`, w.repo.ID))
	if err := w.svc.Milestone.SetPull(ctx, pull.ID, &milestone); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Project.CreateCard(ctx, leak.project, leak.column, w.invitedID, model.CardDetails{PullID: &pull.ID}); err != nil {
		t.Fatal(err)
	}
	w.eventually("the notifications", func() bool {
		return w.scan(`SELECT COUNT(*) FROM notifications WHERE repo_id = $1 AND user_id = $2 AND subject_title LIKE $3`, w.repo.ID, w.strangerID, "%"+marker+"%") >= 3
	})

	at := leak.visibleTarget()
	at.pull, at.branch, at.marker = pull.Number, "gone", asked
	at.comment = int64(w.scan(`SELECT id FROM comments WHERE pull_id = $1`, pull.ID))
	at.thread = int64(w.scan(`SELECT id FROM pull_review_threads WHERE pull_id = $1`, pull.ID))
	leak.issue = issue.Number
	discussion := fmt.Sprintf("/discussions/%d", d.Number)
	if d.Number != 1 {
		t.Fatalf("the discussion is %d, and fill names 1", d.Number)
	}
	told := func() (by []string) {
		for _, r := range leak.routes(func(method, _ string) bool { return method == http.MethodGet }) {
			path, _ := leak.fill(r[1], at, false)
			for _, query := range []string{"", at.query()} {
				for _, who := range []*http.Cookie{w.owner, w.stranger} {
					if strings.Contains(w.get(path+query, who).Body.String(), marker) {
						by = append(by, r[1]+query)
						break
					}
				}
			}
		}
		return by
	}

	before := told()
	if len(before) < 40 {
		t.Errorf("only %d routes show the marker before the deletion, so their silence proves little: %v", len(before), before)
	}
	if !strings.Contains(w.export(w.strangerID), marker) {
		t.Error("the export doesn't hold the marker before the deletion")
	}

	w.want(w.delete("issues", issue.Number, strconv.Itoa(issue.Number), "password1", w.owner), http.StatusSeeOther, "delete the issue")
	w.want(w.delete("discussions", d.Number, strconv.Itoa(d.Number), "password1", w.owner), http.StatusSeeOther, "delete the discussion")
	w.deletePull(pull.Number)

	if by := told(); len(by) > 0 {
		t.Errorf("still told by %v", by)
	}
	for _, path := range []string{fmt.Sprintf("/issues/%d", issue.Number), discussion, fmt.Sprintf("/pulls/%d", pull.Number)} {
		w.want(w.get(w.path+path, w.stranger), http.StatusGone, path)
		if path != discussion {
			w.want(w.get(w.api("%s", path), w.stranger), http.StatusGone, "the API's "+path)
		}
	}
	if strings.Contains(w.export(w.strangerID), marker) {
		t.Error("a new export holds the marker")
	}
	if in := w.columnsWith(marker); len(in) > 0 {
		t.Errorf("the marker is still in %v", in)
	}
	if ref := w.svc.Code.RefHash(ctx, service.FullView(w.repo), service.PullHeadRef(pull.Number)); ref != "" {
		t.Error("the ref is still there")
	}
}
