package view

import (
	"database/sql"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func TestDiscussionThreads(t *testing.T) {
	reply := func(id, parent int64, author string) RenderedDiscussionReply {
		r := RenderedDiscussionReply{DiscussionReply: model.DiscussionReply{ID: id, AuthorName: author}}
		if parent != 0 {
			r.ParentID = sql.NullInt64{Int64: parent, Valid: true}
		}
		return r
	}
	got := DiscussionThreads([]RenderedDiscussionReply{
		reply(1, 0, "daisy"), reply(2, 1, "yumi"), reply(3, 0, "malith"), reply(4, 3, "daisy"), reply(5, 1, "malith"), reply(6, 99, "orphan"),
	})
	if len(got) != 3 || got[0].Root.ID != 1 || got[1].Root.ID != 3 || got[2].Root.ID != 6 {
		t.Fatalf("threads = %+v", got)
	}
	if len(got[0].Replies) != 2 || got[0].Replies[0].ID != 2 || got[0].Replies[1].ID != 5 || got[0].Replies[1].ReplyToName != "daisy" {
		t.Errorf("thread 1 = %+v", got[0].Replies)
	}
	if len(got[1].Replies) != 1 || got[1].Replies[0].ReplyToName != "malith" {
		t.Errorf("thread 3 = %+v", got[1].Replies)
	}
	if got[0].Root.ReplyToName != "" {
		t.Error("a root has no ReplyToName")
	}
}
