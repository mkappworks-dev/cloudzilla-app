package view

import (
	"strconv"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type CommentFragData struct {
	Comment RenderedComment
}

type CommentsFragData struct {
	Comments []RenderedComment
}

// ConversationViewer is a pull request and who is looking at its conversations.
type ConversationViewer struct {
	Owner        string
	RepoName     string
	PullNumber   int
	PullAuthorID int64
	ViewerID     int64
	Username     string
	CanWrite     bool
}

func (v ConversationViewer) SignedIn() bool { return v.ViewerID != 0 }

func (v ConversationViewer) Wrote(authorID int64) bool { return v.SignedIn() && authorID == v.ViewerID }

func (v ConversationViewer) CanDelete(authorID int64) bool { return v.CanWrite || v.Wrote(authorID) }

func (v ConversationViewer) CanResolve(startedByID int64) bool {
	return ThreadResolvers{ViewerID: v.ViewerID, PullAuthorID: v.PullAuthorID, CanWrite: v.CanWrite}.canResolve(startedByID)
}

func (v ConversationViewer) APIBase() string {
	return "/api/repos/" + v.Owner + "/" + v.RepoName + "/pulls/" + strconv.Itoa(v.PullNumber)
}

// PullConversation is a comment on a pull request with its replies. First may be deleted, never a reply.
type PullConversation struct {
	ConversationViewer
	First   RenderedComment
	Replies []RenderedComment
}

func (c PullConversation) Resolved() bool { return c.First.ResolvedAt != nil }

func (c PullConversation) DOMID() string { return "conversation-" + strconv.FormatInt(c.First.ID, 10) }

func (c PullConversation) ItemDOMID() string { return ConversationItemDOMID(c.First.ID) }

func ConversationItemDOMID(firstID int64) string {
	return "conversation-" + strconv.FormatInt(firstID, 10) + "-item"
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
