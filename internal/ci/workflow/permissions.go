package workflow

import (
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
)

// Names GitHub has and Cloudzilla does not, so a copied file is told apart from a typo.
var unsupportedPermissions = []string{
	"artifact-metadata", "attestations", "checks", "deployments", "discussions", "id-token", "models", "pages",
	"repository-projects", "security-events",
}

func (d *decoder) permissions(n *yaml.Node) jobgrant.Permissions {
	n = deref(n)
	if n.Kind == yaml.ScalarNode {
		switch n.Value {
		case "read-all":
			return jobgrant.All(jobgrant.Read)
		case "write-all":
			return jobgrant.All(jobgrant.Write)
		}
	}
	if n.Kind != yaml.MappingNode {
		d.errAt(n, "permissions must be read-all, write-all or a mapping of names to read, write or none")
		return nil
	}
	out := jobgrant.Permissions{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], deref(n.Content[i+1])
		_, dup := out[k.Value]
		level := jobgrant.Level(v.Value)
		switch {
		case dup:
			d.errAt(k, "duplicate key %q", k.Value)
		case slices.Contains(unsupportedPermissions, k.Value):
			d.errAt(k, "permission %q is not supported", k.Value)
		case !slices.Contains(jobgrant.Names, k.Value):
			d.errAt(k, "unknown permission %q (use %s)", k.Value, strings.Join(jobgrant.Names, ", "))
		case v.Kind != yaml.ScalarNode || level != jobgrant.Read && level != jobgrant.Write && level != jobgrant.None:
			d.errAt(v, "permission %q must be read, write or none", k.Value)
		default:
			out[k.Value] = level
		}
	}
	return out
}
