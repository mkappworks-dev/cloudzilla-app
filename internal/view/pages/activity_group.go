package pages

import (
	"encoding/json"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

// groupActivityRows maps newest-first events to rows, folding adjacent pushes by one actor to one repository and
// branch into a single row. It never looks past the slice, so a group cannot span pages.
func groupActivityRows(events []model.Event) []components.ActivityRowData {
	rows := make([]components.ActivityRowData, 0, len(events))
	var prevKey string
	for _, e := range events {
		row := eventToActivityRow(e)
		key := pushGroupKey(e)
		if key != "" && key == prevKey {
			last := &rows[len(rows)-1]
			last.CommitTotal += row.CommitTotal
			last.Grouped = true
			last.Commits = last.Commits[:min(len(last.Commits), 1)]
			continue
		}
		rows = append(rows, row)
		prevKey = key
	}
	return rows
}

// pushGroupKey is empty for anything that must stay its own row.
func pushGroupKey(e model.Event) string {
	if e.EventType != model.EventPush {
		return ""
	}
	var p model.PushSummary
	if err := json.Unmarshal(e.Payload, &p); err != nil || p.Branch == "" {
		return ""
	}
	return e.ActorName + "\x00" + e.OwnerName + "/" + e.RepoName + "\x00" + p.Branch
}
