package service

import (
	"regexp"
	"strings"
)

// pep440Re is the PEP 440 version pattern from the packaging library, which also accepts the spellings PEP 440
// normalises (alpha, -1 for post, a leading v).
var pep440Re = regexp.MustCompile(`(?i)^\s*v?(?:(?:([0-9]+)!)?([0-9]+(?:\.[0-9]+)*)` +
	`([-_.]?(alpha|a|beta|b|preview|pre|c|rc)[-_.]?([0-9]+)?)?` +
	`((?:-([0-9]+))|(?:[-_.]?(post|rev|r)[-_.]?([0-9]+)?))?` +
	`([-_.]?(dev)[-_.]?([0-9]+)?)?)(?:\+([a-z0-9]+(?:[-_.][a-z0-9]+)*))?\s*$`)

type pep440 struct {
	epoch   string
	release []string
	// pre is the phase rank (a=0, b=1, rc=2) and number; hasPre false sorts after every pre-release.
	hasPre  bool
	preRank int
	preNum  string
	hasPost bool
	postNum string
	hasDev  bool
	devNum  string
}

var pep440Scheme = versionScheme{parse: func(s string) (parsedVersion, bool) {
	v, ok := parsePEP440(s)
	return v, ok
}}

func parsePEP440(s string) (pep440, bool) {
	m := pep440Re.FindStringSubmatch(s)
	if m == nil {
		return pep440{}, false
	}
	v := pep440{epoch: m[1], release: strings.Split(m[2], ".")}
	if v.epoch == "" {
		v.epoch = "0"
	}
	// Trailing zeros do not change a release: 1.0 == 1.0.0.
	for len(v.release) > 1 && strings.TrimLeft(v.release[len(v.release)-1], "0") == "" {
		v.release = v.release[:len(v.release)-1]
	}
	if m[4] != "" {
		v.hasPre, v.preNum = true, numOrZero(m[5])
		switch strings.ToLower(m[4]) {
		case "a", "alpha":
			v.preRank = 0
		case "b", "beta":
			v.preRank = 1
		default:
			v.preRank = 2
		}
	}
	if m[6] != "" {
		v.hasPost, v.postNum = true, numOrZero(m[7]+m[9])
	}
	if m[11] != "" {
		v.hasDev, v.devNum = true, numOrZero(m[12])
	}
	return v, true
}

func numOrZero(s string) string {
	if s == "" {
		return "0"
	}
	return s
}

func (a pep440) compare(other parsedVersion) int {
	b := other.(pep440)
	if c := compareNumeric(a.epoch, b.epoch); c != 0 {
		return c
	}
	for i := 0; i < len(a.release) || i < len(b.release); i++ {
		x, y := "0", "0"
		if i < len(a.release) {
			x = a.release[i]
		}
		if i < len(b.release) {
			y = b.release[i]
		}
		if c := compareNumeric(x, y); c != 0 {
			return c
		}
	}
	if c := comparePhase(a.preKey(), b.preKey()); c != 0 {
		return c
	}
	if c := comparePhase(a.postKey(), b.postKey()); c != 0 {
		return c
	}
	return comparePhase(a.devKey(), b.devKey())
}

// phaseKey orders an optional segment: edge -1 sorts before every present value, +1 after; 0 compares rank, then num.
type phaseKey struct {
	edge int
	rank int
	num  string
}

func comparePhase(a, b phaseKey) int {
	if a.edge != b.edge {
		if a.edge < b.edge {
			return -1
		}
		return 1
	}
	if a.edge != 0 {
		return 0
	}
	if a.rank != b.rank {
		if a.rank < b.rank {
			return -1
		}
		return 1
	}
	return compareNumeric(a.num, b.num)
}

func (v pep440) preKey() phaseKey {
	switch {
	case v.hasPre:
		return phaseKey{rank: v.preRank, num: v.preNum}
	case v.hasDev && !v.hasPost:
		// 1.0.dev1 sorts before 1.0a1.
		return phaseKey{edge: -1}
	}
	return phaseKey{edge: 1}
}

func (v pep440) postKey() phaseKey {
	if v.hasPost {
		return phaseKey{num: v.postNum}
	}
	return phaseKey{edge: -1}
}

func (v pep440) devKey() phaseKey {
	if v.hasDev {
		return phaseKey{num: v.devNum}
	}
	return phaseKey{edge: 1}
}
