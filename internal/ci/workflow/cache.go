package workflow

import (
	"fmt"
	"path"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
)

const maxCaches = 5

// StepDir is the directory of the Job's home where the runner keeps the files of each Step.
const StepDir = ".cz-step"

func (d *decoder) caches(n *yaml.Node) []runnerapi.CacheSpec {
	n = deref(n)
	if n.Kind != yaml.SequenceNode {
		d.errAt(n, "cache must be a list")
		return nil
	}
	if len(n.Content) > maxCaches {
		d.errAt(n, "%d caches is over the limit of %d per job", len(n.Content), maxCaches)
		return nil
	}
	var out []runnerapi.CacheSpec
	first := len(d.refs)
	for _, c := range n.Content {
		out = append(out, d.cache(c))
	}
	d.refuseRefs(first, readsSecret, "a cache can't use %s: its key is stored and shown in the settings")
	return out
}

func (d *decoder) cacheKey(n *yaml.Node, what, key string) {
	switch {
	case strings.Contains(key, "${{"):
	case len(key) > runnerapi.MaxCacheKeyBytes:
		d.errAt(n, "%s is over the limit of %d bytes", what, runnerapi.MaxCacheKeyBytes)
	case strings.ContainsAny(key, "\r\n"):
		d.errAt(n, "%s must be one line", what)
	}
}

func (d *decoder) hashPatterns(n *yaml.Node, e *Expr) {
	walk(e.root, func(c node) {
		call, ok := c.(callNode)
		if !ok || call.name != "hashfiles" {
			return
		}
		for _, a := range call.args {
			lit, ok := a.(litNode)
			if !ok {
				continue
			}
			p := toStr(lit.v)
			glob, neg := strings.CutPrefix(p, "!")
			if glob = strings.TrimPrefix(glob, "./"); neg {
				glob = "!" + glob
			}
			d.pathPattern(n, "hashFiles", glob)
		}
	})
}

func (d *decoder) cache(n *yaml.Node) runnerapi.CacheSpec {
	var c runnerapi.CacheSpec
	seen := d.mapping(n, "a cache", map[string]func(k, v *yaml.Node){
		"key": func(_, v *yaml.Node) {
			d.hashing(func() { c.Key = strings.TrimSpace(d.str(v, "cache key")) })
			if c.Key == "" {
				d.errAt(v, "cache key must not be empty")
			}
			d.cacheKey(v, "cache key", c.Key)
		},
		"path": func(_, v *yaml.Node) {
			if c.Paths = d.lines(v, "cache path"); len(c.Paths) == 0 {
				d.errAt(v, "cache path must not be empty")
			}
			for _, p := range c.Paths {
				if strings.Contains(p, "${{") {
					continue
				}
				if _, _, err := CachePath(p); err != nil {
					d.errAt(v, "%v", err)
				}
			}
		},
		"restore-keys": func(_, v *yaml.Node) {
			d.hashing(func() { c.RestoreKeys = d.lines(v, "restore-keys") })
			if count := len(c.RestoreKeys); count > runnerapi.MaxCacheRestoreKeys {
				d.errAt(v, "%d restore-keys is over the limit of %d", count, runnerapi.MaxCacheRestoreKeys)
			}
			for _, k := range c.RestoreKeys {
				d.cacheKey(v, "restore-keys", k)
			}
		},
	})
	for _, req := range []string{"key", "path"} {
		if deref(n).Kind == yaml.MappingNode && seen[req] == nil {
			d.errAt(n, "a cache requires %q", req)
		}
	}
	return c
}

// hashing decodes a value that the runner resolves while it still has the checkout.
func (d *decoder) hashing(decode func()) {
	d.canHash = true
	decode()
	d.canHash = false
}

// lines reads a string, a string of several lines or a list of strings.
func (d *decoder) lines(n *yaml.Node, what string) []string {
	n = deref(n)
	items := []*yaml.Node{n}
	if n.Kind == yaml.SequenceNode {
		items = n.Content
	}
	var out []string
	size := 0
	for _, it := range items {
		it = deref(it)
		if it.Kind != yaml.ScalarNode {
			d.errAt(it, "%s must be a string or a list of strings", what)
			continue
		}
		if isNull(it) {
			continue
		}
		for line := range strings.SplitSeq(it.Value, "\n") {
			if line = strings.TrimSpace(line); line != "" {
				d.template(it, what, line)
				out = append(out, line)
				size += len(line) + 1
			}
		}
	}
	if size > maxListBytes {
		d.errAt(n, "%s is over the limit of %d KiB", what, maxListBytes>>10)
		return out[:1]
	}
	return out
}

// CachePath cleans a declared path and says whether it is below the Job's home or the checkout.
func CachePath(p string) (clean string, inHome bool, err error) {
	if strings.ContainsAny(p, "*?[") {
		return "", false, fmt.Errorf("cache path %q: patterns are not supported", p)
	}
	for _, r := range p {
		if r < ' ' {
			return "", false, fmt.Errorf("cache path %s holds a control character", strconv.Quote(p))
		}
	}
	rel, inHome := strings.CutPrefix(p, "~/")
	clean = path.Clean(rel)
	if p == "" || p == "~" || path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", false, fmt.Errorf("cache path %q must be inside the checkout or below ~/", p)
	}
	if inHome && clean == "." {
		return "", false, fmt.Errorf("cache path %q must name a directory below ~/", p)
	}
	if inHome && (clean == StepDir || strings.HasPrefix(clean, StepDir+"/")) {
		return "", false, fmt.Errorf("cache path %q belongs to the runner", p)
	}
	return clean, inHome, nil
}
