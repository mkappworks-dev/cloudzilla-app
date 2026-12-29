package view

import (
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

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
	// Branch and Pull are for a pull request.
	Branch string
	Pull   *service.PullDeletion
}

func (d DeletionDialogData) Goes() []string {
	if d.Kind == model.ThreadKindPull {
		return []string{"The text, comments, reviews and images", "Its workflow runs, with logs and artifacts", "Its notifications, feed entries and project cards"}
	}
	return []string{"The text, comments, reactions and images", "Its notifications, feed entries and project cards"}
}
