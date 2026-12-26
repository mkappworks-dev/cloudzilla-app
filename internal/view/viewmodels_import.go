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
	StatusURL     string
}

type ImportedFrom struct{ Host, StatusURL string }

type ImportKindRow struct {
	Label                  string
	Done, Missing, LeftOut int
	Total, Percent         int
	State                  ImportKindState
	Code                   bool
}

type ImportKindState string

const (
	ImportKindWaiting ImportKindState = "Waiting"
	ImportKindActive  ImportKindState = "In progress"
	ImportKindStopped ImportKindState = "Stopped"
	ImportKindDone    ImportKindState = "Done"
)

type ImportProblem struct {
	What, Reason, SourceURL string
	Count                   int
}

func ImportSteps(rows []ImportKindRow) (done int) {
	for _, r := range rows {
		if r.State == ImportKindDone {
			done++
		}
	}
	return done
}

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

func ImportedThings(j model.Import) string {
	var names []string
	for _, t := range []struct {
		on   bool
		name string
	}{{j.Issues, "issues"}, {j.Pulls, "pull requests"}, {j.Wiki, "wiki pages"}, {j.Releases, "releases"}, {j.Discussions, "discussions"}, {j.Packages, "packages"}} {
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
	{model.ImportLabel, "Label", "Labels", model.ImportStageLabels, func(j model.Import) bool { return wantsThreads(j) || j.Discussions }},
	{model.ImportMilestone, "Milestone", "Milestones", model.ImportStageMilestones, wantsThreads},
	{model.ImportIssue, "Issue", "Issues", model.ImportStageIssues, func(j model.Import) bool { return j.Issues }},
	{model.ImportPull, "Pull request", "Pull requests", model.ImportStagePulls, wantsPulls},
	{model.ImportComment, "Comment", "Comments", model.ImportStageComments, wantsThreads},
	{model.ImportReview, "Review", "Reviews", model.ImportStageReviews, wantsPulls},
	{model.ImportThread, "Review conversation", "Review conversations", model.ImportStageReviews, wantsPulls},
	{model.ImportDiscussion, "Discussion", "Discussions", model.ImportStageDiscussions, wantsDiscussions},
	{model.ImportReply, "Discussion reply", "Discussion replies", model.ImportStageReplies, wantsDiscussions},
	{model.ImportRelease, "Release", "Releases", model.ImportStageReleases, wantsReleases},
	{model.ImportFile, "Release file", "Release files", model.ImportStageReleases, wantsReleases},
	{model.ImportWikiPage, "Wiki page", "Wiki pages", model.ImportStageWiki, func(j model.Import) bool { return j.Wiki }},
	{model.ImportImageTag, "Image tag", "Image tags", model.ImportStageImages, func(j model.Import) bool { return j.Packages }},
	{model.ImportPackageFile, "Package file", "Package files", model.ImportStageFiles, func(j model.Import) bool { return j.Packages && j.Provider == model.ImportProviderGitLab }},
	{model.ImportPackage, "Package", "Packages", "", nil},
	{model.ImportPackageLimit, "Package limit", "Package limit", "", nil},
	{model.ImportPoll, "Poll", "Polls", "", nil},
	{model.ImportImage, "Image", "Images", "", nil},
	{model.ImportLFS, "Git LFS", "Git LFS files", "", nil},
	{model.ImportLimit, "Record limit", "Record limit", "", nil},
}

func wantsThreads(j model.Import) bool     { return j.Issues || j.Pulls }
func wantsPulls(j model.Import) bool       { return j.Pulls }
func wantsDiscussions(j model.Import) bool { return j.Discussions }
func wantsReleases(j model.Import) bool    { return j.Releases }

var importStageOrder = []model.ImportStage{
	model.ImportStageLabels, model.ImportStageMilestones, model.ImportStageIssues, model.ImportStagePulls, model.ImportStageComments,
	model.ImportStageReviews, model.ImportStageDiscussions, model.ImportStageReplies, model.ImportStageReleases, model.ImportStageWiki, model.ImportStagePeople,
	model.ImportStageImages, model.ImportStageFiles,
}

func ImportKindRows(j model.Import, counts []model.ImportCount) []ImportKindRow {
	at := slices.Index(importStageOrder, j.Stage)
	code := ImportKindRow{Label: "Code", State: ImportKindActive, Code: true}
	switch {
	case at >= 0 || j.Status == model.ImportDone:
		code.State = ImportKindDone
	case j.Stopped():
		code.State = ImportKindStopped
	case j.Status == model.ImportQueued:
		code.State = ImportKindWaiting
	}
	rows := []ImportKindRow{code}
	for _, k := range importKinds {
		if k.wanted == nil || !k.wanted(j) {
			continue
		}
		row, total := ImportKindRow{Label: k.many, State: ImportKindWaiting}, 0
		if i := slices.IndexFunc(counts, func(c model.ImportCount) bool { return c.Kind == k.kind }); i >= 0 {
			row.Done, row.Missing, row.LeftOut = counts[i].Done, counts[i].Problems, counts[i].LeftOut
			if counts[i].Total != nil {
				total = *counts[i].Total
			}
		}
		switch stage := slices.Index(importStageOrder, k.stage); {
		case j.Status == model.ImportDone && j.Error == "", stage < at:
			row.State = ImportKindDone
		case j.Stopped():
			row.State = ImportKindStopped
		case stage == at:
			row.State = ImportKindActive
		}
		if settled := row.Done + row.Missing + row.LeftOut; row.State != ImportKindDone && total > 0 && settled <= total {
			row.Total, row.Percent = total, 100*settled/total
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
	var out []ImportProblem
	for _, it := range items {
		what := ImportKindLabel(it.Kind, 1)
		switch {
		case it.Key == "*" && it.Kind != model.ImportLimit:
			what = ImportKindLabel(it.Kind, 2)
		case it.Kind == model.ImportPackage && strings.HasPrefix(it.Key, "list:"):
			what = ImportKindLabel(it.Kind, 2)
		case it.Kind == model.ImportPackage, it.Kind == model.ImportImageTag, it.Kind == model.ImportPackageFile:
			what += " " + it.Key
		case it.Kind == model.ImportIssue, it.Kind == model.ImportPull, it.Kind == model.ImportDiscussion:
			what += " #" + it.Key
		}
		if i := slices.IndexFunc(out, func(p ImportProblem) bool {
			return p.What == what && p.Reason == it.Reason && p.SourceURL == it.SourceURL
		}); i >= 0 {
			out[i].Count++
			continue
		}
		out = append(out, ImportProblem{What: what, Reason: it.Reason, SourceURL: it.SourceURL, Count: 1})
	}
	return out
}
