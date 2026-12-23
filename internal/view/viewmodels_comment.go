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
	Username string
}

func (v ConversationViewer) SignedIn() bool { return v.ViewerID != 0 }

func (v ConversationViewer) Wrote(authorID int64) bool { return v.SignedIn() && authorID == v.ViewerID }

func (v ConversationViewer) CanDelete(authorID int64) bool { return v.CanWrite || v.Wrote(authorID) }

func (v ConversationViewer) CanResolve(startedByID int64) bool {
	return v.canResolve(startedByID)
}

func (v ConversationViewer) APIBase() string {
	return "/api/repos/" + v.Owner + "/" + v.RepoName + "/pulls/" + strconv.Itoa(v.PullNumber)
}

// PullConversation is a comment on a pull request with its replies. First may be deleted, never a reply.
type PullConversation struct {
	ConversationViewer
	First   RenderedComment
	Replies []RenderedComment
	ConversationCardState
}

// ConversationCardState is how the answer to a request leaves its card; on a page every card starts folded.
type ConversationCardState struct {
	Open     bool
	Reopened bool
}

func (c PullConversation) Resolved() bool { return c.First.ResolvedAt != nil }

func (c PullConversation) DOMID() string { return ConversationDOMID(c.First.ID) }

func ConversationDOMID(firstID int64) string {
	return "conversation-" + strconv.FormatInt(firstID, 10)
}

// ConversationList must be oldest first within General and within Code.
type ConversationList struct {
	General []PullConversation
	Code    []ThreadConversation
}

func (l ConversationList) Counts() model.ConversationCounts {
	c := model.ConversationCounts{Total: len(l.General) + len(l.Code)}
	seen := func(at time.Time) {
		if at.After(c.LastCommentAt) {
			c.LastCommentAt = at
		}
	}
	for _, g := range l.General {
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

// Group is newest first.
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

// Comments must be oldest first and include the deleted ones that have replies.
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

// DeleteCommentNote says what else deleting a comment does. On is where it stands ("" for a general comment), first
// whether it opened the conversation, and others how many comments the conversation has besides it.
func DeleteCommentNote(author, on string, first bool, others int) string {
	if on != "" {
		on = " on " + on
	}
	note := author + "’s comment" + on + " is removed for everyone."
	switch {
	case others == 0:
		note += " It is the only one, so the conversation goes with it."
	case first:
		note += " Its replies stay."
	}
	return note
}

// openingRunes fills the two lines of a folded card, which clamps them to fit.
const openingRunes = 240

// OpeningWords is the start of a comment as plain text.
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
	LoggedIn  bool
}

type SavedRepliesFragData struct {
	Replies []model.SavedReply
}

type SavedRepliesPickerFragData struct {
	Replies []model.SavedReply
}
