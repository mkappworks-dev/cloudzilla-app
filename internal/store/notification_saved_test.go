package store_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

func TestNotificationStore_SavedThreads(t *testing.T) {
	ns, userID, actorID, repoID, owner, repo := seedNotifDeps(t)
	ctx := context.Background()

	mk := func(user int64, kind string, number int64) *model.Notification {
		n := makeNotif(user, actorID, repoID, owner, repo)
		n.SubjectKind, n.SubjectID = kind, number
		if err := ns.Create(ctx, n); err != nil {
			t.Fatalf("Create: %v", err)
		}
		if err := ns.MarkRead(ctx, n.ID, user); err != nil {
			t.Fatalf("MarkRead: %v", err)
		}
		return n
	}
	kept := mk(userID, model.ThreadKindIssue, 1)
	swept := mk(userID, model.ThreadKindIssue, 2)
	solo := mk(userID, "", 3)
	theirs := mk(actorID, model.ThreadKindIssue, 1)

	// Their id and a row that names no thread save nothing.
	if err := ns.SaveThreads(ctx, userID, []int64{kept.ID, solo.ID, theirs.ID}); err != nil {
		t.Fatalf("SaveThreads: %v", err)
	}
	if err := ns.SaveThreads(ctx, userID, []int64{kept.ID}); err != nil {
		t.Fatalf("saving twice must be a no-op: %v", err)
	}
	// A later notification on the saved thread is saved too.
	later := mk(userID, model.ThreadKindIssue, 1)

	saved, err := ns.ListThreadPage(ctx, userID, store.NotifFilter{State: store.NotifFilterSaved}, 25, 0)
	if err != nil {
		t.Fatalf("ListThreadPage(saved): %v", err)
	}
	if len(saved) != 1 || saved[0].ID != later.ID || !saved[0].Saved || saved[0].Count != 2 {
		t.Fatalf("saved view = %+v, want the one thread with both notifications and Saved set", saved)
	}
	if n, _ := ns.CountThreads(ctx, userID, store.NotifFilter{State: store.NotifFilterSaved}); n != 1 {
		t.Errorf("CountThreads(saved) = %d, want 1", n)
	}
	inbox, _ := ns.ListThreadPage(ctx, userID, store.NotifFilter{State: store.NotifFilterInbox}, 25, 0)
	for _, g := range inbox {
		if want := g.ID == later.ID; g.Saved != want {
			t.Errorf("inbox row %d Saved = %v, want %v", g.ID, g.Saved, want)
		}
	}

	// The sweep keeps a saved thread's read notifications and deletes the rest.
	if _, err := ns.DeleteReadBefore(ctx, time.Now().Add(time.Hour), 100); err != nil {
		t.Fatalf("DeleteReadBefore: %v", err)
	}
	left, _ := ns.ListByUser(ctx, userID)
	var ids []int64
	for _, n := range left {
		ids = append(ids, n.ID)
	}
	if !slices.Contains(ids, kept.ID) || !slices.Contains(ids, later.ID) || slices.Contains(ids, swept.ID) || slices.Contains(ids, solo.ID) {
		t.Errorf("after the sweep %v remain, want the saved thread's two and neither the unsaved thread nor the solo row", ids)
	}

	// Unsaving lets it expire again.
	if err := ns.UnsaveThreads(ctx, userID, []int64{later.ID}); err != nil {
		t.Fatalf("UnsaveThreads: %v", err)
	}
	if n, _ := ns.CountThreads(ctx, userID, store.NotifFilter{State: store.NotifFilterSaved}); n != 0 {
		t.Errorf("CountThreads(saved) after unsave = %d, want 0", n)
	}
	if _, err := ns.DeleteReadBefore(ctx, time.Now().Add(time.Hour), 100); err != nil {
		t.Fatal(err)
	}
	if left, _ := ns.ListByUser(ctx, userID); len(left) != 0 {
		t.Errorf("%d notifications survive the sweep after unsaving", len(left))
	}
}
