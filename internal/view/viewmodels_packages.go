package view

import (
	"cmp"
	"net/url"
	"slices"
	"sort"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type PackageCounts struct{ All, Container, Generic int }

func FilterPackages(all []model.PackageSummary, typ, q string) ([]model.PackageSummary, PackageCounts) {
	q = strings.ToLower(strings.TrimSpace(q))
	var counts PackageCounts
	shown := make([]model.PackageSummary, 0, len(all))
	for _, p := range all {
		if q != "" && !strings.Contains(strings.ToLower(p.Name), q) {
			continue
		}
		counts.All++
		switch p.Type {
		case model.PackageTypeContainer:
			counts.Container++
		case model.PackageTypeGeneric:
			counts.Generic++
		}
		if typ == model.PackageTypeContainer || typ == model.PackageTypeGeneric {
			if p.Type != typ {
				continue
			}
		}
		shown = append(shown, p)
	}
	return shown, counts
}

func RegistryHost(baseURL string) string {
	u, err := url.Parse(baseURL)
	if err != nil {
		return ""
	}
	return u.Host
}

func PullCommand(host, owner, name string, tags []model.TagRow, untagged []model.ManifestRow, newest string) string {
	image := host + "/" + owner + "/" + name
	switch {
	case len(tags) > 0:
		tag := tags[0].Name
		for _, t := range tags {
			if t.Name == newest {
				tag = t.Name
			}
		}
		return "docker pull " + image + ":" + tag
	case len(untagged) > 0:
		return "docker pull " + image + "@" + untagged[0].Digest
	}
	return "docker pull " + image
}

func (d PackageDetailData) PullTag(tag string) string {
	return PullCommand(d.Host, d.Pkg.OwnerName, d.Pkg.Name, []model.TagRow{{Name: tag}}, nil, tag)
}

type TagBuild struct {
	model.TagRow
	Tags []string
}

func TagBuilds(tags []model.TagRow) []TagBuild {
	var out []TagBuild
	for _, t := range tags {
		i := slices.IndexFunc(out, func(b TagBuild) bool { return b.Digest == t.Digest })
		if i < 0 {
			out = append(out, TagBuild{TagRow: t, Tags: []string{t.Name}})
			continue
		}
		b := &out[i]
		b.Tags = append(b.Tags, t.Name)
		b.PullCount += t.PullCount
		if t.UpdatedAt.After(b.UpdatedAt) {
			b.UpdatedAt, b.Publisher = t.UpdatedAt, t.Publisher
		}
	}
	for _, b := range out {
		slices.SortFunc(b.Tags, func(x, y string) int {
			switch "latest" {
			case x:
				return -1
			case y:
				return 1
			}
			return cmp.Or(cmp.Compare(len(y), len(x)), cmp.Compare(x, y))
		})
	}
	slices.SortStableFunc(out, func(x, y TagBuild) int { return y.UpdatedAt.Compare(x.UpdatedAt) })
	return out
}

func (d PackageDetailData) Builds() []TagBuild {
	builds := TagBuilds(d.Tags)
	if d.OldestFirst {
		slices.Reverse(builds)
	}
	return builds
}

func (d PackageDetailData) UntaggedBuilds() []model.ManifestRow {
	rows := slices.Clone(d.Untagged)
	if d.OldestFirst {
		slices.Reverse(rows)
	}
	return rows
}

func (d PackageDetailData) PinDigest() string {
	if i := slices.IndexFunc(d.Tags, func(t model.TagRow) bool { return t.Name == d.Pkg.LatestVersion }); i >= 0 {
		return d.Tags[i].Digest
	}
	if builds := TagBuilds(d.Tags); len(builds) > 0 {
		return builds[0].Digest
	}
	return ""
}

type PackagesData struct {
	BasePage
	Repo     model.Repository
	Packages []model.PackageSummary
	Counts   PackageCounts
	Type     string
	Query    string
	CanWrite bool
	// Empty is true when the repository has no package at all, not merely none matching the filter.
	Empty   bool
	Host    string
	BaseURL string
}

// Pkg.OwnerName is the path owner, which differs from Repo.OwnerName after a transfer.
type PackageDetailData struct {
	BasePage
	Repo          model.Repository
	Pkg           model.PackageSummary
	Host          string
	Mismatch      bool
	CanWrite      bool
	CanDelete     bool
	Command       string
	Tags          []model.TagRow
	Untagged      []model.ManifestRow
	OldestFirst   bool
	Versions      []model.GenericVersionFiles
	Platforms     []string
	ReadmeHTML    string
	ReadmeName    string
	Used, Limit   int64
	RelinkTargets []string
	Error         string
}

type OwnerPackagesData struct {
	Owner       string
	Packages    []model.PackageSummary
	Total       int
	Type, Repo  string
	RepoOptions []string
	CanManage   bool
	Targets     []string
}

func FilterOwnerPackages(all []model.PackageSummary, typ, repo string) []model.PackageSummary {
	shown := make([]model.PackageSummary, 0, len(all))
	for _, p := range all {
		if (typ == model.PackageTypeContainer || typ == model.PackageTypeGeneric) && p.Type != typ {
			continue
		}
		if repo != "" && p.RepoName != repo {
			continue
		}
		shown = append(shown, p)
	}
	return shown
}

func OwnerPackageRepos(all []model.PackageSummary) []string {
	seen := map[string]bool{}
	var names []string
	for _, p := range all {
		if !seen[p.RepoName] {
			seen[p.RepoName] = true
			names = append(names, p.RepoName)
		}
	}
	sort.Strings(names)
	return names
}
