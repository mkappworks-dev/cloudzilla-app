package workflow

import (
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

const MaxEnvironmentURLBytes = 2 << 10

var environmentNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

func ValidEnvironmentName(s string) bool { return environmentNameRe.MatchString(s) }

func ValidEnvironmentURL(s string) bool {
	lower := strings.ToLower(s)
	return len(s) <= MaxEnvironmentURLBytes && (strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://")) &&
		!strings.ContainsFunc(s, func(r rune) bool { return r <= ' ' || r == 0x7f })
}

// The references of the name are returned apart: the server resolves it, so they ask nothing of the runner.
func (d *decoder) environment(n *yaml.Node, j *Job) []ref {
	var nameRefs []ref
	name := func(v *yaml.Node) {
		first := len(d.refs)
		j.Environment = d.str(v, "environment name")
		d.refuseRefs(first, func(path []string) bool {
			return path[0] == "env" || path[0] == "secrets" || path[0] == "steps" || readsSecret(path)
		}, "environment name can't use %s")
		nameRefs = append(nameRefs, d.refs[first:]...)
		d.refs = d.refs[:first]
		if !strings.Contains(j.Environment, "${{") && !ValidEnvironmentName(j.Environment) {
			d.errAt(v, "environment name %q must be letters, digits, dots, dashes and underscores, and start with a letter or digit, up to 100", j.Environment)
		}
	}
	n = deref(n)
	if n.Kind == yaml.ScalarNode {
		name(n)
		return nameRefs
	}
	seen := d.mapping(n, "environment", map[string]func(k, v *yaml.Node){
		"name": func(_, v *yaml.Node) { name(v) },
		"url": func(_, v *yaml.Node) {
			d.afterSteps(func() { j.EnvironmentURL = d.str(v, "environment url") })
			if !strings.Contains(j.EnvironmentURL, "${{") && !ValidEnvironmentURL(j.EnvironmentURL) {
				d.errAt(v, "environment url must start with https:// or http:// and be at most %d bytes", MaxEnvironmentURLBytes)
			}
		},
	})
	if seen["name"] == nil && n.Kind == yaml.MappingNode {
		d.errAt(n, `environment requires "name"`)
	}
	return nameRefs
}
