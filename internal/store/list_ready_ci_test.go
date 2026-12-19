package store_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

func TestPullStore_ReadyAndCIFilters(t *testing.T) {
	ctx := context.Background()
	f := seedListFixture(t, ctx)
	pull := func(number int, state string, draft bool, sha string) int64 {
		var id int64
		if err := f.db.QueryRowContext(ctx,
			`INSERT INTO pull_requests (repo_id, number, author_id, title, body, state, head_branch, base_branch, is_draft, head_sha)
			 VALUES ($1, $2, $3, $4, '', $5, 'feat', 'main', $6, $7) RETURNING id`,
			f.repoID, number, f.aliceID, "p", state, draft, sha).Scan(&id); err != nil {
			t.Fatalf("insert pull %d: %v", number, err)
		}
		return id
	}
	status := func(sha, context, state string) {
		f.exec(t, ctx, `INSERT INTO commit_statuses (repo_id, sha, context, state, creator_id) VALUES ($1, $2, $3, $4, $5)`,
			f.repoID, sha, context, state, f.aliceID)
	}
	passing := pull(1, "open", false, "sha-pass")
	failing := pull(2, "open", false, "sha-fail")
	errored := pull(3, "open", false, "sha-err")
	pending := pull(4, "open", false, "sha-pend")
	draftPassing := pull(5, "open", true, "sha-dpass")
	noChecks := pull(6, "open", false, "sha-none")
	mergedPassing := pull(7, "merged", false, "sha-mpass")
	status("sha-pass", "a", "success")
	status("sha-pass", "b", "success")
	status("sha-fail", "a", "success")
	status("sha-fail", "b", "failure")
	status("sha-err", "a", "error")
	status("sha-pend", "a", "success")
	status("sha-pend", "b", "pending")
	status("sha-dpass", "a", "success")
	status("sha-mpass", "a", "success")

	s := store.NewPullStore(f.db)
	ids := func(fl store.ListFilter) []int64 {
		t.Helper()
		got, _, err := s.ListFiltered(ctx, f.repoID, fl)
		if err != nil {
			t.Fatal(err)
		}
		var out []int64
		for _, p := range got {
			out = append(out, p.ID)
		}
		return out
	}
	involving := func(fl store.ListFilter) []int64 {
		t.Helper()
		got, _, err := s.ListInvolving(ctx, f.aliceID, fl)
		if err != nil {
			t.Fatal(err)
		}
		var out []int64
		for _, p := range got {
			out = append(out, p.ID)
		}
		return out
	}
	tests := []struct {
		name string
		fl   store.ListFilter
		want []int64
	}{
		{"passing", store.ListFilter{State: "ready", CI: "passing", Sort: "oldest"}, []int64{passing}},
		{"failing counts failure and error", store.ListFilter{State: "open", CI: "failing", Sort: "oldest"}, []int64{failing, errored}},
		{"pending", store.ListFilter{State: "open", CI: "pending"}, []int64{pending}},
		{"none", store.ListFilter{State: "open", CI: "none"}, []int64{noChecks}},
		{"open includes a draft", store.ListFilter{State: "open", CI: "passing", Sort: "oldest"}, []int64{passing, draftPassing}},
	}
	for _, tt := range tests {
		t.Run("repo list "+tt.name, func(t *testing.T) {
			if got := ids(tt.fl); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
	// Ready leaves drafts out, and merged stays out of ready.
	if got := involving(store.ListFilter{State: "ready", Sort: "oldest"}); !reflect.DeepEqual(got, []int64{passing, failing, errored, pending, noChecks}) {
		t.Errorf("account ready = %v", got)
	}
	if got := involving(store.ListFilter{State: "open", CI: "passing", Sort: "oldest"}); !reflect.DeepEqual(got, []int64{passing, draftPassing}) {
		t.Errorf("account open+passing = %v, want the passing pull and the passing draft", got)
	}
	if got := involving(store.ListFilter{State: "merged", CI: "passing"}); !reflect.DeepEqual(got, []int64{mergedPassing}) {
		t.Errorf("account merged+passing = %v", got)
	}
}
