package view

import (
	"strconv"
	"strings"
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

const DeletionFromSettings = "settings"

type DeletionStanding struct {
	service.DeletionStanding
	Noun string
	URL  string
	// Own is for the author, who doesn't manage the repository.
	Own bool
}

// OpensDialog says whether the page needs the slot that dialogs load into.
func (d DeletionStanding) OpensDialog() bool { return d.CanDelete || d.CanAsk }

// DeletionDialogData is for one item. Kind is a ThreadKind* value.
type DeletionDialogData struct {
	URL, Kind, Noun string
	From            string // DeletionFromSettings, or empty for a dialog on the page of the item.
	Number          int
	Title           string
	// Branch and Pull are for a pull request.
	Branch string
	Pull   *service.PullDeletion
}

// BulkDeletionData is for the dialog and for what it tells afterwards, when Items are the ones that are still there.
type BulkDeletionData struct {
	URL, Return, Kind string
	Noun              string // Singular.
	Items             []model.DeletableConversation
	Deleted           int
	Pulls             *service.PullsDeletion // For pull requests.
}

func (d BulkDeletionData) Count(n int) string {
	if n == 1 {
		return "1 " + d.Noun
	}
	return strconv.Itoa(n) + " " + d.Noun + "s"
}

func (d BulkDeletionData) Goes() []string {
	if d.Kind == model.ThreadKindPull {
		return []string{"Their text, comments, reviews and images", "Their workflow runs, with logs and artifacts", "Their notifications, feed entries and project cards"}
	}
	return []string{"Their text, comments, reactions and images", "Their notifications, feed entries and project cards"}
}

// MergedAmong is empty when none of the selection is merged.
func (d BulkDeletionData) MergedAmong() string {
	switch {
	case d.Pulls == nil || d.Pulls.Merged == 0:
		return ""
	case d.Pulls.Merged == 1:
		return "1 of these is merged. Its reviews and discussion are the record of why the code changed, and they go too."
	}
	return strconv.Itoa(d.Pulls.Merged) + " of these are merged. Their reviews and discussions are the record of why the code changed, and they go too."
}

// StackedOn is empty when nothing is stacked on the selection.
func (d BulkDeletionData) StackedOn() string {
	if d.Pulls == nil || len(d.Pulls.Above) == 0 {
		return ""
	}
	numbers := make([]string, len(d.Pulls.Above))
	for i, n := range d.Pulls.Above {
		numbers[i] = "#" + strconv.Itoa(n)
	}
	is, moves, has, rebased := "is", "It moves", "has", "is"
	if len(numbers) > 1 {
		is, moves, has, rebased = "are", "They move", "have", "are"
	}
	after := " down and " + rebased + " rebased without these commits."
	if d.Pulls.ReadOnly {
		after = " down and " + has + " to be rebased later, because the repository is read-only."
	}
	return strings.Join(numbers, ", ") + " " + is + " stacked on this selection. " + moves + after
}

func (d DeletionDialogData) Goes() []string {
	if d.Kind == model.ThreadKindPull {
		return []string{"The text, comments, reviews and images", "Its workflow runs, with logs and artifacts", "Its notifications, feed entries and project cards"}
	}
	if d.Kind == model.ThreadKindDiscussion {
		return []string{"The text, comments, reactions and images", "Its notifications and feed entries"}
	}
	return []string{"The text, comments, reactions and images", "Its notifications, feed entries and project cards"}
}
