package view

import "time"

type DeletedPageData struct {
	BasePage
	Owner, RepoName   string
	Noun              string
	Number            int
	ListURL, ListName string
	DeletedAt         time.Time
	DeletedBy         string
	WasHidden         bool
	CanManage         bool
}

// DeletionDialogData is for one item. Kind is a ThreadKind* value.
type DeletionDialogData struct {
	URL, Kind, Noun string
	Number          int
	Title           string
}

func (d DeletionDialogData) Goes() []string {
	return []string{"The text, comments, reactions and images", "Its notifications, feed entries and project cards"}
}
