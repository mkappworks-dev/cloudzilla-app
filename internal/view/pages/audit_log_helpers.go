package pages

import (
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/timefmt"
)

const auditDetailMax = 120

type auditDetail struct {
	Key, Value string
	At         time.Time
}

func auditDetails(action string, meta map[string]any) []auditDetail {
	keys := make([]string, 0, len(meta))
	for k, v := range meta {
		if v != nil {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	out := make([]auditDetail, 0, len(keys))
	for _, k := range keys {
		d := auditDetail{Key: k, Value: truncateDetail(auditDetailValue(meta[k]))}
		if change, ok := meta[k].(map[string]any); ok && action == model.AuditActionContributionsUpdate {
			d.Value = contributionWords(k, change["old"]) + " → " + contributionWords(k, change["new"])
		}
		if str, ok := meta[k].(string); ok {
			if at, err := time.Parse(time.RFC3339, str); err == nil {
				d.At = at
			}
		}
		out = append(out, d)
	}
	return out
}

func contributionWords(setting string, v any) string {
	switch v := v.(type) {
	case string:
		if label := contributionLevelLabel(model.ContributionLevel(v)); label != "" {
			return label
		}
	case bool:
		if setting == contributionDeletionRequests {
			return deletionRequestsLabel(v)
		}
	}
	return auditDetailValue(v)
}

func auditDetailValue(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	case []any:
		parts := make([]string, len(v))
		for i, e := range v {
			parts[i] = auditDetailValue(e)
		}
		return strings.Join(parts, ", ")
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

func truncateDetail(s string) string {
	r := []rune(s)
	if len(r) <= auditDetailMax {
		return s
	}
	return string(r[:auditDetailMax-1]) + "…"
}

func auditDateValue(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.DateOnly)
}

func auditPageURL(f model.AuditFilter, page int) string {
	q := url.Values{"page": {strconv.Itoa(page)}, "action": {f.Action}, "target_type": {f.TargetType}, "actor": {f.ActorName}}
	if !f.From.IsZero() {
		q.Set("from", f.From.Format(time.DateOnly))
	}
	if !f.To.IsZero() {
		q.Set("to", f.To.Format(time.DateOnly))
	}
	if f.Sort != "" {
		q.Set("sort", f.Sort)
		q.Set("dir", sortDir(f.Desc))
	}
	return "/admin/audit-log?" + q.Encode()
}

func auditSortURL(f model.AuditFilter, key string) string {
	cur, desc := auditSortState(f)
	f.Desc = model.AuditSort.Toggle(cur, desc, key)
	f.Sort = key
	return auditPageURL(f, 1)
}

func auditSortState(f model.AuditFilter) (string, bool) {
	if f.Sort == "" {
		return model.AuditSort[0].Key, model.AuditSort[0].DescFirst
	}
	return f.Sort, f.Desc
}

func auditAriaSort(f model.AuditFilter, key string) string {
	cur, desc := auditSortState(f)
	return ariaSort(cur, key, desc)
}

func auditSortLinks(f model.AuditFilter) []components.SortStripLink {
	labels := map[string]string{"time": "Time", "actor": "Actor", "action": "Action", "target": "Target"}
	links := make([]components.SortStripLink, len(model.AuditSort))
	for i, col := range model.AuditSort {
		links[i] = components.SortStripLink{Label: labels[col.Key], Href: auditSortURL(f, col.Key), Dir: auditAriaSort(f, col.Key)}
	}
	return links
}

// Adds the filter's own value when it is none of the known ones, so a bookmarked URL keeps its selection instead of silently
// widening to every entry.
func auditChoices(known []model.AuditChoice, current string) []model.AuditChoice {
	if current == "" || slices.ContainsFunc(known, func(c model.AuditChoice) bool { return c.Value == current }) {
		return known
	}
	return append(slices.Clone(known), model.AuditChoice{Value: current, Label: current})
}

func auditActionOption(c model.AuditChoice) string {
	if c.Label == c.Value {
		return c.Value
	}
	return c.Label + " (" + c.Value + ")"
}

func auditTargetName(target string) string {
	if label := model.AuditTargetLabel(target); label != "" {
		return label
	}
	return target
}

func auditActiveFilters(f model.AuditFilter) []string {
	var out []string
	if f.ActorName != "" {
		out = append(out, "actor starts with “"+f.ActorName+"”")
	}
	if f.Action != "" {
		label := model.AuditActionLabel(f.Action)
		if label == "" {
			label = f.Action
		}
		out = append(out, "action: "+label)
	}
	if f.TargetType != "" {
		out = append(out, "target: "+auditTargetName(f.TargetType))
	}
	if !f.From.IsZero() {
		out = append(out, "from "+timefmt.Date(f.From))
	}
	if !f.To.IsZero() {
		out = append(out, "through "+timefmt.Date(f.To))
	}
	return out
}
