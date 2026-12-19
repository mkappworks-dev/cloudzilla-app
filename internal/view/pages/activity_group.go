package pages

import (
	"encoding/json"
	"slices"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/timefmt"
)

// groupActivityRows maps newest-first events to rows, folding adjacent identical events by one actor into a single row
// with a count; pushes to one branch also sum their commits, and one actor's run of stars lists its other repositories
// on the first star's row. It never looks past the slice, so a group cannot span pages, and it works on a fetched page
// so row-based counts and the heatmap stay untouched.
func groupActivityRows(events []model.Event) []components.ActivityRowData {
	rows := make([]components.ActivityRowData, 0, len(events))
	var prevKey string
	for i, e := range events {
		row := eventToActivityRow(e)
		row.WhenISO = timefmt.ISO(e.CreatedAt)
		if i > 0 && foldsStar(events[i-1], e) && len(rows) > 0 {
			last := &rows[len(rows)-1]
			if row.RepoName != last.RepoName || len(last.MoreRepos) > 0 {
				if row.RepoName != last.RepoName && !slices.Contains(last.MoreRepos, row.RepoName) {
					last.MoreRepos = append(last.MoreRepos, row.RepoName)
				}
				last.WhenTitle = "Since " + timefmt.DateTime(e.CreatedAt)
				continue
			}
		}
		key := activityGroupKey(e)
		if key != "" && key == prevKey {
			last := &rows[len(rows)-1]
			last.Count++
			last.WhenTitle = "Since " + timefmt.DateTime(e.CreatedAt)
			if e.EventType == model.EventPush {
				last.CommitTotal += row.CommitTotal
				last.Grouped = true
				last.Commits = last.Commits[:min(len(last.Commits), 1)]
			}
			continue
		}
		row.Count = 1
		rows = append(rows, row)
		prevKey = key
	}
	return rows
}

// foldsStar reports whether a star continues the previous event's run of stars by the same actor.
func foldsStar(prev, e model.Event) bool {
	return e.EventType == model.EventStar && prev.EventType == model.EventStar && prev.ActorName == e.ActorName
}

// activityGroupKey is empty for anything that must stay its own row. Other types key on the full payload so distinct
// issues, pull requests and comments never merge.
func activityGroupKey(e model.Event) string {
	id := string(e.Payload)
	switch e.EventType {
	case model.EventStar, model.EventFork:
		id = ""
	case model.EventPush:
		var p model.PushSummary
		if err := json.Unmarshal(e.Payload, &p); err != nil || p.Branch == "" {
			return ""
		}
		id = p.Branch
	}
	return e.EventType + "\x00" + e.ActorName + "\x00" + e.OwnerName + "/" + e.RepoName + "\x00" + id
}
