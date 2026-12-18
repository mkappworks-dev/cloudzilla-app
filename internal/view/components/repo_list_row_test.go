package components

import (
	"strings"
	"testing"

	"github.com/a-h/templ"
)

func TestRepoListRow_ActionMergesTheRowClass(t *testing.T) {
	out := render(t, RepoListRow(RepoListRowData{
		Owner: "o", Name: "n",
		LiAttrs: templ.Attributes{"class": "bg-card", "data-row": "1"},
		Action:  templ.Raw(`<button>Act</button>`),
	}))
	li := out[strings.Index(out, "<li"):]
	li = li[:strings.Index(li, ">")]
	if strings.Count(li, "class=") != 1 || !strings.Contains(li, "flex") || !strings.Contains(li, "bg-card") || !strings.Contains(li, `data-row="1"`) {
		t.Errorf("row tag = %s, want one class attribute with both classes", li)
	}
}
