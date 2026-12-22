package service_test

import (
	"context"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestCommentService_MentionStoresThreadTitle(t *testing.T) {
	e := newAutoSubEnv(t, nil)
	ctx := context.Background()
	body := "cc @" + e.thirdName

	if _, err := e.comments.CreateForIssue(ctx, e.repo(), e.issueID, e.issueN, e.other, e.otherName, body); err != nil {
		t.Fatalf("CreateForIssue: %v", err)
	}
	if _, err := e.comments.CreateForPull(ctx, e.repo(), e.pullID, e.pullN, e.other, e.otherName, body); err != nil {
		t.Fatalf("CreateForPull: %v", err)
	}

	got, err := e.notifs.List(ctx, e.third)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	want := map[string]string{model.ThreadKindIssue: "an issue", model.ThreadKindPull: "a pull"}
	if len(got) != len(want) {
		t.Fatalf("notifications = %+v, want one mention per thread", got)
	}
	for _, n := range got {
		if n.Type != model.NotifMention || n.SubjectTitle != want[n.SubjectKind] {
			t.Errorf("%s mention: type %s, title %q, want %q", n.SubjectKind, n.Type, n.SubjectTitle, want[n.SubjectKind])
		}
	}
}

func TestCommentService_PrivateIssueNotifiesOnlyWhoCanSeeIt(t *testing.T) {
	e := newAutoSubEnv(t, nil)
	ctx := context.Background()
	issue, err := e.issues.Create(ctx, e.ownerName, e.repoName, e.author, "a private issue", "", "private")
	if err != nil {
		t.Fatalf("seed private issue: %v", err)
	}
	if err := e.threads.Set(ctx, e.third, e.repoID, model.ThreadKindIssue, int64(issue.Number), model.ThreadStateSubscribed); err != nil {
		t.Fatalf("subscribe reader: %v", err)
	}
	if _, err := e.comments.CreateForIssue(ctx, e.repo(), issue.ID, issue.Number, e.other, e.otherName, "cc @"+e.thirdName+" @"+e.ownerName); err != nil {
		t.Fatalf("CreateForIssue: %v", err)
	}
	e.notifs.NotifyIssueComment(ctx, e.repo(), *issue, e.other, e.otherName)

	// Reads hide a private issue's rows too, so only a public issue shows that none was created.
	if _, err := testutil.OpenTestDB(t).ExecContext(ctx, `UPDATE issues SET visibility = 'public' WHERE id = $1`, issue.ID); err != nil {
		t.Fatalf("publish issue: %v", err)
	}
	if got, err := e.notifs.List(ctx, e.third); err != nil || len(got) != 0 {
		t.Errorf("reader notifications = %+v (err %v), want none", got, err)
	}
	if got, err := e.notifs.List(ctx, e.author); err != nil || len(got) != 2 {
		t.Errorf("author notifications = %+v (err %v), want the mention and the comment", got, err)
	}
}
