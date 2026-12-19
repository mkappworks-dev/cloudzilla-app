package components

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestListFilterBarFoldsMenusOnPhones(t *testing.T) {
	d := ListFilterData{
		Action: "/o/r/issues",
		Menus: []ListFilterMenu{
			{Title: "Author", Options: []ListFilterOption{{Token: "author:ann", Label: "ann", Checked: true}}},
			{Title: "Label", Multi: true, Selected: 0, Options: []ListFilterOption{{Token: "label:bug", Label: "bug"}}},
			{Title: "Sort", Sort: true, Options: []ListFilterOption{{Token: "sort:newest", Label: "Newest", Checked: true}}},
		},
	}
	var buf bytes.Buffer
	if err := ListFilterBar(d).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	out := buf.String()

	start := strings.Index(out, `<details class="sm:hidden"`)
	if start < 0 {
		t.Fatal("no phone Filters disclosure")
	}
	sortAt := strings.LastIndex(out, `<legend class="sr-only">Filter by Sort</legend>`)
	if sortAt < start {
		t.Error("Sort should follow the Filters disclosure")
	}
	phone := out[start:sortAt]
	for _, title := range []string{"Author", "Label"} {
		if strings.Count(out, "Filter by "+title+"</legend>") != 2 {
			t.Errorf("want %s in the row and in the Filters panel", title)
		}
		if !strings.Contains(phone, "Filter by "+title+"</legend>") {
			t.Errorf("%s missing from the Filters panel", title)
		}
	}
	if strings.Count(out, "Filter by Sort</legend>") != 1 {
		t.Error("Sort should render once, outside the Filters panel")
	}
	// Only Author has a choice; Sort's default never counts.
	if !strings.Contains(phone, `aria-label="1 filter set">1</span>`) {
		t.Error("Filters badge should count the one menu with a choice")
	}
	if strings.Count(out, `max-sm:hidden`) != 2 {
		t.Error("want the row's Author and Label hidden below sm, and nothing else")
	}
}

func TestListFilterBarWithOnlySortHasNoFiltersButton(t *testing.T) {
	d := ListFilterData{Menus: []ListFilterMenu{{Title: "Sort", Sort: true}}}
	var buf bytes.Buffer
	if err := ListFilterBar(d).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), `<details class="sm:hidden"`) {
		t.Error("a bar with only Sort needs no Filters disclosure")
	}
}
