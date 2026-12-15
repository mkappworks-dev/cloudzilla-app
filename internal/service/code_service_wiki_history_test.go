package service

import (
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
	if err := svc.WikiPageSave("alice", "proj", slug, content, author, message); err != nil {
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
	if err := svc.WikiPageSetOrder("alice", "proj", []string{"Other", "Home"}, wikiTestAuthor); err != nil {
		t.Fatalf("WikiPageSetOrder: %v", err)
	}
	saveWikiPage(t, svc, "Home", "# Home\n\nMore and more.\n", "Polish Home", wikiTestAuthor)

	got, err := svc.WikiPageRevisions("alice", "proj", "Home", 1, 30)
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
	if err := svc.WikiPageRename("alice", "proj", "Getting-started", "Home", wikiTestAuthor, ""); err != nil {
		t.Fatalf("WikiPageRename: %v", err)
	}
	saveWikiPage(t, svc, "Home", "# Start\n\nStep one. Step two.\n", "Update Home", wikiTestAuthor)

	got, err := svc.WikiPageRevisions("alice", "proj", "Home", 1, 30)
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
	if err := svc.WikiPageDelete("alice", "proj", "Notes", wikiTestAuthor); err != nil {
		t.Fatalf("WikiPageDelete: %v", err)
	}
	saveWikiPage(t, svc, "Notes", "# New notes\n", "Recreate Notes", wikiTestAuthor)

	got, err := svc.WikiPageRevisions("alice", "proj", "Notes", 1, 30)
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

	got, err := svc.WikiPageRevisions("alice", "proj", "Home", 1, 30)
	if err != nil || got.Total != 0 || len(got.Revisions) != 0 {
		t.Errorf("no wiki: %+v, %v", got, err)
	}
	saveWikiPage(t, svc, "Home", "# Home\n", "Add Home", wikiTestAuthor)
	got, err = svc.WikiPageRevisions("alice", "proj", "Never", 1, 30)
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

	got, err := svc.WikiPageRevisions("alice", "proj", "Home", 2, 2)
	if err != nil {
		t.Fatalf("WikiPageRevisions: %v", err)
	}
	if want := []string{"Edit c", "Edit b"}; got.Page != 2 || got.TotalPages != 3 || !reflect.DeepEqual(revisionMessages(got.Revisions), want) {
		t.Errorf("page 2 = page %d of %d, %v; want %v", got.Page, got.TotalPages, revisionMessages(got.Revisions), want)
	}
	got, _ = svc.WikiPageRevisions("alice", "proj", "Home", 9, 2)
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
	if err := svc.WikiPageSetOrder("alice", "proj", []string{"E", "D", "C", "B", "A"}, daisy); err != nil {
		t.Fatalf("WikiPageSetOrder: %v", err)
	}

	got, err := svc.WikiPageLastEdits("alice", "proj", []string{"A", "B", "C", "D", "E", "Missing"})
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

	empty, err := newWikiTestService(t).WikiPageLastEdits("alice", "proj", []string{"Home"})
	if err != nil || len(empty) != 0 {
		t.Errorf("empty wiki = %+v, %v", empty, err)
	}
}
