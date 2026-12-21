package pages_test

import (
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestRepo_CountsOfOneReadSingular(t *testing.T) {
	data := emptyRepoData("alice", false)
	data.Entries = []service.TreeEntryWithLastCommit{{Name: "README.md", Path: "README.md"}}
	data.LatestCommit = view.TreeLatestCommit{SHA: "abc1234", Message: "Initial commit", Author: "alice"}
	data.BranchCount, data.TagCount, data.CommitCount, data.StarCount, data.ForkCount = 1, 1, 1, 1, 1
	data.Heatmap = map[time.Time]int{time.Now().Truncate(24 * time.Hour): 1}
	out := render(t, pages.Repo(data))

	for _, want := range []string{">1 branch</a>", ">1 tag</a>", ">1 commit</a>", "</strong> star</a>", "</strong> fork</a>", "</strong> commit</span>"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, bad := range []string{"1 branches", "1 tags", "1 commits", "</strong> stars", "</strong> forks", "</strong> commits"} {
		if strings.Contains(out, bad) {
			t.Errorf("still plural: %q", bad)
		}
	}
}

func TestRepo_SummaryStripNamesReleaseAndLanguagesBelowLg(t *testing.T) {
	data := emptyRepoData("alice", false)
	data.Entries = []service.TreeEntryWithLastCommit{{Name: "README.md", Path: "README.md"}}
	data.Releases = []model.Release{{TagName: "v2.0.0"}}
	data.Languages = []components.LangBarItem{{Name: "Go", Percent: 70, Color: "#00ADD8"}, {Name: "Shell", Percent: 30, Color: "#89E051"}}
	out := render(t, pages.Repo(data))

	i := strings.Index(out, `aria-label="Repository summary"`)
	if i < 0 {
		t.Fatal("no summary strip")
	}
	strip := out[i:]
	strip = strip[:strings.Index(strip, "</nav>")]
	for _, want := range []string{"/alice/", "/releases/tag/v2.0.0", ">v2.0.0</span>", `aria-label="Languages: Go 70%, Shell 30%"`, `href="#about-heading"`} {
		if !strings.Contains(strip, want) {
			t.Errorf("summary strip missing %q", want)
		}
	}
	if strings.Index(out, `aria-label="Repository summary"`) > strings.Index(out, `id="files-heading"`) {
		t.Error("summary strip should come before the file list")
	}
}
