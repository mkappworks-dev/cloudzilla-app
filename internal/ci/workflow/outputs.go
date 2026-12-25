package workflow

import (
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

var outputNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)

func ValidOutputName(s string) bool { return outputNameRe.MatchString(s) }

func (d *decoder) stepID(n *yaml.Node, seen map[string]bool) string {
	id := d.literal(n, "id")
	switch {
	case id == "":
	case !ValidOutputName(id):
		d.errAt(n, "id %q must be letters, digits, - and _, and start with a letter or _", id)
	case seen[id]:
		d.errAt(n, "duplicate step id %q", id)
	}
	seen[id] = true
	return id
}

func (d *decoder) outputs(n *yaml.Node) map[string]string {
	out := map[string]string{}
	n = deref(n)
	if n.Kind != yaml.MappingNode {
		d.errAt(n, "outputs must be a mapping of names to values")
		return out
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := n.Content[i]
		if _, dup := out[k.Value]; dup {
			d.errAt(k, "duplicate output %q", k.Value)
			continue
		}
		if !ValidOutputName(k.Value) {
			d.errAt(k, "output name %q must be letters, digits, - and _, and start with a letter or _", k.Value)
		}
		out[k.Value] = d.str(n.Content[i+1], "output")
	}
	return out
}

func (d *decoder) afterSteps(decode func()) {
	d.stepsRun = allSteps
	decode()
	d.stepsRun = noSteps
}

func (d *decoder) stepRefs(refs []ref, steps []Step) {
	for _, r := range refs {
		if r.path[0] != "steps" {
			continue
		}
		expr, id := strings.Join(r.path, "."), r.path[1]
		at := slices.IndexFunc(steps, func(s Step) bool { return s.ID == id })
		switch {
		case r.stepsRun == noSteps:
			d.errAt(r.at, "%s can only be used in a step, and in a job's outputs, artifacts and environment url", expr)
		case at < 0:
			d.errAt(r.at, "%s: the %s has no step with the id %q", expr, d.owner(), id)
		case at >= r.stepsRun:
			d.errAt(r.at, "%s: step %q has not run yet", expr, id)
		case steps[at].call != nil && steps[at].call.action != nil:
			if _, ok := steps[at].call.action.outputs[r.path[3]]; !ok {
				d.errAt(r.at, "%s: %s has no output %q", expr, steps[at].call.action.source.label(), r.path[3])
			}
		}
	}
}

func (d *decoder) owner() string {
	if d.inAction {
		return "action"
	}
	return "job"
}

func (d *decoder) needsRefs(r *rawJob, byID map[string]*rawJob) {
	for _, ref := range r.refs {
		if ref.path[0] != "needs" || !readsOutput(ref.path) {
			continue
		}
		expr, id, name := strings.Join(ref.path, "."), ref.path[1], ref.path[3]
		if !slices.Contains(r.needs, id) {
			d.errAt(ref.at, "%s: job %q does not list %q in needs", expr, r.id, id)
			continue
		}
		dep := byID[id]
		// A called file that could not be read has its own error.
		if dep == nil || dep.call != nil && dep.called == nil {
			continue
		}
		if _, ok := dep.job.Outputs[name]; !ok {
			d.errAt(ref.at, "%s: job %q has no output %q", expr, id, name)
		}
	}
}

func (d *decoder) workflowRefs(refs []ref) {
	for _, r := range refs {
		if readsOutput(r.path) {
			d.errAt(r.at, "%s can only be used inside a job", strings.Join(r.path, "."))
		}
	}
}
