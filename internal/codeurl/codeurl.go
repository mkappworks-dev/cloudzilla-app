package codeurl

import (
	"net/url"
	"strings"
)

func Escape(p string) string {
	segs := strings.Split(p, "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	return strings.Join(segs, "/")
}

func Path(owner, repo, kind, ref, path string) string {
	u := "/" + owner + "/" + repo + "/" + kind + "/" + Escape(ref)
	if path != "" {
		u += "/" + Escape(path)
	}
	return u
}
