package components

import "testing"

func TestPullRowStatusOf_NamesTheFirstBlocker(t *testing.T) {
	for _, tc := range []struct {
		name string
		row  PRListRowData
		want string
	}{
		{"draft wins over conflicts", PRListRowData{State: "draft", Conflicts: true}, "Draft"},
		{"merged", PRListRowData{State: "merged", ReviewState: "approved"}, "Merged"},
		{"closed", PRListRowData{State: "closed"}, "Closed"},
		{"conflicts win over review", PRListRowData{State: "open", Conflicts: true, ReviewState: "changes_requested"}, "Conflicts"},
		{"review wins over checks", PRListRowData{State: "open", ReviewState: "changes_requested", CITotal: 1, CIStatus: "failure"}, "Changes requested"},
		{"failed checks win over approval", PRListRowData{State: "open", ReviewState: "approved", CITotal: 1, CIStatus: "failure"}, "Checks failed"},
		{"approved, checks unfinished", PRListRowData{State: "open", ReviewState: "approved", CITotal: 1, CIStatus: "pending"}, "Checks running"},
		{"approved, no checks", PRListRowData{State: "open", ReviewState: "approved"}, "Approved"},
		{"unreviewed, checks unfinished", PRListRowData{State: "open", CITotal: 1, CIStatus: "pending"}, "Awaiting review"},
	} {
		if got := PullRowStatusOf(tc.row).Label; got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}
