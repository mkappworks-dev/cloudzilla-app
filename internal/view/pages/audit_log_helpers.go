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

// auditDetailMax keeps one long value (a request path, a reason) from stretching a row.
const auditDetailMax = 120

// auditDetail is one metadata pair. At is set when the value is an RFC 3339 instant, which renders as a <time>.
type auditDetail struct {
	Key, Value string
	At         time.Time
}

// auditDetails lists an entry's metadata as key/value pairs in key order.
func auditDetails(meta map[string]any) []auditDetail {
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
		if str, ok := meta[k].(string); ok {
			if at, err := time.Parse(time.RFC3339, str); err == nil {
				d.At = at
			}
		}
		out = append(out, d)
	}
	return out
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

// auditSortURL is the header link for key: page 1 of the same filter, sorted by key.
func auditSortURL(f model.AuditFilter, key string) string {
	cur, desc := auditSortState(f)
	f.Desc = model.AuditSort.Toggle(cur, desc, key)
	f.Sort = key
	return auditPageURL(f, 1)
}

// auditSortState is the sorted column and direction, which a filter built outside the handler leaves empty.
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

// auditSortLinks is every column to sort by, for phones, where the columns fold into one.
func auditSortLinks(f model.AuditFilter) []components.SortStripLink {
	labels := map[string]string{"time": "Time", "actor": "Actor", "action": "Action", "target": "Target"}
	links := make([]components.SortStripLink, len(model.AuditSort))
	for i, col := range model.AuditSort {
		links[i] = components.SortStripLink{Label: labels[col.Key], Href: auditSortURL(f, col.Key), Dir: auditAriaSort(f, col.Key)}
	}
	return links
}

// auditChoices is the known values plus the filter's own when it is none of them, so a bookmarked URL keeps its
// selection instead of silently widening to every entry.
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

// auditActiveFilters names each filter in force, for the empty result to say why it is empty.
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
