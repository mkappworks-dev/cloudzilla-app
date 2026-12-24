package pages

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/timefmt"
)

// Never looks past the fetched page, so a group cannot span pages and row-based counts and the heatmap stay untouched.
func groupActivityRows(events []model.Event) []components.ActivityRowData {
	rows := make([]components.ActivityRowData, 0, len(events))
	var prevKey string
	for i, e := range events {
		row := eventToActivityRow(e)
		row.At = e.CreatedAt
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

// activityDay uses the windows of timefmt.Relative, so a heading never contradicts the time on its rows. Calendar days
// would need the viewer's time zone, which the server doesn't know.
func activityDay(at, now time.Time) string {
	switch d := now.Sub(at); {
	case d < 24*time.Hour:
		return "Today"
	case d < 48*time.Hour:
		return "Yesterday"
	case d < 7*24*time.Hour:
		return "Earlier this week"
	default:
		return "Older"
	}
}
