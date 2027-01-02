package pages

import (
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

func markedFiles() []service.FileDiff {
	generated, diffOff := modifiedFile("api.gen.go"), modifiedFile("go.lock")
	generated.Generated, diffOff.DiffOff = true, true
	return []service.FileDiff{generated, diffOff, modifiedFile("main.go")}
}

func TestPullFiles_MarkedFilesStartCollapsed(t *testing.T) {
	resolvedAt, review := time.Now(), int64(1)
	unresolved, resolved, pending := thread(1, "right", "api.gen.go", 2, "why?"), thread(1, "right", "api.gen.go", 2, "why?"), thread(1, "right", "api.gen.go", 2, "why?", "draft")
	resolved.ResolvedAt, pending.ResolvedAt = &resolvedAt, &resolvedAt
	pending.Comments[1].PendingReviewID = &review
	outdated := unresolved
	outdated.Line, outdated.OutdatedAt = 900, &resolvedAt
	for name, tc := range map[string]struct {
		threads []view.RenderedThread
		hidden  map[string]int
		want    []bool
	}{
		"quiet":                               {nil, nil, []bool{true, true, false}},
		"resolved on the first":               {[]view.RenderedThread{resolved}, nil, []bool{true, true, false}},
		"unresolved on the first":             {[]view.RenderedThread{unresolved}, nil, []bool{false, true, false}},
		"outdated on the first":               {[]view.RenderedThread{outdated}, nil, []bool{false, true, false}},
		"on lines not shown":                  {nil, map[string]int{"api.gen.go": 1}, []bool{false, true, false}},
		"pending reply to a resolved comment": {[]view.RenderedThread{pending}, nil, []bool{false, true, false}},
	} {
		data := filesData(nil)
		data.Diff = &service.PRDiffResult{Files: markedFiles()}
		for _, f := range data.Diff.Files {
			data.Tree = append(data.Tree, components.DiffFileTreeItem{Path: f.DisplayPath()})
		}
		placed := view.PlaceThreads(data.Diff.Files, tc.threads)
		data.LineThreads, data.FileThreads = placed.OnLine, placed.OnFile
		data.HiddenThreads = tc.hidden
		sections := strings.Split(renderHTML(t, pullFilesBody(data)), `<section id="diff-`)[1:]
		if len(sections) != len(tc.want) {
			t.Fatalf("%s: %d files, want %d", name, len(sections), len(tc.want))
		}
		for i, collapsed := range tc.want {
			out := sections[i]
			header, _, _ := strings.Cut(out, `class="diff-file-body`)
			if strings.Contains(out, `class="diff-file-body hidden"`) != collapsed || strings.Contains(header, `aria-expanded="false"`) != collapsed {
				t.Errorf("%s: %s collapsed, want %v", name, data.Tree[i].Path, collapsed)
			}
			if !strings.Contains(out, "var x = 2") {
				t.Errorf("%s: %s lost its lines", name, data.Tree[i].Path)
			}
			if got, want := strings.Contains(out, ">Generated<"), i == 0; got != want {
				t.Errorf("%s: %s has the Generated badge: %v, want %v", name, data.Tree[i].Path, got, want)
			}
			if got, want := strings.Contains(out, ">Diff off<"), i == 1; got != want {
				t.Errorf("%s: %s has the Diff off badge: %v, want %v", name, data.Tree[i].Path, got, want)
			}
		}
	}
}

func TestPullCompareFragment_MarkedFilesStartClosed(t *testing.T) {
	out := renderHTML(t, PullCompareFragment(&view.PullCompareData{
		Owner: "acme", RepoName: "widgets", Base: "main", HeadLabel: "feature",
		Comparison: &service.Comparison{TotalCommits: 1, Diff: &service.PRDiffResult{Files: markedFiles()}},
	}))
	files := strings.Split(out, "<details")[1:]
	if len(files) != 3 {
		t.Fatalf("%d files, want 3", len(files))
	}
	for i, badge := range []string{">Generated<", ">Diff off<", ""} {
		tag, _, _ := strings.Cut(files[i], ">")
		if open := strings.Contains(tag, " open"); open != (badge == "") || !strings.Contains(files[i], badge) || !strings.Contains(files[i], "var x = 2") {
			t.Errorf("file %d: open %v, want the badge %q and its lines: %s", i, open, badge, files[i])
		}
	}
}

func TestDiffFiles_MarkedFilesStartCollapsedOutsideAPullRequest(t *testing.T) {
	files := markedFiles()
	files[0].Added, files[1].Language = view.LargeDiffLines+1, "C"
	page := view.NewDiffPage("acme", "widgets", files, components.DiffSymbols{}, view.ViewedMarks{Kind: view.CommitMarks, Name: "abc"})
	sections := strings.Split(renderHTML(t, diffFiles(page)), `<section id="diff-`)[1:]
	for i, badge := range []string{">Generated<", ">Diff off<", ""} {
		if collapsed := strings.Contains(sections[i], `class="diff-file-body hidden"`); collapsed != (badge != "") || !strings.Contains(sections[i], badge) || strings.Contains(sections[i], "Large diff") {
			t.Errorf("file %d: collapsed %v, want the badge %q and no other reason", i, collapsed, badge)
		}
	}
	if url := page.Expander(files[1], "unified", "", view.DiffGap{From: 1, To: 2}).URL("all"); !strings.Contains(url, "lang=C") {
		t.Errorf("the expander %s doesn't name the language", url)
	}
}

func TestCompareFiles_MarkedFilesComeLastInTheLimit(t *testing.T) {
	files := markedFiles()
	files[0].Hunks = []service.DiffHunk{{Lines: make([]service.DiffLine, compareMaxLines)}}
	got := compareFiles(files)
	if !got[0].TooLarge || got[1].TooLarge || got[2].TooLarge || !got[2].Open || got[0].File.NewPath != "api.gen.go" {
		t.Errorf("got %+v, want only the first too large and the last open", got)
	}
}
