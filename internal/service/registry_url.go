package service

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
)

var pipNameSeparatorsRe = regexp.MustCompile(`[-_.]+`)

// canonicalPackageName is the name a package is matched and linked by: pip names get PEP 503 normalisation
// (lowercase, runs of -_. to one -), every other manager's name is kept as written.
func canonicalPackageName(mgr, name string) string {
	if mgr != "pip" {
		return name
	}
	return pipNameSeparatorsRe.ReplaceAllString(strings.ToLower(name), "-")
}

// RegistryURL builds the registry page of a package with no request; false for an unknown manager or with external
// links off.
func RegistryURL(mgr, pkg string, cfg config.AdvisoriesConfig) (string, bool) {
	if !cfg.ExternalLinks || pkg == "" {
		return "", false
	}
	base, ok := cfg.RegistryURLs[mgr]
	if !ok {
		if base, ok = config.DefaultRegistryURLs[mgr]; !ok {
			return "", false
		}
	}
	pkg = canonicalPackageName(mgr, pkg)
	segments := strings.Split(pkg, "/")
	for i, seg := range segments {
		segments[i] = url.PathEscape(seg)
	}
	return strings.TrimRight(base, "/") + "/" + strings.Join(segments, "/"), true
}
