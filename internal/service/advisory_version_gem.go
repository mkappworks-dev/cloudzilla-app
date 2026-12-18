package service

import (
	"regexp"
	"strings"
)

// gemVersionRe is Gem::Version's ANCHORED_VERSION_PATTERN.
var (
	gemVersionRe  = regexp.MustCompile(`^\s*[0-9]+(?:\.[0-9a-zA-Z]+)*(?:-[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?\s*$`)
	gemSegmentRe  = regexp.MustCompile(`[0-9]+|[a-zA-Z]+`)
	gemPlatformRe = regexp.MustCompile(`-(?:x86|x64|i386|i686|amd64|aarch64|arm|universal|java|jruby|mingw|mswin|darwin|linux|freebsd|solaris|wasm)[0-9A-Za-z_.-]*$`)
)

// stripGemPlatform drops the platform a Gemfile.lock appends to a native gem's version ("1.15.4-x86_64-linux").
func stripGemPlatform(v string) string {
	return gemPlatformRe.ReplaceAllString(v, "")
}

// gemSegment is a numeric segment, or str for one with letters, which sorts as a pre-release.
type gemSegment struct {
	num   string
	str   string
	isStr bool
}

type gemVersion []gemSegment

var gemScheme = versionScheme{parse: func(s string) (parsedVersion, bool) {
	v, ok := parseGem(s)
	return v, ok
}}

func parseGem(s string) (gemVersion, bool) {
	if !gemVersionRe.MatchString(s) {
		return nil, false
	}
	s = strings.ReplaceAll(strings.TrimSpace(s), "-", ".pre.")
	var segs []gemSegment
	for _, part := range gemSegmentRe.FindAllString(s, -1) {
		if isDigits(part) {
			segs = append(segs, gemSegment{num: part})
		} else {
			segs = append(segs, gemSegment{str: part, isStr: true})
		}
	}
	return canonicalGem(segs), true
}

// canonicalGem drops trailing zeros from the release part and from the pre-release part, as Gem::Version does.
func canonicalGem(segs []gemSegment) gemVersion {
	split := len(segs)
	for i, s := range segs {
		if s.isStr {
			split = i
			break
		}
	}
	trim := func(part []gemSegment) []gemSegment {
		for len(part) > 0 && !part[len(part)-1].isStr && strings.TrimLeft(part[len(part)-1].num, "0") == "" {
			part = part[:len(part)-1]
		}
		return part
	}
	out := append([]gemSegment{}, trim(segs[:split])...)
	return append(out, trim(segs[split:])...)
}

func (a gemVersion) compare(other parsedVersion) int {
	b := other.(gemVersion)
	zero := gemSegment{num: "0"}
	for i := 0; i < len(a) || i < len(b); i++ {
		x, y := zero, zero
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		switch {
		case x.isStr && y.isStr:
			if c := strings.Compare(x.str, y.str); c != 0 {
				return c
			}
		case x.isStr:
			return -1
		case y.isStr:
			return 1
		default:
			if c := compareNumeric(x.num, y.num); c != 0 {
				return c
			}
		}
	}
	return 0
}
