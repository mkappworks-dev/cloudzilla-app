package view

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/markdown"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type CommentFragData struct {
	Comment RenderedComment
}

type CommentsFragData struct {
	Comments []RenderedComment
}

type ConversationViewer struct {
	Owner      string
	RepoName   string
	PullNumber int
	PullOpen   bool
	ThreadResolvers
	Username    string
	CantComment bool
}

func (v ConversationViewer) SignedIn() bool { return v.ViewerID != 0 }

func (v ConversationViewer) CanComment() bool { return v.SignedIn() && !v.CantComment }

func (v ConversationViewer) Wrote(authorID int64) bool { return v.SignedIn() && authorID == v.ViewerID }

func (v ConversationViewer) CanDelete(authorID int64) bool { return v.CanWrite || v.Wrote(authorID) }

func (v ConversationViewer) CanResolve(startedByID int64) bool {
	return v.canResolve(startedByID)
}

func (v ConversationViewer) APIBase() string {
	return "/api/v1/repos/" + v.Owner + "/" + v.RepoName + "/pulls/" + strconv.Itoa(v.PullNumber)
}

type PullConversation struct {
	ConversationViewer
	First   RenderedComment
	Replies []RenderedComment
	ConversationCardState
}

type ConversationCardState struct {
	Open     bool
	Reopened bool
	New      int
}

func (c PullConversation) Resolved() bool { return c.First.ResolvedAt != nil }

func (c PullConversation) DOMID() string { return ConversationDOMID(c.First.ID) }

func ConversationDOMID(firstID int64) string {
	return "conversation-" + strconv.FormatInt(firstID, 10)
}

type ConversationList struct {
	General    []PullConversation
	Code       []ThreadConversation
	FirstVisit bool
}

func (l *ConversationList) MarkNew(reads model.ConversationReads) {
	if reads.ViewerID == 0 {
		return
	}
	l.FirstVisit = reads.Since.IsZero()
	for i := range l.General {
		g := &l.General[i]
		seen := reads.Comments[g.First.ID]
		mark := func(c *RenderedComment) {
			if c.New = c.DeletedAt == nil && reads.IsNew(c.AuthorID, c.CreatedAt, seen); c.New {
				g.New++
			}
		}
		mark(&g.First)
		for j := range g.Replies {
			mark(&g.Replies[j])
		}
	}
	for i := range l.Code {
		t := &l.Code[i]
		t.New = MarkNewLineComments(t.Comments, reads, t.ID)
	}
}

func MarkNewLineComments(comments []RenderedLineComment, reads model.ConversationReads, threadID int64) int {
	n := 0
	for i := range comments {
		c := &comments[i]
		if c.New = reads.ViewerID != 0 && !c.IsPending() && reads.IsNew(c.AuthorID, c.CreatedAt, reads.Threads[threadID]); c.New {
			n++
		}
	}
	return n
}

func (l ConversationList) Counts() model.ConversationCounts {
	c := model.ConversationCounts{Total: len(l.General) + len(l.Code), FirstVisit: l.FirstVisit}
	seen := func(at time.Time) {
		if at.After(c.LastCommentAt) {
			c.LastCommentAt = at
		}
	}
	for _, g := range l.General {
		c.New += g.New
		if !g.Resolved() {
			c.Unresolved++
		}
		for _, m := range g.Comments() {
			if m.DeletedAt == nil {
				seen(m.CreatedAt)
			}
		}
	}
	for _, t := range l.Code {
		c.New += t.New
		if !t.Resolved() {
			c.Unresolved++
			c.UnresolvedOnCode++
		}
		for _, m := range t.Comments {
			seen(m.CreatedAt)
		}
	}
	return c
}

func (l ConversationList) Group(resolved bool) ConversationList {
	var out ConversationList
	for _, g := range slices.Backward(l.General) {
		if g.Resolved() == resolved {
			out.General = append(out.General, g)
		}
	}
	for _, t := range slices.Backward(l.Code) {
		if t.Resolved() == resolved {
			out.Code = append(out.Code, t)
		}
	}
	return out
}

func (c PullConversation) Comments() []RenderedComment {
	return append([]RenderedComment{c.First}, c.Replies...)
}

func PullConversations(comments []RenderedComment, who ConversationViewer) []PullConversation {
	var out []PullConversation
	at := map[int64]int{}
	for _, c := range comments {
		if c.ParentID == nil {
			at[c.ID] = len(out)
			out = append(out, PullConversation{ConversationViewer: who, First: c})
		}
	}
	for _, c := range comments {
		if c.ParentID == nil {
			continue
		}
		if i, ok := at[*c.ParentID]; ok {
			out[i].Replies = append(out[i].Replies, c)
		}
	}
	return out
}

func DeleteCommentNote(author, on string, first bool, others int) string {
	if on != "" {
		on = " on " + on
	}
	note := model.PersonName(author) + "’s comment" + on + " is removed for everyone."
	switch {
	case others == 0:
		note += " It is the only one, so the conversation goes with it."
	case first:
		note += " Its replies stay."
	}
	return note
}

const openingRunes = 240

func OpeningWords(body string) string { return excerpt(body, openingRunes) }

func excerpt(body string, runes int) string {
	text := []rune(markdown.Excerpt(body))
	if len(text) <= runes {
		return string(text)
	}
	return strings.TrimRight(string(text[:runes]), " ") + "…"
}

type ReactionFragData struct {
	Owner     string
	RepoName  string
	CommentID int64
	Reactions []model.ReactionSummary
	CanReact  bool
}

type SavedRepliesFragData struct {
	Replies []model.SavedReply
}

type SavedRepliesPickerFragData struct {
	Replies []model.SavedReply
}
