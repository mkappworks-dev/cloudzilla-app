package model

import "time"

type ImportKind string

const (
	ImportLabel        ImportKind = "label"
	ImportMilestone    ImportKind = "milestone"
	ImportIssue        ImportKind = "issue"
	ImportPull         ImportKind = "pull"
	ImportComment      ImportKind = "comment"
	ImportReview       ImportKind = "review"
	ImportThread       ImportKind = "thread"
	ImportDiscussion   ImportKind = "discussion"
	ImportReply        ImportKind = "reply"
	ImportPoll         ImportKind = "poll"
	ImportRelease      ImportKind = "release"
	ImportFile         ImportKind = "file"
	ImportImage        ImportKind = "image"
	ImportWikiPage     ImportKind = "wiki"
	ImportLFS          ImportKind = "lfs"
	ImportLimit        ImportKind = "limit"
	ImportTalk         ImportKind = "talk"
	ImportAbout        ImportKind = "about"
	ImportPackage      ImportKind = "package"
	ImportImageTag     ImportKind = "package_tag"
	ImportPackageFile  ImportKind = "package_file"
	ImportPackageLimit ImportKind = "package_limit"
	// Maps an image at the source to the package here, for a retry after a rename. Not shown in the report.
	ImportPackageLink ImportKind = "package_link"
)

type ImportItemState string

const (
	ImportItemDone    ImportItemState = "done"
	ImportItemProblem ImportItemState = "problem"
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

type SourcePerson struct{ Host, AccountID, Login string }

type SourceAbout struct {
	Description, Website, License string
	Topics                        []string
}

type ImportCount struct {
	Kind                    ImportKind
	Done, Problems, LeftOut int
}

type ImportLeftOut struct {
	Kind   ImportKind
	Reason string
	Count  int
}

type ImportReport struct {
	Counts        []ImportCount
	Problems      []ImportItem
	TotalProblems int
	LeftOut       []ImportLeftOut
}
