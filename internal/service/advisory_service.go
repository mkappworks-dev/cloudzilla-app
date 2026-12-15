package service

import (
	"context"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// AdvisoryService loads OSV advisory feeds and matches dependencies against them.
type AdvisoryService struct {
	store  *store.AdvisoryStore
	client *http.Client
}

func NewAdvisoryService(st *store.AdvisoryStore) *AdvisoryService {
	return &AdvisoryService{store: st}
}

// WithHTTPClient sets the client a sync from an https URL uses.
func (s *AdvisoryService) WithHTTPClient(c *http.Client) *AdvisoryService {
	s.client = c
	return s
}

// AdvisoryEcosystemReport is what one sync did to one package manager's feed.
type AdvisoryEcosystemReport struct {
	PackageMgr string
	Loaded     int
	Withdrawn  int
	GitOnly    int
}

// AdvisorySyncReport is what one sync did.
type AdvisorySyncReport struct {
	Ecosystems []AdvisoryEcosystemReport
	// Unsupported counts affected entries in ecosystems the dependency graph does not read.
	Unsupported int
	Malformed   int
}

// Sync replaces the advisories of every package manager found in the input, each in its own transaction, and leaves
// the others alone. A malformed document is counted and skipped.
func (s *AdvisoryService) Sync(ctx context.Context, from string) (AdvisorySyncReport, error) {
	in, err := readOSVInput(ctx, from, s.client)
	if err != nil {
		return AdvisorySyncReport{}, err
	}
	report := AdvisorySyncReport{Malformed: in.malformed}
	byMgr := map[string]*AdvisoryEcosystemReport{}
	docsByMgr := map[string]map[string]model.AdvisoryDocument{}
	found := func(mgr string) *AdvisoryEcosystemReport {
		if r, ok := byMgr[mgr]; ok {
			return r
		}
		byMgr[mgr] = &AdvisoryEcosystemReport{PackageMgr: mgr}
		docsByMgr[mgr] = map[string]model.AdvisoryDocument{}
		return byMgr[mgr]
	}
	for _, doc := range in.docs {
		report.Unsupported += doc.Unsupported
		for mgr, n := range doc.GitOnly {
			found(mgr).GitOnly += n
		}
		perMgr := map[string][]model.AdvisoryAffected{}
		for _, a := range doc.Affected {
			perMgr[a.PackageMgr] = append(perMgr[a.PackageMgr], a)
		}
		for mgr, affected := range perMgr {
			r := found(mgr)
			if doc.Withdrawn {
				r.Withdrawn++
				continue
			}
			prev, dup := docsByMgr[mgr][doc.Advisory.OSVID]
			if dup && modifiedAfter(prev.Advisory, doc.Advisory) {
				continue
			}
			docsByMgr[mgr][doc.Advisory.OSVID] = model.AdvisoryDocument{Advisory: doc.Advisory, Affected: affected}
		}
	}

	source := feedSource(from)
	mgrs := make([]string, 0, len(byMgr))
	for mgr := range byMgr {
		mgrs = append(mgrs, mgr)
	}
	sort.Strings(mgrs)
	for _, mgr := range mgrs {
		docs := make([]model.AdvisoryDocument, 0, len(docsByMgr[mgr]))
		for _, d := range docsByMgr[mgr] {
			docs = append(docs, d)
		}
		sort.Slice(docs, func(i, j int) bool { return docs[i].Advisory.OSVID < docs[j].Advisory.OSVID })
		if err := s.store.ReplaceEcosystem(ctx, mgr, docs, source); err != nil {
			return report, err
		}
		byMgr[mgr].Loaded = len(docs)
		report.Ecosystems = append(report.Ecosystems, *byMgr[mgr])
	}
	return report, nil
}

func modifiedAfter(a, b model.Advisory) bool {
	return a.ModifiedAt != nil && (b.ModifiedAt == nil || a.ModifiedAt.After(*b.ModifiedAt))
}

// feedSource drops a URL's credentials and query, which may carry a token, before the source is stored.
func feedSource(from string) string {
	u, err := url.Parse(from)
	if err != nil || u.Scheme == "" {
		if abs, absErr := filepath.Abs(from); absErr == nil {
			return abs
		}
		return from
	}
	u.User, u.RawQuery, u.Fragment = nil, "", ""
	return u.String()
}

// FeedStatus returns the last sync of each package manager that has a feed.
func (s *AdvisoryService) FeedStatus(ctx context.Context) ([]model.AdvisoryFeed, error) {
	return s.store.ListFeeds(ctx)
}

// Why a dependency was not checked against advisories.
const (
	AdvisoryReasonRange       = "range"
	AdvisoryReasonNoVersion   = "no_version"
	AdvisoryReasonUnparseable = "unparseable"
	AdvisoryReasonNoFeed      = "no_feed"
	AdvisoryReasonUnsupported = "unsupported"
)

// AdvisoryVerdict is the advisory check of one dependency. Checked with no Matches means no known advisories; a
// dependency that was not checked carries a Reason and is never reported as safe.
type AdvisoryVerdict struct {
	Checked bool
	Reason  string
	Matches []AdvisoryMatch
	// Fix is the lowest release that clears every match; empty when one match names no fixed version.
	Fix string
}

var severityRank = map[string]int{
	model.SeverityCritical: 4, model.SeverityHigh: 3, model.SeverityModerate: 2, model.SeverityLow: 1,
}

// WorstSeverity is the most severe match's severity, or "" with no matches.
func (v AdvisoryVerdict) WorstSeverity() string {
	worst := ""
	for _, m := range v.Matches {
		if worst == "" || severityRank[m.Severity] > severityRank[worst] {
			worst = m.Severity
		}
	}
	return worst
}

// ForDependencies returns one verdict per dependency, in order, from one feed query and one batched advisory query.
func (s *AdvisoryService) ForDependencies(ctx context.Context, deps []model.RepoDependency) ([]AdvisoryVerdict, error) {
	verdicts := make([]AdvisoryVerdict, len(deps))
	if len(deps) == 0 {
		return verdicts, nil
	}
	feeds, err := s.store.ListFeeds(ctx)
	if err != nil {
		return nil, err
	}
	loaded := make(map[string]bool, len(feeds))
	for _, f := range feeds {
		loaded[f.PackageMgr] = true
	}

	refs := make([]model.PackageRef, len(deps))
	var pairs []model.PackageRef
	seen := map[model.PackageRef]bool{}
	for i, d := range deps {
		switch {
		case d.Version == "":
			verdicts[i].Reason = AdvisoryReasonNoVersion
		case !d.Pinned:
			verdicts[i].Reason = AdvisoryReasonRange
		case !loaded[d.PackageMgr]:
			verdicts[i].Reason = AdvisoryReasonNoFeed
		case versionSchemes[d.PackageMgr].parse == nil:
			verdicts[i].Reason = AdvisoryReasonUnsupported
		default:
			name := d.Package
			if d.PackageMgr == "pip" {
				name = NormalizePipName(name)
			}
			refs[i] = model.PackageRef{PackageMgr: d.PackageMgr, Package: name}
			if !seen[refs[i]] {
				seen[refs[i]] = true
				pairs = append(pairs, refs[i])
			}
		}
	}

	rows, err := s.store.ListAffected(ctx, pairs)
	if err != nil {
		return nil, err
	}
	byRef := map[model.PackageRef][]model.AffectedAdvisory{}
	for _, r := range rows {
		ref := model.PackageRef{PackageMgr: r.Affected.PackageMgr, Package: r.Affected.Package}
		byRef[ref] = append(byRef[ref], r)
	}
	for i, d := range deps {
		if verdicts[i].Reason != "" {
			continue
		}
		matches, ok := matchAdvisories(d.PackageMgr, d.Version, byRef[refs[i]])
		if !ok {
			verdicts[i].Reason = AdvisoryReasonUnparseable
			continue
		}
		verdicts[i] = AdvisoryVerdict{Checked: true, Matches: matches, Fix: fixVersion(d.PackageMgr, matches)}
	}
	return verdicts, nil
}
