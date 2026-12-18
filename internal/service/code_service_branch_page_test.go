package service

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"

	czconfig "github.com/mkappworks-dev/cloudzilla-app/internal/config"
)

// newBranchPageRepo writes main (3 commits) and 25 branches feat-00..feat-24, each one commit on main~1, the higher the
// number the newer, plus an orphan branch older than all of them.
func newBranchPageRepo(t *testing.T) *CodeService {
	t.Helper()
	root := t.TempDir()
	h := newPushHistory(t, filepath.Join(root, "alice", "many.git"), "tester@example.com", time.Minute)
	orphan := h.line(1)
	fork := h.line(2)
	mainTip := h.commit("Main tip", fork)
	set := func(name string, hash plumbing.Hash) {
		if err := h.repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(name), hash)); err != nil {
			t.Fatal(err)
		}
	}
	set("main", mainTip)
	set("Orphan", orphan)
	for i := range 25 {
		set(fmt.Sprintf("feat-%02d", i), h.commit(fmt.Sprintf("Feature %d", i), fork))
	}
	return NewCodeService(czconfig.GitConfig{ReposRoot: root})
}

func branchNames(rows []BranchRow) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.Name)
	}
	return out
}

func TestListBranchPage_SortsPinsAndPages(t *testing.T) {
	svc := newBranchPageRepo(t)
	ctx := context.Background()

	p, err := svc.ListBranchPage(ctx, "alice", "many", "main", "", "updated", 1, 20)
	if err != nil {
		t.Fatalf("ListBranchPage: %v", err)
	}
	if p.Total != 27 || p.Page != 1 || len(p.Rows) != 20 {
		t.Fatalf("page 1: total %d, page %d, %d rows; want 27, 1, 20", p.Total, p.Page, len(p.Rows))
	}
	if got := branchNames(p.Rows)[:3]; !slices.Equal(got, []string{"main", "feat-24", "feat-23"}) {
		t.Errorf("updated order starts %v, want main pinned, then newest first", got)
	}

	p, err = svc.ListBranchPage(ctx, "alice", "many", "main", "", "updated", 9, 20)
	if err != nil {
		t.Fatalf("ListBranchPage: %v", err)
	}
	if p.Page != 2 || len(p.Rows) != 7 || p.Rows[6].Name != "Orphan" {
		t.Errorf("past the end: page %d, rows %v; want the last page of 7 ending with Orphan", p.Page, branchNames(p.Rows))
	}

	p, err = svc.ListBranchPage(ctx, "alice", "many", "main", "", "name", 1, 3)
	if err != nil {
		t.Fatalf("ListBranchPage: %v", err)
	}
	if got := branchNames(p.Rows); !slices.Equal(got, []string{"main", "feat-00", "feat-01"}) {
		t.Errorf("name order = %v", got)
	}
}

func TestListBranchPage_FiltersByNameIgnoringCase(t *testing.T) {
	svc := newBranchPageRepo(t)
	p, err := svc.ListBranchPage(context.Background(), "alice", "many", "main", "FEAT-1", "name", 1, 20)
	if err != nil {
		t.Fatalf("ListBranchPage: %v", err)
	}
	if p.Total != 10 || len(p.Rows) != 10 || p.Rows[0].Name != "feat-10" {
		t.Errorf("filter FEAT-1: total %d, rows %v", p.Total, branchNames(p.Rows))
	}
	p, err = svc.ListBranchPage(context.Background(), "alice", "many", "main", "nothing", "name", 1, 20)
	if err != nil || p.Total != 0 || len(p.Rows) != 0 || p.Page != 1 {
		t.Errorf("no match: %+v, %v", p, err)
	}
}

func TestListBranchPage_RowsCarryTipAndDivergence(t *testing.T) {
	svc := newBranchPageRepo(t)
	p, err := svc.ListBranchPage(context.Background(), "alice", "many", "main", "", "name", 1, 30)
	if err != nil {
		t.Fatalf("ListBranchPage: %v", err)
	}
	byName := map[string]BranchRow{}
	for _, r := range p.Rows {
		byName[r.Name] = r
	}
	main := byName["main"]
	if !main.IsDefault || main.Subject != "Main tip" || main.AuthorName != "Tester" || main.When.IsZero() {
		t.Errorf("main row = %+v", main)
	}
	if f := byName["feat-03"]; f.IsDefault || f.Subject != "Feature 3" || f.Ahead != 1 || f.Behind != 1 || f.Capped || f.NoSharedHistory {
		t.Errorf("feat-03 row = %+v, want 1 ahead, 1 behind", f)
	}
	if o := byName["Orphan"]; !o.NoSharedHistory {
		t.Errorf("Orphan row = %+v, want no shared history", o)
	}
}

func TestListBranchPage_CountsOnlyThePageRows(t *testing.T) {
	svc := newBranchPageRepo(t)
	if _, err := svc.ListBranchPage(context.Background(), "alice", "many", "main", "", "updated", 1, 5); err != nil {
		t.Fatalf("ListBranchPage: %v", err)
	}
	// The default row needs no walk; the other four are the only pairs counted.
	if n := svc.divergences.len(); n != 4 {
		t.Errorf("divergence walks = %d, want 4", n)
	}
}

func TestListBranchPage_DivergesEachRowFromOneRepository(t *testing.T) {
	root := t.TempDir()
	h := newPushHistory(t, filepath.Join(root, "alice", "div.git"), "tester@example.com", time.Minute)
	trunk := h.line(3)
	feature := h.line(2, trunk)
	mainTip := h.line(1, trunk)
	orphan := h.line(1)
	for name, hash := range map[string]plumbing.Hash{"main": mainTip, "feature": feature, "orphan": orphan} {
		if err := h.repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(name), hash)); err != nil {
			t.Fatal(err)
		}
	}
	svc := NewCodeService(czconfig.GitConfig{ReposRoot: root})

	p, err := svc.ListBranchPage(context.Background(), "alice", "div", "main", "", "name", 1, 20)
	if err != nil {
		t.Fatalf("ListBranchPage: %v", err)
	}
	if got := branchNames(p.Rows); !slices.Equal(got, []string{"main", "feature", "orphan"}) {
		t.Fatalf("rows = %v", got)
	}
	if r := p.Rows[0]; r.HasCounts || r.Ahead != 0 || r.Behind != 0 {
		t.Errorf("main = %+v, want no counts on the default row", r)
	}
	if r := p.Rows[1]; !r.HasCounts || r.Ahead != 2 || r.Behind != 1 || r.Capped || r.NoSharedHistory {
		t.Errorf("feature = %+v, want 2 ahead, 1 behind", r)
	}
	if r := p.Rows[2]; r.HasCounts || !r.NoSharedHistory {
		t.Errorf("orphan = %+v, want no shared history", r)
	}
}
