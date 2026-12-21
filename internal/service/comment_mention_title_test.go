package service_test

import (
	"context"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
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
