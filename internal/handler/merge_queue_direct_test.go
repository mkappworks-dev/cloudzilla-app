package handler_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestMergeQueue_RefusesDirectMerges(t *testing.T) {
	f := newStackFixture(t)
	f.protect(t, "main", `require_status_checks = '{ci}', merge_queue = TRUE`)
	f.commit(t, "main", "later.txt", "later\n")
	if err := f.code.CreateBranch(t.Context(), service.FullViewOf(f.owner.name, f.name), "single", "main"); err != nil {
		t.Fatal(err)
	}
	f.commit(t, "single", "single.txt", "single\n")
	f.open(t, "single", "main")
	for _, b := range []string{"a", "b", "c", "single"} {
		f.status(t, b)
	}
	before := branchHash(t, f.git, "main")

	for _, number := range []int{1, 3, 4} {
		code, body := f.patch(number, `{"state":"merged","merge_strategy":"squash"}`)
		if code != http.StatusUnprocessableEntity || !strings.Contains(body, "merge queue") || !strings.Contains(body, "/queue") {
			t.Errorf("merge of #%d = %d %s", number, code, body)
		}
	}
	if got := branchHash(t, f.git, "main"); got != before {
		t.Fatalf("main moved to %s", got)
	}

	testutil.Exec(t, f.db, `UPDATE branch_protections SET allow_admin_bypass = TRUE WHERE repo_id = $1`, f.id)
	testutil.Exec(t, f.db, `UPDATE pull_requests SET is_draft = TRUE WHERE repo_id = $1`, f.id)
	for _, number := range []int{1, 4} {
		if code, body := f.patch(number, `{"state":"merged","merge_strategy":"squash"}`); code != http.StatusUnprocessableEntity {
			t.Errorf("merge of the draft #%d = %d %s", number, code, body)
		}
	}
	testutil.Exec(t, f.db, `UPDATE pull_requests SET is_draft = FALSE WHERE repo_id = $1`, f.id)
	if code, body := f.patch(4, `{"state":"merged","merge_strategy":"squash"}`); code != http.StatusOK {
		t.Fatalf("an administrator's merge = %d %s", code, body)
	}
	var bypasses int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = $1 AND target_id = $2 AND metadata::text LIKE '%merge without the queue%'`,
		model.AuditActionBranchProtectionBypass, f.id).Scan(&bypasses); err != nil || bypasses != 1 {
		t.Errorf("audited bypasses = %d, %v; want 1", bypasses, err)
	}
}
