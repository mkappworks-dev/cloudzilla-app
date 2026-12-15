package service

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
)

var pipNameSeparatorsRe = regexp.MustCompile(`[-_.]+`)

// NormalizePipName is PEP 503 normalisation: lowercase, runs of -_. to one -.
func NormalizePipName(name string) string {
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
	if mgr == "pip" {
		pkg = NormalizePipName(pkg)
	}
	segments := strings.Split(pkg, "/")
	for i, seg := range segments {
		segments[i] = url.PathEscape(seg)
	}
	return strings.TrimRight(base, "/") + "/" + strings.Join(segments, "/"), true
}
