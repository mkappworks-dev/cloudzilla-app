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
		Chips:  []ListFilterChip{{Label: "author:ann", RemoveHref: "/o/r/issues"}},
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

	start := strings.Index(out, `<details class="lg:hidden group/filters"`)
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
	if strings.Count(out, `max-lg:hidden`) != 2 {
		t.Error("want the row's Author and Label hidden below lg, and nothing else")
	}
	if !strings.Contains(phone, `<span class="shrink-0">Author</span> <span class="min-w-0 truncate text-muted-foreground"><span aria-hidden="true">· </span>ann</span>`) {
		t.Error("the Author accordion row should name its value")
	}
	if !strings.Contains(phone, ">Done</button>") {
		t.Error("the Filters panel needs a visible way to close it")
	}
	if !strings.Contains(phone, `aria-label="Remove filter author:ann"`) {
		t.Error("the open Filters panel should repeat the active chips it covers")
	}
}

func TestListFilterBarWithOnlySortHasNoFiltersButton(t *testing.T) {
	d := ListFilterData{Menus: []ListFilterMenu{{Title: "Sort", Sort: true}}}
	var buf bytes.Buffer
	if err := ListFilterBar(d).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), `<details class="lg:hidden group/filters"`) {
		t.Error("a bar with only Sort needs no Filters disclosure")
	}
}
