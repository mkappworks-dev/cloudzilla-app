package pages_test

import (
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestReleases_NoZeroCountAndSourceArchive(t *testing.T) {
	published := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	out := render(t, pages.Releases(view.ReleasesData{
		Owner: "ada", RepoName: "hollow", CanWrite: true,
		Releases: []view.ReleaseView{
			{Release: model.Release{ID: 2, TagName: "v2.0.0", IsDraft: true}, Expanded: true},
			{Release: model.Release{ID: 1, TagName: "v1.0.0", Name: "v1.0.0", PublishedAt: &published}, Expanded: true},
		},
	}))
	if strings.Contains(out, "0 attached files") {
		t.Error("a release without files reads 0 attached files")
	}
	for _, want := range []string{
		`href="/ada/hollow/archive/v1.0.0.zip"`, "Source code only",
		`hx-patch="/api/v1/repos/ada/hollow/releases/2/publish"`, `data-confirm-title="Publish v2.0.0?"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("releases page lacks %q", want)
		}
	}
	if strings.Count(out, "/publish") != 1 {
		t.Error("only the draft offers Publish")
	}
}

func TestRepo_DraftNeverFeaturesAsReleased(t *testing.T) {
	published := time.Now().Add(-48 * time.Hour)
	data := emptyRepoData("alice", false)
	data.Entries = []service.TreeEntryWithLastCommit{{Name: "README.md", Path: "README.md"}}
	data.Releases = []model.Release{
		{ID: 2, TagName: "v2.0.0-draft", IsDraft: true},
		{ID: 1, TagName: "v1.0.0", PublishedAt: &published},
	}
	out := render(t, pages.Repo(data))
	card := out[strings.Index(out, `id="releases-heading"`):]
	if i := strings.Index(card, "v2.0.0-draft"); i < 0 || i < strings.Index(card, "v1.0.0") {
		t.Error("the published release is featured first, with the writer's draft listed after it")
	}
	if !strings.Contains(card, `<span class="truncate">v2.0.0-draft</span>`) {
		t.Error("the draft is listed on its own Draft line")
	}
	data.Releases = data.Releases[:1]
	out = render(t, pages.Repo(data))
	if !strings.Contains(out, "Draft, not yet published") || strings.Contains(out, "Released") {
		t.Error("a lone draft reads as released")
	}
}

// Green means merge and nothing else (docs/ui-overhaul-class-map.md), and "draft" marks a saved draft only.
func TestReleases_PublishIsPrimaryAndNewIsNotADraft(t *testing.T) {
	detail := renderToString(t, pages.ReleaseDetail(view.ReleaseDetailData{
		Owner: "a", RepoName: "r", CanWrite: true, Release: model.Release{ID: 1, TagName: "v1", IsDraft: true},
	}))
	requireAll(t, "draft detail", detail, "Publish release", "bg-primary")
	if strings.Contains(detail, "bg-success-fill") {
		t.Error("a publish button on the draft page is green")
	}
	form := renderToString(t, pages.ReleaseNew(view.ReleaseNewData{Owner: "a", RepoName: "r"}))
	if strings.Contains(form, ">draft<") || strings.Contains(form, "Draft a new release") {
		t.Error("the new release form is labelled a draft")
	}
}

func TestReleases_DatesFollowTheViewersZone(t *testing.T) {
	published := time.Date(2026, 12, 27, 23, 30, 0, 0, time.UTC)
	release := model.Release{ID: 1, TagName: "v1.0.0", PublishedAt: &published}
	repo := emptyRepoData("alice", false)
	repo.Entries = []service.TreeEntryWithLastCommit{{Name: "README.md", Path: "README.md"}}
	repo.Releases = []model.Release{release}
	home := render(t, pages.Repo(repo))

	for name, tc := range map[string]struct {
		out, mode string
		want      int
	}{
		"list": {render(t, pages.Releases(view.ReleasesData{
			Owner: "ada", RepoName: "hollow", Releases: []view.ReleaseView{{Release: release}},
		})), "date", 3},
		"detail": {render(t, pages.ReleaseDetail(view.ReleaseDetailData{
			Owner: "ada", RepoName: "hollow", Release: release,
			Assets: []model.ReleaseAsset{{Name: "a.zip", SHA256: strings.Repeat("0", 64), CreatedAt: published}},
		})), "date", 2},
		"repository sidebar": {home[strings.Index(home, `id="releases-heading"`):], "past", 1},
	} {
		want := `<time datetime="2026-12-27T23:30:00Z" data-local-time="` + tc.mode + `">`
		if n := strings.Count(tc.out, want); n != tc.want {
			t.Errorf("%s: %d of %d dates are marked %s", name, n, tc.want, want)
		}
	}
}
