package view

import (
	"net/url"
	"slices"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type ImportBanner struct {
	Host, Missing string
	Paused        bool
	// Empty for a viewer who may not see the job.
	StatusURL string
}

type ImportKindRow struct {
	Label                  string
	Done, Missing, LeftOut int
	State                  ImportKindState
}

type ImportKindState string

const (
	ImportKindWaiting ImportKindState = "Waiting"
	ImportKindActive  ImportKindState = "In progress"
	ImportKindStopped ImportKindState = "Stopped"
	ImportKindDone    ImportKindState = "Done"
)

type ImportProblem struct{ What, Reason, SourceURL string }

func ImportHost(sourceURL string) string {
	u, err := url.Parse(sourceURL)
	if err != nil {
		return sourceURL
	}
	return u.Host
}

func ImportProviderName(provider string) string {
	if provider == model.ImportProviderGitLab {
		return "GitLab"
	}
	return "GitHub"
}

// ImportedThings names what a job was asked to bring, as in "issues, pull requests and releases".
func ImportedThings(j model.Import) string {
	var names []string
	for _, t := range []struct {
		on   bool
		name string
	}{{j.Issues, "issues"}, {j.Pulls, "pull requests"}, {j.Wiki, "wiki pages"}, {j.Releases, "releases"}} {
		if t.on {
			names = append(names, t.name)
		}
	}
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

var importKinds = []struct {
	kind   model.ImportKind
	one    string
	many   string
	stage  model.ImportStage
	wanted func(model.Import) bool
}{
	{model.ImportLabel, "Label", "Labels", model.ImportStageLabels, wantsThreads},
	{model.ImportMilestone, "Milestone", "Milestones", model.ImportStageMilestones, wantsThreads},
	{model.ImportIssue, "Issue", "Issues", model.ImportStageIssues, func(j model.Import) bool { return j.Issues }},
	{model.ImportPull, "Pull request", "Pull requests", model.ImportStagePulls, wantsPulls},
	{model.ImportComment, "Comment", "Comments", model.ImportStageComments, wantsThreads},
	{model.ImportReview, "Review", "Reviews", model.ImportStageReviews, wantsPulls},
	{model.ImportThread, "Review conversation", "Review conversations", model.ImportStageReviews, wantsPulls},
	{model.ImportRelease, "Release", "Releases", model.ImportStageReleases, wantsReleases},
	{model.ImportFile, "Release file", "Release files", model.ImportStageReleases, wantsReleases},
	{model.ImportWikiPage, "Wiki page", "Wiki pages", model.ImportStageWiki, func(j model.Import) bool { return j.Wiki }},
	{model.ImportImage, "Image", "Images", "", nil},
	{model.ImportLFS, "Git LFS", "Git LFS files", "", nil},
	{model.ImportLimit, "Record limit", "Record limit", "", nil},
}

func wantsThreads(j model.Import) bool  { return j.Issues || j.Pulls }
func wantsPulls(j model.Import) bool    { return j.Pulls }
func wantsReleases(j model.Import) bool { return j.Releases }

// The order the server works in; the kinds above are listed for reading.
var importStageOrder = []model.ImportStage{
	model.ImportStageLabels, model.ImportStageMilestones, model.ImportStageIssues, model.ImportStagePulls, model.ImportStageComments,
	model.ImportStageReviews, model.ImportStageReleases, model.ImportStageWiki, model.ImportStagePeople,
}

func ImportKindRows(j model.Import, counts []model.ImportCount) []ImportKindRow {
	if !j.HasMetadata() {
		return nil
	}
	at := slices.Index(importStageOrder, j.Stage)
	var rows []ImportKindRow
	for _, k := range importKinds {
		if k.wanted == nil || !k.wanted(j) {
			continue
		}
		row := ImportKindRow{Label: k.many, State: ImportKindWaiting}
		if i := slices.IndexFunc(counts, func(c model.ImportCount) bool { return c.Kind == k.kind }); i >= 0 {
			row.Done, row.Missing, row.LeftOut = counts[i].Done, counts[i].Problems, counts[i].LeftOut
		}
		switch stage := slices.Index(importStageOrder, k.stage); {
		case j.Status == model.ImportDone && j.Error == "", stage < at:
			row.State = ImportKindDone
		case j.Stopped():
			row.State = ImportKindStopped
		case stage == at:
			row.State = ImportKindActive
		}
		rows = append(rows, row)
	}
	return rows
}

func ImportKindLabel(kind model.ImportKind, n int) string {
	for _, k := range importKinds {
		if k.kind == kind {
			if n == 1 {
				return k.one
			}
			return k.many
		}
	}
	return string(kind)
}

func ImportProblems(items []model.ImportItem) []ImportProblem {
	out := make([]ImportProblem, len(items))
	for i, it := range items {
		what := ImportKindLabel(it.Kind, 1)
		switch {
		case it.Key == "*" && it.Kind != model.ImportLimit:
			what = ImportKindLabel(it.Kind, 2)
		case it.Kind == model.ImportIssue, it.Kind == model.ImportPull:
			what += " #" + it.Key
		}
		out[i] = ImportProblem{What: what, Reason: it.Reason, SourceURL: it.SourceURL}
	}
	return out
}
