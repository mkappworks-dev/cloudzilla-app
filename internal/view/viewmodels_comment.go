package view

import "github.com/mkappworks-dev/cloudzilla-app/internal/model"

type CommentFragData struct {
	Comment RenderedComment
}

type CommentsFragData struct {
	Comments []RenderedComment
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
