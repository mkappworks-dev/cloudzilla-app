package fragments

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func TestBranchesList_DefaultBranchKeepsTheDeleteColumn(t *testing.T) {
	var buf bytes.Buffer
	data := view.BranchesFragData{
		Owner: "alice", RepoName: "app", CanWrite: true,
		Branches: []service.BranchInfo{{Name: "main", IsDefault: true}, {Name: "dev"}},
	}
	if err := BranchesList(data).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if got := strings.Count(out, `w-[5.25rem] shrink-0" aria-hidden="true"`); got != 1 {
		t.Errorf("want one placeholder for the default branch, got %d", got)
	}
	if got := strings.Count(out, `aria-label="Delete branch`); got != 1 {
		t.Errorf("want a delete button on the other branch only, got %d", got)
	}
}
