package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// osvEcosystems maps the OSV ecosystems the dependency graph reads to its package managers.
var osvEcosystems = map[string]string{
	"Go":        "go",
	"npm":       "npm",
	"PyPI":      "pip",
	"crates.io": "cargo",
	"RubyGems":  "rubygems",
}

// OSVEcosystem names the OSV ecosystem of a package manager, or "" for one with no feed.
func OSVEcosystem(mgr string) string {
	for eco, m := range osvEcosystems {
		if m == mgr {
			return eco
		}
	}
	return ""
}

var osvSeverities = map[string]string{
	"LOW":      model.SeverityLow,
	"MODERATE": model.SeverityModerate,
	"HIGH":     model.SeverityHigh,
	"CRITICAL": model.SeverityCritical,
}

// OSVDocument is one parsed OSV record: the affected entries of supported ecosystems, and what was skipped.
type OSVDocument struct {
	model.AdvisoryDocument
	Withdrawn bool
	// GitOnly counts, per package manager, affected entries dropped because their only ranges are of type GIT.
	GitOnly map[string]int
	// Unsupported counts affected entries in an ecosystem the dependency graph does not read.
	Unsupported int
}

type osvRecord struct {
	ID        string     `json:"id"`
	Summary   string     `json:"summary"`
	Details   string     `json:"details"`
	Published *time.Time `json:"published"`
	Modified  *time.Time `json:"modified"`
	Withdrawn *time.Time `json:"withdrawn"`
	Affected  []struct {
		Package struct {
			Ecosystem string `json:"ecosystem"`
			Name      string `json:"name"`
		} `json:"package"`
		Ranges   []model.AdvisoryRange `json:"ranges"`
		Versions []string              `json:"versions"`
	} `json:"affected"`
	DatabaseSpecific struct {
		Severity any `json:"severity"`
	} `json:"database_specific"`
}

var errOSVNoID = errors.New("osv: document has no id")

// ParseOSV reads one OSV JSON document.
func ParseOSV(data []byte) (OSVDocument, error) {
	var rec osvRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		return OSVDocument{}, fmt.Errorf("osv: %w", err)
	}
	if rec.ID == "" {
		return OSVDocument{}, errOSVNoID
	}
	summary := rec.Summary
	if summary == "" {
		summary, _, _ = strings.Cut(strings.TrimSpace(rec.Details), "\n")
	}
	severity := model.SeverityUnknown
	if raw, ok := rec.DatabaseSpecific.Severity.(string); ok {
		if s, known := osvSeverities[strings.ToUpper(raw)]; known {
			severity = s
		}
	}
	doc := OSVDocument{
		AdvisoryDocument: model.AdvisoryDocument{Advisory: model.Advisory{
			OSVID: rec.ID, Summary: summary, Severity: severity, PublishedAt: rec.Published, ModifiedAt: rec.Modified,
		}},
		Withdrawn: rec.Withdrawn != nil,
		GitOnly:   map[string]int{},
	}
	for _, a := range rec.Affected {
		mgr, ok := osvEcosystems[a.Package.Ecosystem]
		if !ok || a.Package.Name == "" {
			doc.Unsupported++
			continue
		}
		ranges := make([]model.AdvisoryRange, 0, len(a.Ranges))
		for _, r := range a.Ranges {
			if r.Type == "SEMVER" || r.Type == "ECOSYSTEM" {
				ranges = append(ranges, r)
			}
		}
		if len(ranges) == 0 && len(a.Versions) == 0 {
			if len(a.Ranges) > 0 {
				doc.GitOnly[mgr]++
			}
			continue
		}
		name := a.Package.Name
		if mgr == "pip" {
			name = NormalizePipName(name)
		}
		versions := a.Versions
		if versions == nil {
			versions = []string{}
		}
		doc.Affected = append(doc.Affected, model.AdvisoryAffected{
			PackageMgr: mgr, Package: name, Ranges: ranges, Versions: versions,
		})
	}
	return doc, nil
}
