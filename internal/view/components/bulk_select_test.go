package components

import "testing"

func TestBulkSelectHead_MenusAndHeaderCheckbox(t *testing.T) {
	d := BulkSelectData{
		Action: "/a/b/issues/bulk", ReturnURL: "/a/b/issues", Noun: "issues", StateAction: "close",
		Labels:     []BulkOption{{Value: "5", Label: "bug", Color: "#ff0000"}},
		Milestones: []BulkOption{{Value: "3", Label: "v1"}},
		People:     []string{"alice"},
	}
	out := render(t, BulkSelectHead(d, issueColumns))
	assertHas(t, out,
		`value="close"`, `aria-label="Label"`, `aria-label="Assignee"`, `aria-label="Milestone"`,
		`role="menuitemcheckbox"`, `name="action"`, `value="add_label"`, `value="assign"`, `value="milestone"`,
		`&#34;label_id&#34;:&#34;5&#34;`, `&#34;username&#34;:&#34;alice&#34;`, `&#34;milestone_id&#34;:&#34;&#34;`, "No milestone",
		`&#34;action&#34;:&#34;add_label&#34;`, `&#34;action&#34;:&#34;assign&#34;`, `&#34;action&#34;:&#34;milestone&#34;`,
		`x-effect="$el.indeterminate = n > 0 && n < total"`, "on this page (")
	assertLacks(t, out, `list="bulk-people"`)

	d.Labels, d.People, d.Milestones = nil, nil, nil
	assertLacks(t, render(t, BulkSelectHead(d, issueColumns)), `aria-label="Label"`, `aria-label="Assignee"`, `aria-label="Milestone"`)
}

func TestBulkRowCheckbox_CarriesRowState(t *testing.T) {
	out := render(t, BulkRowCheckbox(7, "Select issue #1", BulkRowState{LabelIDs: []int64{2, 9}, Assignees: []string{"alice", "bob"}}))
	assertHas(t, out, `value="7"`, `data-labels="2 9"`, `data-assignees="alice bob"`)
}
