package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

func newThreadedDiscussion(t *testing.T) (*notifAccessEnv, *service.DiscussionService, model.Repository, model.Discussion) {
	t.Helper()
	env := newNotifAccessEnv(t)
	ownerID := env.seedUser(t, "owner")
	repo := env.publicRepo(t, ownerID)
	svc := service.NewDiscussionService(store.NewDiscussionStore(env.db), env.repoStore).WithThreadSubscriptions(env.threads)
	ctx := context.Background()
	cats, err := svc.ListCategories(ctx)
	if err != nil || len(cats) == 0 {
		t.Fatalf("categories: %v", err)
	}
	d, err := svc.Create(ctx, repo.OwnerName, repo.Name, ownerID, repo.OwnerName, cats[0].ID, "threads", "")
	if err != nil {
		t.Fatal(err)
	}
	return env, svc, repo, *d
}

func TestDiscussionReplies_NestOneLevelUnderTheRoot(t *testing.T) {
	env, svc, repo, d := newThreadedDiscussion(t)
	ctx := context.Background()
	alice, bob := env.seedUser(t, "alice"), env.seedUser(t, "bob")

	root, err := svc.CreateReply(ctx, d, alice, "alice", "root", nil)
	if err != nil {
		t.Fatal(err)
	}
	child, err := svc.CreateReply(ctx, d, bob, "bob", "child", &root.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !child.ParentID.Valid || child.ParentID.Int64 != root.ID {
		t.Errorf("child parent = %+v, want %d", child.ParentID, root.ID)
	}
	grandchild, err := svc.CreateReply(ctx, d, alice, "alice", "grandchild", &child.ID)
	if err != nil {
		t.Fatal(err)
	}
	if grandchild.ParentID.Int64 != root.ID {
		t.Errorf("a reply to a nested reply has parent %d, want the root %d", grandchild.ParentID.Int64, root.ID)
	}
	if !grandchild.ReplyToID.Valid || grandchild.ReplyToID.Int64 != child.ID {
		t.Errorf("grandchild reply_to = %+v, want the nested reply %d", grandchild.ReplyToID, child.ID)
	}
	if !child.ReplyToID.Valid || child.ReplyToID.Int64 != root.ID {
		t.Errorf("child reply_to = %+v, want the root %d", child.ReplyToID, root.ID)
	}
	stored, err := svc.ListReplies(ctx, d.ID)
	if err != nil || len(stored) != 3 || stored[2].ReplyToID.Int64 != child.ID || stored[2].ParentID.Int64 != root.ID {
		t.Errorf("stored replies = %+v, %v", stored, err)
	}

	other, err := svc.Create(ctx, repo.OwnerName, repo.Name, alice, "alice", d.CategoryID, "another", "")
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := svc.CreateReply(ctx, *other, alice, "alice", "elsewhere", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateReply(ctx, d, bob, "bob", "x", &foreign.ID); !errors.Is(err, service.ErrInvalidReplyParent) {
		t.Errorf("a parent from another discussion = %v, want ErrInvalidReplyParent", err)
	}
	missing := int64(1 << 40)
	if _, err := svc.CreateReply(ctx, d, bob, "bob", "x", &missing); !errors.Is(err, service.ErrInvalidReplyParent) {
		t.Errorf("a missing parent = %v, want ErrInvalidReplyParent", err)
	}

	if err := svc.SetAnswer(ctx, d.ID, &foreign.ID); !errors.Is(err, service.ErrAnswerNotInDiscussion) {
		t.Errorf("marking another discussion's reply = %v, want ErrAnswerNotInDiscussion", err)
	}
	if _, err := svc.CreateReply(ctx, d, bob, "bob", "", nil); !errors.Is(err, service.ErrReplyBodyRequired) {
		t.Errorf("an empty body = %v, want ErrReplyBodyRequired", err)
	}
	if err := svc.SetAnswer(ctx, d.ID, &child.ID); !errors.Is(err, service.ErrNestedAnswer) {
		t.Errorf("marking a nested reply = %v, want ErrNestedAnswer", err)
	}
	if err := svc.SetAnswer(ctx, d.ID, &root.ID); err != nil {
		t.Errorf("marking a top-level reply: %v", err)
	}
	if err := svc.SetAnswer(ctx, d.ID, nil); err != nil {
		t.Errorf("unmarking: %v", err)
	}
}

func TestDiscussionReplies_ParentAuthorIsNotifiedAsASubscriber(t *testing.T) {
	env, svc, repo, d := newThreadedDiscussion(t)
	ctx := context.Background()
	alice, bob, carol := env.seedUser(t, "alice"), env.seedUser(t, "bob"), env.seedUser(t, "carol")

	root, err := svc.CreateReply(ctx, d, alice, "alice", "root", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateReply(ctx, d, bob, "bob", "nested", &root.ID); err != nil {
		t.Fatal(err)
	}
	env.svc.NotifyDiscussionReply(ctx, repo, d, bob, "bob")
	if got := env.count(t, alice); got != 1 {
		t.Errorf("the parent reply's author got %d notifications, want 1", got)
	}

	root2, err := svc.CreateReply(ctx, d, carol, "carol", "root 2", nil)
	if err != nil {
		t.Fatal(err)
	}
	env.mute(t, carol, repo.ID, model.ThreadKindDiscussion, int64(d.Number))
	if _, err := svc.CreateReply(ctx, d, bob, "bob", "to carol", &root2.ID); err != nil {
		t.Fatal(err)
	}
	env.svc.NotifyDiscussionReply(ctx, repo, d, bob, "bob")
	if got := env.count(t, carol); got != 0 {
		t.Errorf("a muted parent author got %d notifications, want 0", got)
	}
}
