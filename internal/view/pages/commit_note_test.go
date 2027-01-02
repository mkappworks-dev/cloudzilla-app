package pages

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func TestCommit_Note(t *testing.T) {
	for name, tc := range map[string]struct {
		note        *service.CommitNote
		want, lacks string
	}{
		"none":      {nil, "", "refs/notes/commits"},
		"text":      {&service.CommitNote{Text: "<script>alert(1)</script> #1 **b**"}, "&lt;script&gt;alert(1)&lt;/script&gt; #1 **b**</pre>", "Only the start"},
		"cut":       {&service.CommitNote{Text: "first", Cut: true}, "Only the start of this note is shown.", "too large"},
		"too large": {&service.CommitNote{Cut: true}, "This note is too large to show here.", "<pre"},
		"binary":    {&service.CommitNote{Binary: true}, "This note is binary.", "<pre"},
	} {
		out := renderHTML(t, Commit(view.CommitData{Owner: "acme", RepoName: "widgets", Repo: model.Repository{DefaultBranch: "main"}, Commit: &service.CommitDetail{Message: "Subject", Note: tc.note}}))
		if !strings.Contains(out, tc.want) || strings.Contains(out, tc.lacks) {
			t.Errorf("%s: want %q and not %q:\n%s", name, tc.want, tc.lacks, out)
		}
		if got := strings.Contains(out, "signature doesn’t cover it"); got != (tc.note != nil) {
			t.Errorf("%s: says that the signature doesn't cover the note: %v", name, got)
		}
	}
}
