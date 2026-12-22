package service

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
)

var pipNameSeparatorsRe = regexp.MustCompile(`[-_.]+`)

// PEP 503: lowercase, with each run of -_. turned into one -.
func canonicalPackageName(mgr, name string) string {
	if mgr != "pip" {
		return name
	}
	return pipNameSeparatorsRe.ReplaceAllString(strings.ToLower(name), "-")
}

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
