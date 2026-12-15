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
