package pages_test

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestProjects_RowMenuLeadsWithEditAndClose(t *testing.T) {
	row := service.ProjectListView{CardCount: 8, DoneCount: 2, DoneColumn: "Done"}
	row.ID, row.Name = 4, "Roadmap"
	out := render(t, pages.Projects(view.ProjectsData{Owner: "o", RepoName: "r", CanWrite: true, OpenCount: 1, StateFilter: "open", Items: []service.ProjectListView{row}}))
	edit, closeAt, del := strings.Index(out, "Edit…"), strings.Index(out, "Close project"), strings.Index(out, "Delete project…")
	if edit < 0 || edit >= closeAt || closeAt >= del {
		t.Errorf("want Edit, Close, then Delete in the row menu (at %d, %d, %d)", edit, closeAt, del)
	}
	if !strings.Contains(out, `id="edit-project-dialog"`) {
		t.Error("the Edit item needs the shared edit dialog")
	}
	phone := out[strings.Index(out, `sm:hidden mt-2`):]
	if !strings.Contains(phone[:strings.Index(phone, "</span>")], "2 of 8 in Done") {
		t.Error("a phone row keeps a compact progress line")
	}
	// Every row's menu wrapper shares z-10, so an open one must rise or the next row's trigger paints over it.
	if !strings.Contains(out, "relative z-10 has-[[aria-expanded=true]]:z-30") {
		t.Error("an open row menu does not rise over the rows after it")
	}
}
