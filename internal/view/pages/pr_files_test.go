package pages

import (
	"cmp"
	"context"
	"html"
	"maps"
	"net/url"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

var (
	idAttr          = regexp.MustCompile(`\sid="([^"]*)"`)
	hxTargetAttr    = regexp.MustCompile(`\shx-target="([^"]*)"`)
	addCommentBtn   = regexp.MustCompile(`<button type="button" hx-get="([^"]*)" hx-target="([^"]*)"`)
	plainIDSelector = regexp.MustCompile(`^#(-?[A-Za-z_][A-Za-z0-9_-]*)$`)
	tableRow        = regexp.MustCompile(`(?s)<tr\b([^>]*)>(.*?)</tr>`)
	tableCell       = regexp.MustCompile(`(?s)<td\b[^>]*>(.*?)</td>`)
	paragraph       = regexp.MustCompile(`(?s)<p>(.*?)</p>`)
	gutterButton    = regexp.MustCompile(`(?s)<button\b.*?</button>`)
	htmlTag         = regexp.MustCompile(`<[^>]*>`)
)

func renderHTML(t *testing.T, c templ.Component) string {
	t.Helper()
	var sb strings.Builder
	if err := c.Render(context.Background(), &sb); err != nil {
		t.Fatalf("render: %v", err)
	}
	return sb.String()
}

func idCounts(out string) map[string]int {
	counts := map[string]int{}
	for _, m := range idAttr.FindAllStringSubmatch(out, -1) {
		counts[html.UnescapeString(m[1])]++
	}
	return counts
}

func hxTargets(out string) []string {
	var targets []string
	for _, m := range hxTargetAttr.FindAllStringSubmatch(out, -1) {
		targets = append(targets, html.UnescapeString(m[1]))
	}
	return targets
}

// htmx hands the selector to querySelector, which reads an unescaped '.' as a class and rejects a '/', so only "#" plus a
// plain CSS identifier can reach an element whose id is a path.
func targetedID(t *testing.T, selector string) string {
	t.Helper()
	m := plainIDSelector.FindStringSubmatch(selector)
	if m == nil {
		t.Fatalf("hx-target %q is not a plain #id selector", selector)
	}
	return m[1]
}

func filesData(threads map[view.LineCommentKey][]view.RenderedThread) view.PullFilesData {
	return view.PullFilesData{
		BasePage:    view.BasePage{CurrentUser: &middleware.Claims{UserID: 1, Username: "daisy"}},
		OwnerName:   "acme",
		Repo:        &model.Repository{Name: "widgets"},
		Pull:        &model.PullRequest{Number: 7, State: model.PRStateOpen},
		CanWrite:    true,
		LineThreads: threads,
	}
}

func modifiedFile(path string) service.FileDiff {
	return service.FileDiff{
		OldPath: path,
		NewPath: path,
		Hunks: []service.DiffHunk{{
			Header: "@@ -1,3 +1,3 @@",
			Lines: []service.DiffLine{
				{Type: "ctx", Content: "package app", OldNum: 1, NewNum: 1},
				{Type: "del", Content: "var x = 1", OldNum: 2},
				{Type: "add", Content: "var x = 2", NewNum: 2},
				{Type: "ctx", Content: "func main() {}", OldNum: 3, NewNum: 3},
			},
		}},
	}
}

func insertedLineFile(path string) service.FileDiff {
	return service.FileDiff{
		OldPath: path,
		NewPath: path,
		Hunks: []service.DiffHunk{{
			Header: "@@ -1,3 +1,3 @@",
			Lines: []service.DiffLine{
				{Type: "ctx", Content: "package app", OldNum: 1, NewNum: 1},
				{Type: "add", Content: "var x = 2", NewNum: 2},
				{Type: "ctx", Content: "func main() {}", OldNum: 2, NewNum: 3},
				{Type: "del", Content: "// old trailer", OldNum: 3},
			},
		}},
	}
}

type diffRow struct {
	code        string
	gutter      string
	commentLine string
	threads     []string
}

func diffRows(t *testing.T, out string) []diffRow {
	t.Helper()
	text := func(s string) string { return html.UnescapeString(htmlTag.ReplaceAllString(s, "")) }
	var rows []diffRow
	for _, m := range tableRow.FindAllStringSubmatch(out, -1) {
		attrs, inner := m[1], m[2]
		if !strings.Contains(attrs, "diff-line") {
			if len(rows) > 0 {
				for _, p := range paragraph.FindAllStringSubmatch(inner, -1) {
					rows[len(rows)-1].threads = append(rows[len(rows)-1].threads, text(p[1]))
				}
			}
			continue
		}
		cells := tableCell.FindAllStringSubmatch(inner, -1)
		if len(cells) != 3 {
			t.Fatalf("diff row has %d cells, want old gutter, new gutter and code: %s", len(cells), inner)
		}
		oldNum := strings.TrimSpace(text(gutterButton.ReplaceAllString(cells[0][1], "")))
		newNum := strings.TrimSpace(text(cells[1][1]))
		row := diffRow{gutter: cmp.Or(newNum, oldNum), code: text(cells[2][1])[1:]}
		if b := addCommentBtn.FindStringSubmatch(inner); b != nil {
			u, err := url.Parse(html.UnescapeString(b[1]))
			if err != nil {
				t.Fatalf("parse %q: %v", b[1], err)
			}
			row.commentLine = u.Query().Get("line")
		}
		rows = append(rows, row)
	}
	return rows
}

func thread(id int64, side, path string, line int, bodies ...string) view.RenderedThread {
	th := view.RenderedThread{PullReviewThread: model.PullReviewThread{
		ID: id, Path: path, DiffSide: side, Line: line, StartedByID: 1, StartedByName: "daisy", CreatedAt: time.Now(),
	}}
	for i, b := range bodies {
		th.Comments = append(th.Comments, view.RenderedLineComment{
			PullLineComment: model.PullLineComment{
				ID: id*10 + int64(i), ThreadID: id, AuthorID: 1, AuthorName: "daisy", Path: path, DiffSide: side, Line: line, Body: b, CreatedAt: time.Now(),
			},
			BodyHTML: "<p>" + b + "</p>",
		})
	}
	return th
}

// Every hx-target on the Files tab must select exactly one element, even for
// paths with '/' and '.', for two files whose paths differ only there, for a
// context line whose base and head line numbers differ, and for left- and
// right-side threads on the same line number.
func TestPRFileDiff_LineCommentTargetsSelectOneElement(t *testing.T) {
	// Thread ids are global, so each file's threads get their own.
	filesThreads := func(path string, firstID int64) view.PullFilesData {
		return filesData(map[view.LineCommentKey][]view.RenderedThread{
			{Side: "right", Path: path, Line: 3}: {thread(firstID, "right", path, 3, "nit")},
			{Side: "left", Path: path, Line: 3}:  {thread(firstID+1, "left", path, 3, "nit")},
			{Side: "left", Path: path, Line: 2}:  {thread(firstID+2, "left", path, 2, "nit")},
		})
	}
	out := renderHTML(t, prFileDiff(filesThreads("src/app.go", 10), modifiedFile("src/app.go"))) +
		renderHTML(t, prFileDiff(filesThreads("src-app.go", 20), modifiedFile("src-app.go"))) +
		renderHTML(t, prFileDiff(filesThreads("lib/app.go", 30), insertedLineFile("lib/app.go")))

	targets := hxTargets(out)
	// Per file: four "+" buttons, and per thread an edit form, a delete item, a reply form, a resolve button and the
	// Preview tabs of the edit and reply editors.
	if want := 3 * (4 + 3*6); len(targets) != want {
		t.Fatalf("got %d hx-targets, want %d: %q", len(targets), want, targets)
	}
	ids := idCounts(out)
	for _, sel := range targets {
		if id := targetedID(t, sel); ids[id] != 1 {
			t.Errorf("hx-target %q selects %d elements, want 1", sel, ids[id])
		}
	}
}

// The comment form posts diff_side=right, and applying a suggestion edits the
// head branch, so every row but a deletion must carry its head-file number; a deletion's "+" carries its base-file number.
func TestPRFileDiff_RowsCarryTheirHeadFileLine(t *testing.T) {
	got := diffRows(t, renderHTML(t, prFileDiff(filesData(nil), insertedLineFile("src/app.go"))))
	want := []diffRow{
		{code: "package app", gutter: "1", commentLine: "1"},
		{code: "var x = 2", gutter: "2", commentLine: "2"},
		{code: "func main() {}", gutter: "3", commentLine: "3"},
		{code: "// old trailer", gutter: "3", commentLine: "3"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("rows = %+v\nwant %+v", got, want)
	}
}

func TestPRFileDiff_ThreadsRenderUnderTheirHeadFileLine(t *testing.T) {
	data := filesData(map[view.LineCommentKey][]view.RenderedThread{
		{Side: "right", Path: "src/app.go", Line: 2}: {thread(1, "right", "src/app.go", 2, "on the added line")},
		{Side: "right", Path: "src/app.go", Line: 3}: {thread(2, "right", "src/app.go", 3, "on the context line")},
	})

	got := map[string][]string{}
	for _, row := range diffRows(t, renderHTML(t, prFileDiff(data, insertedLineFile("src/app.go")))) {
		if len(row.threads) > 0 {
			got[row.code] = row.threads
		}
	}
	want := map[string][]string{
		"var x = 2":      {"on the added line"},
		"func main() {}": {"on the context line"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("threads by row = %q, want %q", got, want)
	}
}

func TestPRFileDiff_LeftSideThreadsRenderUnderTheirBaseFileLine(t *testing.T) {
	data := filesData(map[view.LineCommentKey][]view.RenderedThread{})
	var id int64
	for k, body := range map[view.LineCommentKey]string{
		{Side: "right", Path: "src/app.go", Line: 2}: "on head line 2",
		{Side: "right", Path: "src/app.go", Line: 3}: "on head line 3",
		{Side: "left", Path: "src/app.go", Line: 2}:  "on base line 2",
		{Side: "left", Path: "src/app.go", Line: 3}:  "on base line 3",
	} {
		id++
		data.LineThreads[k] = []view.RenderedThread{thread(id, k.Side, k.Path, k.Line, body)}
	}

	got := map[string][]string{}
	for _, row := range diffRows(t, renderHTML(t, prFileDiff(data, insertedLineFile("src/app.go")))) {
		if len(row.threads) > 0 {
			got[row.code] = row.threads
		}
	}
	want := map[string][]string{
		"var x = 2":      {"on head line 2"},
		"func main() {}": {"on head line 3", "on base line 2"},
		"// old trailer": {"on base line 3"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("threads by row = %q, want %q", got, want)
	}
}

// The handlers answer the "+" button with LineCommentForm, and a new thread with the thread and a fresh slot; their
// targets and ids must line up with the page's rows.
func TestLineCommentFragments_TargetThePageRow(t *testing.T) {
	const path, line = "src/app.go", 2
	page := renderHTML(t, prFileDiff(filesData(nil), modifiedFile(path)))

	var slotSel string
	for _, m := range addCommentBtn.FindAllStringSubmatch(page, -1) {
		u, err := url.Parse(html.UnescapeString(m[1]))
		if err != nil {
			t.Fatalf("parse %q: %v", m[1], err)
		}
		if q := u.Query(); q.Get("path") == path && q.Get("line") == strconv.Itoa(line) && q.Get("side") == "right" {
			slotSel = html.UnescapeString(m[2])
		}
	}
	if slotSel == "" {
		t.Fatalf("no + button for %s:%d in\n%s", path, line, page)
	}
	slotID := targetedID(t, slotSel)
	pageIDs := idCounts(page)
	if pageIDs[slotID] != 1 {
		t.Fatalf("+ button target %q selects %d elements, want 1", slotSel, pageIDs[slotID])
	}

	form := renderHTML(t, fragments.LineCommentForm(view.LineCommentFormFragData{
		Owner: "acme", RepoName: "widgets", PullNumber: 7, Path: path, Line: line, Side: "right",
	}))
	formTargets := hxTargets(form)
	if len(formTargets) != 2 || !strings.HasSuffix(formTargets[1], "-preview") {
		t.Fatalf("form hx-targets = %q, want the row and the preview pane", formTargets)
	}
	rowID := targetedID(t, formTargets[0])
	if pageIDs[rowID] != 1 {
		t.Fatalf("form target %q selects %d page elements, want 1", formTargets[0], pageIDs[rowID])
	}

	slot := renderHTML(t, fragments.LineCommentSlot(view.LineCommentKey{Side: "right", Path: path, Line: line}))
	if m := idAttr.FindStringSubmatch(slot); m == nil || m[1] != rowID {
		t.Errorf("slot root id = %v, want %q so the next form post finds it", m, rowID)
	}
	if idCounts(slot)[slotID] != 1 {
		t.Errorf("slot lacks the form slot %q the + button targets", slotID)
	}

	th := renderHTML(t, fragments.LineThread(view.NewThreadFragData("acme", "widgets",
		&model.PullRequest{Number: 7, State: model.PRStateOpen}, thread(5, "right", path, line, "nit"), 1, true)))
	const threadRowID = "thread-5"
	if m := idAttr.FindStringSubmatch(th); m == nil || m[1] != threadRowID {
		t.Errorf("thread root id = %v, want %q so later posts, resolves and deletes find the row", m, threadRowID)
	}
	for _, sel := range hxTargets(th) {
		if strings.HasSuffix(sel, "-preview") {
			continue
		}
		if id := targetedID(t, sel); id != threadRowID {
			t.Errorf("thread target %q, want #%s", sel, threadRowID)
		}
	}
}

func TestPRFileDiff_DeletedRowOffersALeftSideForm(t *testing.T) {
	const path = "src/app.go"
	page := renderHTML(t, prFileDiff(filesData(nil), modifiedFile(path)))

	var slotSel string
	for _, m := range addCommentBtn.FindAllStringSubmatch(page, -1) {
		u, err := url.Parse(html.UnescapeString(m[1]))
		if err != nil {
			t.Fatal(err)
		}
		if q := u.Query(); q.Get("side") == "left" {
			if q.Get("line") != "2" {
				t.Errorf("left form asks for line %q, want the old line 2", q.Get("line"))
			}
			slotSel = html.UnescapeString(m[2])
		}
	}
	if slotSel == "" {
		t.Fatalf("no left-side + button in\n%s", page)
	}
	if idCounts(page)[targetedID(t, slotSel)] != 1 {
		t.Errorf("left + button target %q does not select one page element", slotSel)
	}

	form := renderHTML(t, fragments.LineCommentForm(view.LineCommentFormFragData{
		Owner: "acme", RepoName: "widgets", PullNumber: 7, Path: path, Line: 2, Side: "left",
	}))
	requireContains(t, form, `name="diff_side" value="left"`, `name="line" value="2"`)
	if rowID := targetedID(t, hxTargets(form)[0]); idCounts(page)[rowID] != 1 {
		t.Errorf("left form posts into %q, which selects %d page elements, want 1", rowID, idCounts(page)[rowID])
	}
}

func TestPRFileDiff_LeftThreadRendersUnderTheDeletedRow(t *testing.T) {
	data := filesData(map[view.LineCommentKey][]view.RenderedThread{
		{Side: "left", Path: "src/app.go", Line: 2}: {thread(1, "left", "src/app.go", 2, "why drop this")},
	})
	for _, row := range diffRows(t, renderHTML(t, prFileDiff(data, modifiedFile("src/app.go")))) {
		if row.code == "var x = 1" && !reflect.DeepEqual(row.threads, []string{"why drop this"}) {
			t.Errorf("threads under the deleted row = %q", row.threads)
		}
	}
}

func TestPRFileDiff_GutterButtonRevealsOnHoverAndFocus(t *testing.T) {
	page := renderHTML(t, prFileDiff(filesData(nil), modifiedFile("src/app.go")))
	requireContains(t, page, `class="line-comment-button"`, `aria-label="Comment on deleted line 2"`)
}

func TestPRFileDiff_AddCommentURLKeepsThePath(t *testing.T) {
	const path = "docs/R&D#1+2.md"
	page := renderHTML(t, prFileDiff(filesData(nil), modifiedFile(path)))

	btns := addCommentBtn.FindAllStringSubmatch(page, -1)
	if len(btns) == 0 {
		t.Fatal("no + buttons rendered")
	}
	for _, m := range btns {
		u, err := url.Parse(html.UnescapeString(m[1]))
		if err != nil {
			t.Fatalf("parse %q: %v", m[1], err)
		}
		if got := u.Query().Get("path"); got != path {
			t.Errorf("form URL %q carries path %q, want %q", u, got, path)
		}
	}
}

const (
	hlCtx = `<span class="hl-k">CTX</span>`
	hlDel = `<span class="hl-k">DEL</span>`
	hlAdd = `<span class="hl-k">ADD</span>`
)

func highlightedModifiedFile() service.FileDiff {
	f := modifiedFile("app.go")
	f.Hunks[0].Lines[0].HTML = hlCtx
	f.Hunks[0].Lines[1].HTML = hlDel
	f.Hunks[0].Lines[2].HTML = hlAdd
	return f
}

func requireContains(t *testing.T, out string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestPRFileDiff_HighlightedLinesKeepOnlyTheMarkerColor(t *testing.T) {
	out := renderHTML(t, prFileDiff(filesData(nil), highlightedModifiedFile()))
	requireContains(t, out,
		`whitespace-pre"><span class="text-destructive">-</span>`+hlDel+`</td>`,
		`whitespace-pre"><span class="text-success">+</span>`+hlAdd+`</td>`,
		`whitespace-pre text-foreground/85"> func main() {}</td>`,
	)
}

func TestPRFileDiff_PlainLinesKeepTheWholeLineColor(t *testing.T) {
	out := renderHTML(t, prFileDiff(filesData(nil), modifiedFile("app.go")))
	requireContains(t, out,
		`whitespace-pre text-destructive">-var x = 1</td>`,
		`whitespace-pre text-success">+var x = 2</td>`,
		`whitespace-pre text-foreground/85"> package app</td>`,
	)
}

func TestPRFileSplitDiff_HighlightsBothSides(t *testing.T) {
	out := renderHTML(t, prFileSplitDiff(filesData(nil), highlightedModifiedFile()))
	requireContains(t, out,
		`bg-diff-del"><span class="text-destructive">-</span>`+hlDel+`</td>`,
		`bg-diff-add"><span class="text-success">+</span>`+hlAdd+`</td>`,
	)
	if got := strings.Count(out, hlCtx); got != 2 {
		t.Errorf("context line highlighted %d times, want once per side", got)
	}
}

func TestPRFileSplitDiff_PlainCellsKeepTheWholeLineColor(t *testing.T) {
	out := renderHTML(t, prFileSplitDiff(filesData(nil), modifiedFile("app.go")))
	requireContains(t, out,
		`bg-diff-del text-destructive">-var x = 1</td>`,
		`bg-diff-add text-success">+var x = 2</td>`,
	)
}

func TestPullFiles_NewFileRendersOneTableForBothViews(t *testing.T) {
	f := highlightedModifiedFile()
	f.IsNew = true
	data := filesData(nil)
	data.Diff = &service.PRDiffResult{Files: []service.FileDiff{f}}
	out := renderHTML(t, pullFilesBody(data))
	if strings.Contains(out, `class="diff-split"`) || strings.Contains(out, `class="diff-unified"`) {
		t.Errorf("a new file must not depend on the view toggle: %s", out)
	}
	if n := strings.Count(out, hlAdd); n != 1 {
		t.Errorf("added line rendered %d times, want 1", n)
	}
}

// static/diff-threads.js moves a thread to the split row that names its line, so every commentable line needs one.
func TestPRFileDiff_BothViewsNameTheSameLinesAndOfferComments(t *testing.T) {
	unified := renderHTML(t, prFileDiff(filesData(nil), modifiedFile("app.go")))
	split := renderHTML(t, prFileSplitDiff(filesData(nil), modifiedFile("app.go")))
	names := func(out, attr string) map[string]bool {
		set := map[string]bool{}
		for _, m := range regexp.MustCompile(attr+`="([^"]*)"`).FindAllStringSubmatch(out, -1) {
			for _, k := range strings.Fields(m[1]) {
				set[k] = true
			}
		}
		return set
	}
	lines := names(unified, "data-lines")
	if len(lines) == 0 || !maps.Equal(lines, names(split, "data-lines")) {
		t.Errorf("unified rows name %v, split rows name %v", lines, names(split, "data-lines"))
	}
	for k := range names(unified, "data-line") {
		if !lines[k] {
			t.Errorf("comment slot %s has no row to sit under", k)
		}
	}
	if u, s := names(unified, "hx-target"), names(split, "hx-target"); len(u) == 0 || !maps.Equal(u, s) {
		t.Errorf("comment buttons target %v in unified and %v in split", u, s)
	}
}

func TestPullFiles_ShowsUnresolvedCountsInTheFileListAndSummary(t *testing.T) {
	data := filesData(nil)
	data.Diff = &service.PRDiffResult{Files: []service.FileDiff{modifiedFile("a.go"), modifiedFile("b.go")}}
	data.Tree = []components.DiffFileTreeItem{
		{Path: "a.go", Anchor: "diff-0", Unresolved: 2, Threads: 3},
		{Path: "b.go", Anchor: "diff-1"},
	}
	data.Unresolved = 2

	out := renderHTML(t, pullFilesBody(data))
	requireContains(t, out, `<span id="unresolved-summary" class=`, `>2</strong><span id="unresolved-word"`, `<span id="unresolved-arrows" class=`)
	if n := strings.Count(out, ">2 unresolved conversations</span>"); n != 2 {
		t.Errorf("the list and the tree should each count a.go's unresolved conversations, got %d", n)
	}
	if n := strings.Count(out, "<span data-comments-badge hidden"); n != 2 {
		t.Errorf("b.go has no conversations and must show no badge in either layout, got %d hidden ones", n)
	}

	data.Unresolved = 0
	data.Tree[0].Unresolved = 0
	requireContains(t, renderHTML(t, pullFilesBody(data)), `<span id="unresolved-summary" hidden`, `>3 conversations, none open</span>`)
}

func TestPullFiles_ThreadsAwayFromTheirLineRenderCollapsedAboveTheirFile(t *testing.T) {
	outdated := thread(2, "right", "src/app.go", 2, "line was rewritten")
	now := time.Now()
	outdated.OutdatedAt = &now
	placed := view.PlaceThreads([]service.FileDiff{insertedLineFile("src/app.go")}, []view.RenderedThread{
		thread(1, "right", "src/app.go", 40, "outside every hunk"),
		outdated,
		thread(3, "right", "gone.go", 1, "file left the diff"),
		thread(4, "right", "src/app.go", 2, "on its line"),
	})
	data := filesData(placed.OnLine)
	data.FileThreads, data.DetachedThreads = placed.OnFile, placed.Detached
	data.Diff = &service.PRDiffResult{Files: []service.FileDiff{insertedLineFile("src/app.go")}}

	out := renderHTML(t, pullFilesBody(data))

	at := func(s string) int {
		i := strings.Index(out, s)
		if i < 0 {
			t.Fatalf("%q is not rendered", s)
		}
		return i
	}
	firstFile, firstHunk := at(`id="diff-0"`), at("@@ -1,3 +1,3 @@")
	if at("file left the diff") > firstFile {
		t.Error("a thread on a file no longer in the diff belongs above the first file")
	}
	for _, body := range []string{"outside every hunk", "line was rewritten"} {
		if i := at(body); i < firstFile || i > firstHunk {
			t.Errorf("%q rendered at %d, want it between its file header (%d) and first hunk (%d)", body, i, firstFile, firstHunk)
		}
	}
	if at("on its line") < firstHunk {
		t.Error("a current thread renders under its line, not above the hunks")
	}
	if got := strings.Count(out, ">Outdated</span>"); got != 1 {
		t.Errorf("Outdated pills = %d, want 1: the thread outside every hunk has none", got)
	}
}

func blobbedFile(path, blob string) service.FileDiff {
	f := modifiedFile(path)
	f.NewBlob = plumbing.NewHash(blob)
	return f
}

func viewedData() view.PullFilesData {
	a, b, c := strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("c", 40)
	data := filesData(nil)
	data.Diff = &service.PRDiffResult{Files: []service.FileDiff{blobbedFile("a.go", a), blobbedFile("b.go", b), blobbedFile("c.go", c)}}
	data.Tree = []components.DiffFileTreeItem{
		{Path: "a.go", Anchor: "diff-0", View: "viewed"},
		{Path: "b.go", Anchor: "diff-1", View: "changed"},
		{Path: "c.go", Anchor: "diff-2"},
	}
	data.FileViews = map[string]service.FileViewState{"a.go": service.FileViewed, "b.go": service.FileChanged}
	return data
}

func TestPullFiles_SignedInViewerSeesViewedControlsAndCollapsedViewedFiles(t *testing.T) {
	out := renderHTML(t, pullFilesBody(viewedData()))
	requireContains(t, out,
		`1 of 3 viewed`,
		`aria-label="Viewed"`,
		`data-view="viewed"`,
		`data-view="changed"`,
		`Changed since you viewed it`,
		`Changed since you viewed`,
		`hx-put="/api/v1/repos/acme/widgets/pulls/7/viewed_files?blob=`+strings.Repeat("a", 40)+`&amp;path=a.go"`,
		`hx-delete="/api/v1/repos/acme/widgets/pulls/7/viewed_files?path=a.go"`,
		`data-view-state="viewed"`,
		`data-view-state="changed"`,
	)
	if got := strings.Count(out, `class="diff-viewed-box`); got != 3 {
		t.Errorf("checkboxes = %d, want one per file", got)
	}
	if got := strings.Count(out, `accent-success" checked`); got != 1 {
		t.Errorf("checked boxes = %d, want only the viewed file's", got)
	}
	if got := strings.Count(out, `diff-file-body hidden`); got != 1 {
		t.Errorf("collapsed bodies = %d, want only the viewed file's", got)
	}
}

func TestPullFiles_AnonymousViewerSeesNoViewedControls(t *testing.T) {
	data := viewedData()
	data.CurrentUser = nil
	out := renderHTML(t, pullFilesBody(data))
	for _, absent := range []string{`class="diff-viewed-box`, `/viewed_files?`, `scroll-mt-6" data-view-state="viewed"`, `of 3 viewed`, `aria-label="Viewed"`, `Changed since you viewed`} {
		if strings.Contains(out, absent) {
			t.Errorf("anonymous page contains %q", absent)
		}
	}
	if strings.Contains(out, `diff-file-body hidden`) {
		t.Error("an anonymous page must not collapse any file")
	}
}

func TestPullFiles_MarksConflictingFilesInTheListTreeAndHeader(t *testing.T) {
	data := filesData(nil)
	data.Diff = &service.PRDiffResult{Files: []service.FileDiff{modifiedFile("a.go"), modifiedFile("b.go")}}
	data.Tree = []components.DiffFileTreeItem{
		{Path: "a.go", Anchor: "diff-0", Conflict: true},
		{Path: "b.go", Anchor: "diff-1"},
	}
	data.Conflicts = map[string]bool{"a.go": true}

	out := renderHTML(t, pullFilesBody(data))
	if n := strings.Count(out, ">Conflicts with the base branch</span>"); n != 2 {
		t.Errorf("the list and the tree should each mark a.go once, got %d", n)
	}
	if n := strings.Count(out, "data-file-conflict"); n != 1 {
		t.Errorf("only a.go's header should carry the badge, got %d", n)
	}
	header := out[strings.Index(out, `id="diff-0"`):strings.Index(out, `id="diff-1"`)]
	if !strings.Contains(header, "data-file-conflict") {
		t.Errorf("the badge should be on a.go's header")
	}
}

func treeItems(paths ...string) []components.DiffFileTreeItem {
	items := make([]components.DiffFileTreeItem, len(paths))
	for i, p := range paths {
		items[i] = components.DiffFileTreeItem{Path: p, Anchor: "diff-" + strconv.Itoa(i)}
	}
	return items
}

func TestPRBuildFileTree_JoinsAFolderThatHoldsOnlyAFolder(t *testing.T) {
	var got []string
	var walk func(nodes []*prFileTreeNode, prefix string)
	walk = func(nodes []*prFileTreeNode, prefix string) {
		for _, n := range nodes {
			got = append(got, prefix+n.Name)
			walk(n.Children, prefix+"  ")
		}
	}
	walk(prBuildFileTree(treeItems("cmd/server/static/a.js", "cmd/server/static/b.js", "internal/db/x.sql", "internal/view/pages/p.templ", "README.md")), "")
	want := []string{"cmd/server/static", "  a.js", "  b.js", "internal", "  db", "    x.sql", "  view/pages", "    p.templ", "README.md"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tree = %q\nwant %q", got, want)
	}
}

func TestPullFiles_FindAFileAppearsPastTenFiles(t *testing.T) {
	for n, hidden := range map[int]bool{10: true, 11: false} {
		data := filesData(nil)
		data.Diff = &service.PRDiffResult{}
		var paths []string
		for i := range n {
			paths = append(paths, "f"+strconv.Itoa(i)+".go")
			data.Diff.Files = append(data.Diff.Files, modifiedFile(paths[i]))
		}
		data.Tree = treeItems(paths...)
		out := renderHTML(t, pullFilesBody(data))
		box := out[:strings.Index(out, `id="diff-files-search"`)]
		if got := strings.HasSuffix(box[:strings.LastIndex(box, ">")], "hidden"); got != hidden {
			t.Errorf("%d files: search hidden = %v, want %v", n, got, hidden)
		}
	}
}

func TestPullFiles_ThreadRowsDescribeThemselvesToThePanel(t *testing.T) {
	pending := thread(3, "right", "a.go", 2, "held")
	id := int64(9)
	pending.Comments[0].PendingReviewID = &id
	resolved := thread(2, "right", "a.go", 2, "done")
	now := time.Now()
	resolved.ResolvedAt = &now
	data := filesData(map[view.LineCommentKey][]view.RenderedThread{
		{Side: "right", Path: "a.go", Line: 2}: {thread(1, "right", "a.go", 2, "use the helper", "ok"), resolved, pending},
	})
	out := renderHTML(t, prFileDiff(data, modifiedFile("a.go")))
	requireContains(t, out, `data-comments="2"`, `data-text="use the helper"`, `data-by="daisy"`, `data-place="2"`)
	for _, state := range []string{"open", "resolved", "pending"} {
		if n := strings.Count(out, `data-thread="`+state+`"`); n != 1 {
			t.Errorf("%d rows are %s, want 1", n, state)
		}
	}
}

func TestPullFiles_StepsOnlyBetweenTwoOrMoreUnresolved(t *testing.T) {
	data := filesData(nil)
	data.Diff = &service.PRDiffResult{Files: []service.FileDiff{modifiedFile("a.go")}}
	data.Tree = []components.DiffFileTreeItem{{Path: "a.go", Anchor: "diff-0", Unresolved: 1, Threads: 1}}
	data.Unresolved = 1
	out := renderHTML(t, pullFilesBody(data))
	requireContains(t, out, `<span id="unresolved-arrows" hidden`, `<template id="thread-marker">`, `<template id="thread-float">`)
}
