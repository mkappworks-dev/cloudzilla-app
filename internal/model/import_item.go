package model

import "time"

type ImportKind string

const (
	ImportLabel     ImportKind = "label"
	ImportMilestone ImportKind = "milestone"
	ImportIssue     ImportKind = "issue"
	ImportPull      ImportKind = "pull"
	ImportComment   ImportKind = "comment"
	ImportReview    ImportKind = "review"
	ImportThread    ImportKind = "thread"
	ImportRelease   ImportKind = "release"
	ImportFile      ImportKind = "file"
	ImportImage     ImportKind = "image"
	ImportWikiPage  ImportKind = "wiki"
	ImportLFS       ImportKind = "lfs"
	// Marks an issue or pull request whose comments and reviews have all been read. Not a record of its own.
	ImportTalk ImportKind = "talk"
)

type ImportItemState string

const (
	ImportItemDone    ImportItemState = "done"
	ImportItemProblem ImportItemState = "problem"
	// Has no place here, such as a GitLab internal note. A retry doesn't change that.
	ImportItemLeftOut ImportItemState = "left_out"
)

type ImportItem struct {
	Kind      ImportKind
	Key       string
	LocalID   int64
	State     ImportItemState
	Reason    string
	SourceURL string
	CreatedAt time.Time
}

// SourcePerson is an account at an import's source. AccountID, unlike Login, never moves to someone else.
type SourcePerson struct{ Host, AccountID, Login string }
