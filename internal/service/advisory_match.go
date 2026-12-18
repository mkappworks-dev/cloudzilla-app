package service

import (
	"sort"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// advisoryManagers is every package manager the advisory feed covers: its OSV ecosystem and its version order.
var advisoryManagers = map[string]struct {
	ecosystem string
	scheme    versionScheme
}{
	"go":       {"Go", semverScheme},
	"npm":      {"npm", semverScheme},
	"cargo":    {"crates.io", semverScheme},
	"pip":      {"PyPI", pep440Scheme},
	"rubygems": {"RubyGems", gemScheme},
}

func versionSchemeFor(mgr string) (versionScheme, bool) {
	m, ok := advisoryManagers[mgr]
	return m.scheme, ok
}

// AdvisoryMatch is one advisory that affects a dependency's pinned version.
type AdvisoryMatch struct {
	OSVID    string
	Summary  string
	Severity string
	// Affected is the matched range for display ("≥ 1.0.0, < 1.5.0"), or the listed version.
	Affected string
	// Fixed is the release that ends the matched range; empty when the advisory names none.
	Fixed string
}

// cleanPin drops the "=" and spaces some manifests keep on an exact pin (Cargo's "=1.2.3", pip's "===1.2.3"), and a
// Gemfile.lock platform suffix.
func cleanPin(mgr, version string) string {
	version = strings.TrimLeft(version, "= ")
	if mgr == "rubygems" {
		version = stripGemPlatform(version)
	}
	return version
}

// matchAdvisories returns the advisories, among rows for one package, whose ranges or versions include version, one
// match per advisory in OSV id order. ok is false when the manager has no order or version does not parse under it.
func matchAdvisories(mgr, version string, rows []model.AffectedAdvisory) (matches []AdvisoryMatch, ok bool) {
	scheme, known := versionSchemeFor(mgr)
	if !known {
		return nil, false
	}
	v, ok := scheme.parse(cleanPin(mgr, version))
	if !ok {
		return nil, false
	}
	seen := map[string]bool{}
	for _, row := range rows {
		if seen[row.Advisory.OSVID] {
			continue
		}
		m, hit := matchAffected(mgr, scheme, version, v, row.Affected)
		if !hit {
			continue
		}
		seen[row.Advisory.OSVID] = true
		m.OSVID, m.Summary, m.Severity = row.Advisory.OSVID, row.Advisory.Summary, row.Advisory.Severity
		matches = append(matches, m)
	}
	sort.Slice(matches, func(i, j int) bool { return matches[i].OSVID < matches[j].OSVID })
	return matches, true
}

func matchAffected(mgr string, scheme versionScheme, raw string, v parsedVersion, a model.AdvisoryAffected) (AdvisoryMatch, bool) {
	for _, r := range a.Ranges {
		if m, hit := evalRange(mgr, scheme, v, r); hit {
			return m, true
		}
	}
	for _, listed := range a.Versions {
		lv, ok := scheme.parse(listed)
		if listed == cleanPin(mgr, raw) || (ok && lv.compare(v) == 0) {
			return AdvisoryMatch{Affected: displayVersion(mgr, listed), Fixed: nextFix(mgr, scheme, v, a.Ranges)}, true
		}
	}
	return AdvisoryMatch{}, false
}

type rangeEvent struct {
	model.AdvisoryEvent
	at   parsedVersion
	zero bool
}

func (e rangeEvent) version() string {
	switch {
	case e.Introduced != "":
		return e.Introduced
	case e.Fixed != "":
		return e.Fixed
	case e.LastAffected != "":
		return e.LastAffected
	}
	return e.Limit
}

// sortedEvents parses and orders a range's events; an event whose version does not parse is dropped.
func sortedEvents(scheme versionScheme, r model.AdvisoryRange) []rangeEvent {
	events := make([]rangeEvent, 0, len(r.Events))
	for _, ev := range r.Events {
		e := rangeEvent{AdvisoryEvent: ev}
		if ev.Introduced == "0" {
			e.zero = true
		} else if at, ok := scheme.parse(e.version()); ok {
			e.at = at
		} else {
			continue
		}
		events = append(events, e)
	}
	sort.SliceStable(events, func(i, j int) bool {
		a, b := events[i], events[j]
		if a.zero || b.zero {
			return a.zero && !b.zero
		}
		return a.at.compare(b.at) < 0
	})
	return events
}

// evalRange applies OSV's algorithm: walk the events in version order; introduced turns affected on, and fixed or
// limit at or below v, or last_affected below v, turns it off.
func evalRange(mgr string, scheme versionScheme, v parsedVersion, r model.AdvisoryRange) (AdvisoryMatch, bool) {
	events := sortedEvents(scheme, r)
	affected, start := false, -1
	for i, e := range events {
		switch {
		case e.Introduced != "":
			if e.zero || v.compare(e.at) >= 0 {
				affected, start = true, i
			}
		case e.Fixed != "", e.Limit != "":
			if v.compare(e.at) >= 0 {
				affected = false
			}
		case e.LastAffected != "":
			if v.compare(e.at) > 0 {
				affected = false
			}
		}
	}
	if !affected {
		return AdvisoryMatch{}, false
	}
	var bounds []string
	if !events[start].zero {
		bounds = append(bounds, "≥ "+displayVersion(mgr, events[start].Introduced))
	}
	m := AdvisoryMatch{}
	if end := closingEvent(events[start+1:]); end != nil {
		switch {
		case end.Fixed != "":
			bounds = append(bounds, "< "+displayVersion(mgr, end.Fixed))
			m.Fixed = displayVersion(mgr, end.Fixed)
		case end.Limit != "":
			bounds = append(bounds, "< "+displayVersion(mgr, end.Limit))
		case end.LastAffected != "":
			bounds = append(bounds, "≤ "+displayVersion(mgr, end.LastAffected))
		}
	}
	m.Affected = strings.Join(bounds, ", ")
	if m.Affected == "" {
		m.Affected = "all versions"
	}
	return m, true
}

// closingEvent is the first event that ends an affected interval.
func closingEvent(events []rangeEvent) *rangeEvent {
	for i := range events {
		if events[i].Introduced == "" {
			return &events[i]
		}
	}
	return nil
}

// nextFix is the lowest fixed event above v in any range, for a version matched through the versions list.
func nextFix(mgr string, scheme versionScheme, v parsedVersion, ranges []model.AdvisoryRange) string {
	var best rangeEvent
	found := false
	for _, r := range ranges {
		for _, e := range sortedEvents(scheme, r) {
			if e.Fixed == "" || e.at.compare(v) <= 0 {
				continue
			}
			if !found || e.at.compare(best.at) < 0 {
				best, found = e, true
			}
		}
	}
	if !found {
		return ""
	}
	return displayVersion(mgr, best.Fixed)
}

// displayVersion writes a version the way the manifest does: Go modules carry a "v" that OSV's Go ranges omit.
func displayVersion(mgr, v string) string {
	if mgr == "go" && v != "" && !strings.HasPrefix(v, "v") {
		return "v" + v
	}
	return v
}

// fixVersion is the lowest release at or above every match's fixed version, or "" when one match has no fix.
func fixVersion(mgr string, matches []AdvisoryMatch) string {
	scheme, ok := versionSchemeFor(mgr)
	if !ok || len(matches) == 0 {
		return ""
	}
	var best parsedVersion
	fix := ""
	for _, m := range matches {
		if m.Fixed == "" {
			return ""
		}
		v, ok := scheme.parse(m.Fixed)
		if !ok {
			return ""
		}
		if best == nil || v.compare(best) > 0 {
			best, fix = v, m.Fixed
		}
	}
	return fix
}
