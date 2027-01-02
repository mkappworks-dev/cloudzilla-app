package pages

import (
	"github.com/a-h/templ"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func prFileDiff(data view.PullFilesData, f service.FileDiff) templ.Component {
	return diffUnifiedTable(view.DiffPage{Pull: &data}, f)
}

func prFileSplitDiff(data view.PullFilesData, f service.FileDiff) templ.Component {
	return diffSplitTable(view.DiffPage{Pull: &data}, f)
}
