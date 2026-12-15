package service

import (
	"context"
	"errors"
	"reflect"
	"testing"

	czconfig "github.com/mkappworks-dev/cloudzilla-app/internal/config"
)

func newWikiTestService(t *testing.T) *CodeService {
	t.Helper()
	return NewCodeService(czconfig.GitConfig{ReposRoot: t.TempDir()})
}

func saveWikiPage(t *testing.T, svc *CodeService, slug, content, message string, author GitAuthor) {
	t.Helper()
	if err := svc.WikiPageSave(context.Background(), "alice", "proj", slug, content, author, message); err != nil {
		t.Fatalf("WikiPageSave %s: %v", slug, err)
	}
}

func revisionMessages(revs []WikiRevision) []string {
	out := make([]string, len(revs))
	for i, r := range revs {
		out[i] = r.Message
	}
	return out
}

func TestWikiPageRevisions_NewestFirstAndSkipsReorder(t *testing.T) {
	t.Parallel()
	svc := newWikiTestService(t)
	daisy := GitAuthor{Name: "Daisy K.", Email: "daisy@example.com"}

	saveWikiPage(t, svc, "Home", "# Home\n", "Add Home", wikiTestAuthor)
	saveWikiPage(t, svc, "Other", "# Other\n", "Add Other", wikiTestAuthor)
	saveWikiPage(t, svc, "Home", "# Home\n\nMore.\n", "Expand Home", daisy)
	if err := svc.WikiPageSetOrder(context.Background(), "alice", "proj", []string{"Other", "Home"}, wikiTestAuthor); err != nil {
		t.Fatalf("WikiPageSetOrder: %v", err)
	}
	saveWikiPage(t, svc, "Home", "# Home\n\nMore and more.\n", "Polish Home", wikiTestAuthor)

	got, err := svc.WikiPageRevisions(context.Background(), "alice", "proj", "Home", 1, 30)
	if err != nil {
		t.Fatalf("WikiPageRevisions: %v", err)
	}
	if want := []string{"Polish Home", "Expand Home", "Add Home"}; !reflect.DeepEqual(revisionMessages(got.Revisions), want) {
		t.Errorf("messages = %v, want %v", revisionMessages(got.Revisions), want)
	}
	if got.Total != 3 {
		t.Errorf("Total = %d, want 3", got.Total)
	}
	mid := got.Revisions[1]
	if mid.AuthorName != "Daisy K." || mid.AuthorEmail != "daisy@example.com" || mid.AuthorTime.IsZero() || len(mid.SHA) != 40 {
		t.Errorf("middle revision = %+v", mid)
	}
}

func TestWikiPageRevisions_FollowsARename(t *testing.T) {
	t.Parallel()
	svc := newWikiTestService(t)

	saveWikiPage(t, svc, "Getting-started", "# Start\n", "Add Getting-started", wikiTestAuthor)
	saveWikiPage(t, svc, "Getting-started", "# Start\n\nStep one.\n", "Update Getting-started", wikiTestAuthor)
	if err := svc.WikiPageRename(context.Background(), "alice", "proj", "Getting-started", "Home", wikiTestAuthor, ""); err != nil {
		t.Fatalf("WikiPageRename: %v", err)
	}
	saveWikiPage(t, svc, "Home", "# Start\n\nStep one. Step two.\n", "Update Home", wikiTestAuthor)

	got, err := svc.WikiPageRevisions(context.Background(), "alice", "proj", "Home", 1, 30)
	if err != nil {
		t.Fatalf("WikiPageRevisions: %v", err)
	}
	want := []string{"Update Home", "Rename Getting-started to Home", "Update Getting-started", "Add Getting-started"}
	if !reflect.DeepEqual(revisionMessages(got.Revisions), want) {
		t.Errorf("messages = %v, want %v", revisionMessages(got.Revisions), want)
	}
	if got.Revisions[1].RenamedFrom != "Getting-started" || got.Revisions[2].Slug != "Getting-started" {
		t.Errorf("rename revision = %+v, before it = %+v", got.Revisions[1], got.Revisions[2])
	}
}

func TestWikiPageRevisions_DeleteAndRecreateStartsAfresh(t *testing.T) {
	t.Parallel()
	svc := newWikiTestService(t)

	saveWikiPage(t, svc, "Notes", "# Old notes\n", "Add Notes", wikiTestAuthor)
	if err := svc.WikiPageDelete(context.Background(), "alice", "proj", "Notes", wikiTestAuthor); err != nil {
		t.Fatalf("WikiPageDelete: %v", err)
	}
	saveWikiPage(t, svc, "Notes", "# New notes\n", "Recreate Notes", wikiTestAuthor)

	got, err := svc.WikiPageRevisions(context.Background(), "alice", "proj", "Notes", 1, 30)
	if err != nil {
		t.Fatalf("WikiPageRevisions: %v", err)
	}
	if want := []string{"Recreate Notes"}; !reflect.DeepEqual(revisionMessages(got.Revisions), want) {
		t.Errorf("messages = %v, want %v", revisionMessages(got.Revisions), want)
	}
}

func TestWikiPageRevisions_MissingPageOrWikiHasNone(t *testing.T) {
	t.Parallel()
	svc := newWikiTestService(t)

	got, err := svc.WikiPageRevisions(context.Background(), "alice", "proj", "Home", 1, 30)
	if err != nil || got.Total != 0 || len(got.Revisions) != 0 {
		t.Errorf("no wiki: %+v, %v", got, err)
	}
	saveWikiPage(t, svc, "Home", "# Home\n", "Add Home", wikiTestAuthor)
	got, err = svc.WikiPageRevisions(context.Background(), "alice", "proj", "Never", 1, 30)
	if err != nil || got.Total != 0 || len(got.Revisions) != 0 {
		t.Errorf("missing page: %+v, %v", got, err)
	}
}

func TestWikiPageRevisions_PagesAndClampsToTheLastPage(t *testing.T) {
	t.Parallel()
	svc := newWikiTestService(t)
	for i := range 5 {
		saveWikiPage(t, svc, "Home", "v"+string(rune('a'+i)), "Edit "+string(rune('a'+i)), wikiTestAuthor)
	}

	got, err := svc.WikiPageRevisions(context.Background(), "alice", "proj", "Home", 2, 2)
	if err != nil {
		t.Fatalf("WikiPageRevisions: %v", err)
	}
	if want := []string{"Edit c", "Edit b"}; got.Page != 2 || got.TotalPages != 3 || !reflect.DeepEqual(revisionMessages(got.Revisions), want) {
		t.Errorf("page 2 = page %d of %d, %v; want %v", got.Page, got.TotalPages, revisionMessages(got.Revisions), want)
	}
	got, _ = svc.WikiPageRevisions(context.Background(), "alice", "proj", "Home", 9, 2)
	if want := []string{"Edit a"}; got.Page != 3 || !reflect.DeepEqual(revisionMessages(got.Revisions), want) {
		t.Errorf("out of range = page %d, %v; want 3, %v", got.Page, revisionMessages(got.Revisions), want)
	}
}

func TestWikiPageLastEdits_OneWalkForManySlugs(t *testing.T) {
	t.Parallel()
	svc := newWikiTestService(t)
	daisy := GitAuthor{Name: "Daisy K.", Email: "daisy@example.com"}

	for _, slug := range []string{"A", "B", "C", "D", "E"} {
		saveWikiPage(t, svc, slug, "# "+slug+"\n", "Add "+slug, wikiTestAuthor)
	}
	saveWikiPage(t, svc, "B", "# B\n\nmore\n", "Edit B", daisy)
	if err := svc.WikiPageSetOrder(context.Background(), "alice", "proj", []string{"E", "D", "C", "B", "A"}, daisy); err != nil {
		t.Fatalf("WikiPageSetOrder: %v", err)
	}

	got, err := svc.WikiPageLastEdits(context.Background(), "alice", "proj", []string{"A", "B", "C", "D", "E", "Missing"})
	if err != nil {
		t.Fatalf("WikiPageLastEdits: %v", err)
	}
	want := map[string]string{"A": "Add A", "B": "Edit B", "C": "Add C", "D": "Add D", "E": "Add E"}
	if len(got) != len(want) {
		t.Fatalf("got %d entries, want %d: %+v", len(got), len(want), got)
	}
	for slug, msg := range want {
		if got[slug].Message != msg {
			t.Errorf("%s last edit = %q, want %q", slug, got[slug].Message, msg)
		}
	}
	if got["B"].AuthorName != "Daisy K." {
		t.Errorf("B author = %q", got["B"].AuthorName)
	}

	empty, err := newWikiTestService(t).WikiPageLastEdits(context.Background(), "alice", "proj", []string{"Home"})
	if err != nil || len(empty) != 0 {
		t.Errorf("empty wiki = %+v, %v", empty, err)
	}
}

func TestWikiPageRevision_ShowsTheChangesAndTheTextAtThatRevision(t *testing.T) {
	t.Parallel()
	svc := newWikiTestService(t)

	saveWikiPage(t, svc, "Home", "# Home\n\none\ntwo\n", "Add Home", wikiTestAuthor)
	saveWikiPage(t, svc, "Other", "# Other\n", "Add Other", wikiTestAuthor)
	saveWikiPage(t, svc, "Home", "# Home\n\none\n2\n", "Edit Home", wikiTestAuthor)
	saveWikiPage(t, svc, "Home", "# Home\n\none\n2\nthree\n", "Grow Home", wikiTestAuthor)
	revs, _ := svc.WikiPageRevisions(context.Background(), "alice", "proj", "Home", 1, 30)
	first, middle := revs.Revisions[2], revs.Revisions[1]

	got, err := svc.WikiPageRevision(context.Background(), "alice", "proj", "Home", first.SHA)
	if err != nil {
		t.Fatalf("first revision: %v", err)
	}
	if got.Number != 1 || got.Total != 3 || got.Previous != nil || !got.Diff.IsNew || got.Diff.Added != 4 || got.Diff.Deleted != 0 {
		t.Errorf("first = number %d of %d, previous %v, diff new=%v +%d -%d", got.Number, got.Total, got.Previous, got.Diff.IsNew, got.Diff.Added, got.Diff.Deleted)
	}

	got, err = svc.WikiPageRevision(context.Background(), "alice", "proj", "Home", middle.SHA[:7])
	if err != nil {
		t.Fatalf("middle revision by short SHA: %v", err)
	}
	if got.Revision.SHA != middle.SHA || got.Number != 2 || got.Previous == nil || got.Previous.SHA != first.SHA {
		t.Errorf("middle = %+v", got)
	}
	if got.Content != "# Home\n\none\n2\n" || got.Diff.Added != 1 || got.Diff.Deleted != 1 {
		t.Errorf("middle content %q, diff +%d -%d", got.Content, got.Diff.Added, got.Diff.Deleted)
	}

	other, _ := svc.WikiPageRevisions(context.Background(), "alice", "proj", "Other", 1, 30)
	for _, sha := range []string{other.Revisions[0].SHA, "zzzzzzz", "abc", first.SHA + "0"} {
		if _, err := svc.WikiPageRevision(context.Background(), "alice", "proj", "Home", sha); !errors.Is(err, ErrWikiRevisionNotFound) {
			t.Errorf("sha %q: err = %v, want ErrWikiRevisionNotFound", sha, err)
		}
	}
	if _, err := svc.WikiPageRevision(context.Background(), "alice", "proj", "Never", first.SHA); !errors.Is(err, ErrWikiRevisionNotFound) {
		t.Errorf("missing page: err = %v", err)
	}
}

func TestWikiPageRevision_ARenameShowsNoTextChange(t *testing.T) {
	t.Parallel()
	svc := newWikiTestService(t)
	saveWikiPage(t, svc, "Old", "# Page\n", "Add Old", wikiTestAuthor)
	if err := svc.WikiPageRename(context.Background(), "alice", "proj", "Old", "New", wikiTestAuthor, ""); err != nil {
		t.Fatalf("WikiPageRename: %v", err)
	}
	revs, _ := svc.WikiPageRevisions(context.Background(), "alice", "proj", "New", 1, 30)

	got, err := svc.WikiPageRevision(context.Background(), "alice", "proj", "New", revs.Revisions[0].SHA)
	if err != nil {
		t.Fatalf("WikiPageRevision: %v", err)
	}
	if got.Revision.RenamedFrom != "Old" || got.Diff.OldPath != "Old.md" || got.Diff.NewPath != "New.md" || len(got.Diff.Hunks) != 0 {
		t.Errorf("rename = %+v", got)
	}
}
