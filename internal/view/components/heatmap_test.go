package components

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
)

func TestHeatmap_RendersWeeksAndCells(t *testing.T) {
	today := time.Date(2026, 5, 14, 0, 0, 0, 0, time.UTC)
	counts := map[time.Time]int{
		today:                   5,
		today.AddDate(0, 0, -1): 2,
		today.AddDate(0, 0, -7): 0,
		today.AddDate(0, -1, 0): 4,
	}
	var buf bytes.Buffer
	if err := Heatmap(counts, 2026).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "heatmap-cell-") {
		t.Errorf("expected heatmap-cell-* class, got: %s", out)
	}
	if strings.Contains(out, `role="img"`) {
		t.Errorf("role=img would hide the day table from assistive tech")
	}
}

func TestHeatmap_TextAlternativeListsNonZeroDays(t *testing.T) {
	day := time.Date(2026, 5, 14, 0, 0, 0, 0, time.UTC)
	counts := map[time.Time]int{day: 5, day.AddDate(0, 0, -1): 0}
	for name, c := range map[string]templ.Component{
		"year":  Heatmap(counts, 2026),
		"large": HeatmapLarge(counts, day, 13),
	} {
		var buf bytes.Buffer
		if err := c.Render(context.Background(), &buf); err != nil {
			t.Fatalf("%s render: %v", name, err)
		}
		out := buf.String()
		if !strings.Contains(out, `<th scope="row">Thu, May 14 2026</th><td>5</td>`) {
			t.Errorf("%s: missing row for the active day: %s", name, out)
		}
		if strings.Contains(out, "<th scope=\"row\">Wed, May 13 2026") {
			t.Errorf("%s: zero-commit day listed", name)
		}
		if !strings.Contains(out, `aria-hidden="true"`) || !strings.Contains(out, `title="Thu, May 14 2026 — 5 commits"`) {
			t.Errorf("%s: pointer tooltips lost or grid not hidden from assistive tech", name)
		}
	}
}

func TestHeatmapLegend_ListsEveryLevel(t *testing.T) {
	var buf bytes.Buffer
	if err := HeatmapLegend().Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	for _, class := range heatmapLevelClasses {
		if !strings.Contains(buf.String(), class) {
			t.Errorf("legend missing %s", class)
		}
	}
}

func TestHeatmap_AriaLabelIncludesTotal(t *testing.T) {
	today := time.Date(2026, 5, 14, 0, 0, 0, 0, time.UTC)
	counts := map[time.Time]int{
		today:                   3,
		today.AddDate(0, 0, -1): 4,
	}
	var buf bytes.Buffer
	if err := Heatmap(counts, 2026).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(buf.String(), "7 commits") {
		t.Errorf("expected aria-label to mention total (7 commits), got: %s", buf.String())
	}
}

func TestHeatmap_CellIntensityScale(t *testing.T) {
	cases := []struct {
		n    int
		want string
	}{
		{0, "heatmap-cell-0"},
		{1, "heatmap-cell-1"},
		{2, "heatmap-cell-1"},
		{3, "heatmap-cell-2"},
		{5, "heatmap-cell-2"},
		{6, "heatmap-cell-3"},
		{9, "heatmap-cell-3"},
		{10, "heatmap-cell-4"},
		{99, "heatmap-cell-4"},
	}
	for _, tc := range cases {
		if got := heatmapCellClass(tc.n); got != tc.want {
			t.Errorf("heatmapCellClass(%d) = %s, want %s", tc.n, got, tc.want)
		}
	}
}

func TestHeatmapWeekMonthLabels_NamesTheColumnHoldingEachFirst(t *testing.T) {
	days := heatmapDays(time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC), 13)
	labels := heatmapWeekMonthLabels(days)
	if len(labels) != 13 {
		t.Fatalf("got %d columns, want 13", len(labels))
	}
	var got []string
	for w, l := range labels {
		if l == "" {
			continue
		}
		got = append(got, l)
		found := false
		for _, d := range days[w*7 : w*7+7] {
			found = found || (d.Day() == 1 && d.Format("Jan") == l)
		}
		if !found {
			t.Errorf("column %d labelled %q holds no 1st of that month", w, l)
		}
	}
	if strings.Join(got, ",") != "Jan,Feb,Mar" {
		t.Errorf("labels = %v, want Jan,Feb,Mar", got)
	}
}

func TestHeatmapLarge_RendersOneMonthRowAtEachMonthStart(t *testing.T) {
	today := time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC)
	var buf bytes.Buffer
	if err := HeatmapLarge(nil, today, 13).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := buf.String()
	if n := strings.Count(out, "mb-1 text-xs"); n != 1 {
		t.Fatalf("got %d month rows, want 1", n)
	}
	const cell = `<div data-strip-label class="whitespace-nowrap">`
	if n := strings.Count(out, cell); n != 13 {
		t.Fatalf("got %d label cells, want one per week column (13)", n)
	}
	days := heatmapDays(today, 13)
	for w, part := range strings.Split(out, cell)[1:] {
		label := part[:strings.Index(part, "</div>")]
		if label == "" {
			continue
		}
		held := false
		for _, d := range days[w*7 : w*7+7] {
			held = held || (d.Day() == 1 && d.Format("Jan") == label)
		}
		if !held {
			t.Errorf("%s sits over column %d, which holds no 1st of that month", label, w)
		}
	}
	for _, month := range []string{"Jan", "Feb", "Mar"} {
		if n := strings.Count(out, cell+month+"</div>"); n != 1 {
			t.Errorf("%s appears %d times, want 1", month, n)
		}
	}
}

func TestHeatmapLegend_NamesEveryBandInATooltip(t *testing.T) {
	var buf bytes.Buffer
	if err := HeatmapLegend().Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	for _, want := range []string{`title="0 commits a day"`, `title="1–2 commits a day"`, `title="3–5 commits a day"`, `title="6–9 commits a day"`, `title="10+ commits a day"`} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("legend missing %s", want)
		}
	}
}

func TestHeatmap_LabelsWeekdays(t *testing.T) {
	var buf bytes.Buffer
	if err := Heatmap(nil, 2026).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	for _, want := range []string{">Mon<", ">Wed<", ">Fri<"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("heatmap missing %s", want)
		}
	}
}

func TestHeatmap_ScrollsToLatestWeekOnPhonesOnlyWhenLong(t *testing.T) {
	day := time.Date(2026, 5, 14, 0, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		c      templ.Component
		scroll bool
	}{
		"year":     {Heatmap(nil, 2026), true},
		"52 weeks": {HeatmapLarge(nil, day, 52), true},
		"13 weeks": {HeatmapLarge(nil, day, 13), false},
	} {
		var buf bytes.Buffer
		if err := tc.c.Render(context.Background(), &buf); err != nil {
			t.Fatalf("%s render: %v", name, err)
		}
		out := buf.String()
		if got := strings.Contains(out, `data-scroll-strip="end"`); got != tc.scroll {
			t.Errorf("%s: end strip = %v, want %v", name, got, tc.scroll)
		}
		if got := strings.Contains(out, "max-sm:auto-cols-[10px]"); got != tc.scroll {
			t.Errorf("%s: fixed phone columns = %v, want %v", name, got, tc.scroll)
		}
		if strings.Contains(out, "grid-auto-columns") {
			t.Errorf("%s: inline grid-auto-columns would override the phone columns", name)
		}
	}
}
