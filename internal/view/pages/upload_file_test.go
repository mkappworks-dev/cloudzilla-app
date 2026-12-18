package pages_test

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

// The server stops reading at a refused file, so every field the refusal page refills must come before the files in
// the multipart body, which follows DOM order.
func TestUploadFiles_FieldsPrecedeTheFileInput(t *testing.T) {
	out := renderToString(t, pages.UploadFiles(view.UploadFilesData{
		Owner: "ada", RepoName: "hollow", Ref: "main", RefExists: true,
		CommitTarget: view.CommitTarget{Target: "branch", NewBranch: "ada-patch-1"},
	}))
	file := strings.Index(out, `name="file"`)
	if file < 0 {
		t.Fatal("no file input")
	}
	for _, name := range []string{"message", "target", "suggested_branch", "new_branch", "path"} {
		if i := strings.Index(out, `name="`+name+`"`); i < 0 || i > file {
			t.Errorf("%s field at %d, want it before the file input at %d", name, i, file)
		}
	}
}

func TestUploadFiles_RefusalSaysWhenItCouldNotNameEveryFile(t *testing.T) {
	data := view.UploadFilesData{
		Owner: "ada", RepoName: "hollow", Ref: "main", RefExists: true,
		Problems: []view.UploadProblem{{Path: "big.bin", Reason: "is larger than 25 MB"}},
		Chosen:   []string{"a.txt", "big.bin"},
	}
	if out := renderToString(t, pages.UploadFiles(data)); !strings.Contains(out, "a.txt, big.bin</span>") || strings.Contains(out, "after them") {
		t.Errorf("complete list: %s", out)
	}
	data.ChosenPartial = true
	requireAll(t, "partial list", renderToString(t, pages.UploadFiles(data)), "a.txt, big.bin</span>, and any files chosen after them.")
}
