package workflow

import (
	"cmp"
	"errors"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
)

const (
	maxWorkflowDepth = 4
	maxActionDepth   = 5
	maxSources       = 20
	maxActionInputs  = 100
)

// Source is the file a uses: value resolved to.
type Source struct {
	Origin Origin
	// File is the path of the action.yml, or of the workflow.
	File    string
	Content []byte
	// Whether the repository belongs to the owner of the Run's.
	SameOwner bool
}

// Resolver finds the files that uses: names. It decides about access, pinning and reachability; the parser about names,
// nesting and limits.
type Resolver interface {
	Resolve(u Uses, wantWorkflow bool) (*Source, error)
}

// Frame is one call of an action. Its Steps stand in the Job's list in place of the calling Step.
type Frame struct {
	// The index of the calling frame, or -1 for the Job itself.
	Parent int
	// The id of the calling Step, for its outputs.
	ID, Name       string
	If             *Expr
	Env            map[string]string
	TimeoutMinutes int
	// With is evaluated in the caller, Defaults in the action.
	With, Defaults map[string]string
	Outputs        map[string]string
	Origin         Origin
	Path           string
}

type stepUses struct {
	at     *yaml.Node
	uses   Uses
	with   map[string]string
	withAt *yaml.Node
	action *action
}

type action struct {
	name           string
	inputs         []actionInput
	outputs        map[string]string
	steps          []Step
	source         *Source
	readsServerURL bool
}

type actionInput struct {
	name     string
	required bool
	value    *string
}

// expansion is shared by all the files of one Run.
type expansion struct {
	resolver Resolver
	files    map[string]resolved
	// Loading stops at the limit: a few small files that call each other can stand for billions of Steps.
	steps, calls, workflows int
	full                    bool
	docs                    map[string]*yaml.Node
}

type resolved struct {
	source *Source
	err    error
}

// ErrPending is a Resolver's answer for a source that has to be fetched before the file can be parsed.
var ErrPending = errors.New("not fetched yet")

func isPending(err error) bool { return errors.Is(err, ErrPending) }

func (x *expansion) resolve(u Uses, wantWorkflow bool) (*Source, error) {
	key := fmt.Sprintf("%v %s@%s %t", u.Origin, u.Path, u.Ref, wantWorkflow)
	if r, ok := x.files[key]; ok {
		return r.source, r.err
	}
	// Failed lookups count too: each one costs the same.
	if len(x.files) >= maxSources {
		return nil, fmt.Errorf("uses %q: a run may use %d actions and workflows", u.Written, maxSources)
	}
	s, err := x.resolver.Resolve(u, wantWorkflow)
	if err != nil {
		err = fmt.Errorf("uses %q: %w", u.Written, err)
	}
	x.files[key] = resolved{s, err}
	return s, err
}

func (s *Source) id() string { return fmt.Sprintf("%v:%s", s.Origin, s.File) }

func (s *Source) label() string {
	if s.Origin.Own() {
		return s.File
	}
	return fmt.Sprintf("%s/%s@%.7s", s.Origin.Name(), s.File, s.Origin.SHA)
}

// chain is how a file was reached: what it may name, and what a cycle repeats.
type chain struct {
	origin     Origin
	ids        []string
	labels     []string
	actions    int
	pinned     bool
	sameOwner  bool
	unpinnedBy string

	// The rest is about the called Workflow the file is, or is used by.
	called bool
	// Names in the file to names of the repository's secrets; nil for all of them, and an empty one is the Workflow token.
	secrets map[string]string
	// What the calling Job asked for, nil for the default, and what that comes to.
	grant, ceiling jobgrant.Permissions
	workflows      []Origin
	// The first repository of another owner on the way here.
	foreign string
}

func (c chain) into(s *Source, u Uses, action bool) (chain, error) {
	next := chain{origin: s.Origin, ids: append(slices.Clone(c.ids), s.id()), labels: append(slices.Clone(c.labels), s.label()),
		pinned: c.pinned && u.Pinned(), sameOwner: c.sameOwner && s.SameOwner, unpinnedBy: c.unpinnedBy}
	if c.pinned && !next.pinned {
		next.unpinnedBy = u.Written
	}
	if slices.Contains(c.ids, s.id()) {
		return next, fmt.Errorf("uses cycle: %s", strings.Join(next.labels, " -> "))
	}
	if action {
		if next.actions = c.actions + 1; next.actions > maxActionDepth {
			return next, fmt.Errorf("uses %q: actions may be nested %d deep", u.Written, maxActionDepth)
		}
	} else if len(next.ids) > maxWorkflowDepth {
		return next, fmt.Errorf("uses %q: workflows may be nested %d deep, counting the first", u.Written, maxWorkflowDepth)
	}
	return next, nil
}

func (d *decoder) usesValue(n *yaml.Node, wantWorkflow bool) *Uses {
	raw := d.literal(n, "uses")
	if raw == "" {
		return nil
	}
	u, err := parseUses(raw, d.chain.origin, wantWorkflow)
	if err != nil {
		d.errAt(n, "%v", err)
		return nil
	}
	return &u
}

func (d *decoder) stringMap(n *yaml.Node, what string) map[string]string {
	out := map[string]string{}
	n = deref(n)
	if isNull(n) {
		return out
	}
	if n.Kind != yaml.MappingNode {
		d.errAt(n, "%s must be a mapping", what)
		return out
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := n.Content[i]
		if _, dup := out[k.Value]; dup {
			d.errAt(k, "duplicate key %q", k.Value)
			continue
		}
		out[k.Value] = d.str(n.Content[i+1], what+" value")
	}
	return out
}

func (d *decoder) loadAction(call *stepUses) {
	x := d.expansion
	if x.calls++; x.steps > d.lim.MaxSteps || x.calls > d.lim.MaxSteps*maxActionDepth {
		if !x.full {
			x.full = true
			d.errAt(call.at, "step limit exceeded: the actions have more than %d steps, the limit per run", d.lim.MaxSteps)
		}
		return
	}
	src, err := d.expansion.resolve(call.uses, false)
	if err != nil {
		d.lookupError(call.at, err)
		return
	}
	next, err := d.chain.into(src, call.uses, true)
	if err != nil {
		d.errAt(call.at, "%v", err)
		return
	}
	in := &decoder{file: src.label(), lim: d.lim, stepsRun: noSteps, inAction: true, expansion: d.expansion, chain: next}
	doc, errs := in.document(src.Content, "action")
	var a *action
	if len(errs) == 0 {
		a = in.action(doc)
		errs = in.errs
	}
	if len(errs) > 0 || x.full {
		d.adopt(errs)
		return
	}
	a.source = src
	a.name = cmp.Or(a.name, call.uses.Written)
	call.action = a
	d.checkWith(call)
}

func (d *decoder) adopt(errs []Error) {
	for _, e := range errs {
		if len(d.errs) < maxErrors {
			d.errs = append(d.errs, e)
		}
	}
}

func (d *decoder) checkWith(call *stepUses) {
	given := call.with
	for _, in := range call.action.inputs {
		if _, ok := given[in.name]; !ok && in.required && in.value == nil {
			d.errAt(call.at, "%s requires the input %q", call.action.source.label(), in.name)
		}
	}
	for name := range given {
		if !slices.ContainsFunc(call.action.inputs, func(in actionInput) bool { return in.name == name }) {
			d.errAt(call.withAt, "%s has no input %q", call.action.source.label(), name)
		}
	}
}

func (d *decoder) action(root *yaml.Node) *action {
	root = deref(root)
	a := &action{}
	var runs *yaml.Node
	var outputsAt *yaml.Node
	ignore := func(_, _ *yaml.Node) {}
	seen := d.mapping(root, "action", map[string]func(k, v *yaml.Node){
		"name":        func(_, v *yaml.Node) { a.name = d.literal(v, "name") },
		"description": func(_, v *yaml.Node) { d.str(v, "description") },
		"author":      ignore,
		"branding":    ignore,
		"inputs":      func(_, v *yaml.Node) { a.inputs = d.actionInputs(v) },
		"outputs":     func(_, v *yaml.Node) { outputsAt = v },
		"runs":        func(_, v *yaml.Node) { runs = v },
	})
	if seen["runs"] == nil {
		if root.Kind == yaml.MappingNode {
			d.errAt(root, `"runs" is required`)
		}
		return a
	}
	using := ""
	rejected := false
	runs = deref(runs)
	// Before the other keys, so that a Node action gets one message and not one for each key it brings.
	for i := 0; runs.Kind == yaml.MappingNode && i+1 < len(runs.Content); i += 2 {
		if runs.Content[i].Value == "using" {
			using = d.str(runs.Content[i+1], "using")
			if rejected = using != "composite"; rejected {
				d.errAt(runs.Content[i+1], "this action runs with %q, and only composite actions are supported", using)
			}
		}
	}
	if rejected {
		return a
	}
	var steps *yaml.Node
	keys := d.mapping(runs, "runs", map[string]func(k, v *yaml.Node){
		"using": ignore,
		"steps": func(_, v *yaml.Node) { steps = v; a.steps = d.steps(v) },
	})
	if runs.Kind == yaml.MappingNode {
		if keys["using"] == nil {
			d.errAt(runs, `runs requires "using: composite"`)
		}
		if steps == nil || len(a.steps) == 0 && len(d.errs) == 0 {
			d.errAt(runs, "steps must not be empty")
		}
	}
	if outputsAt != nil {
		d.afterSteps(func() { a.outputs = d.actionOutputs(outputsAt) })
	}
	d.stepRefs(d.refs, a.steps)
	a.readsServerURL = hasRef(d.refs, "github", "server_url") || callsReadServerURL(a.steps)
	return a
}

func (d *decoder) actionInputs(n *yaml.Node) []actionInput {
	n = deref(n)
	if isNull(n) {
		return nil
	}
	if n.Kind != yaml.MappingNode {
		d.errAt(n, "inputs must be a mapping")
		return nil
	}
	if count := len(n.Content) / 2; count > maxActionInputs {
		d.errAt(n, "%d inputs is over the limit of %d", count, maxActionInputs)
		return nil
	}
	var out []actionInput
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], deref(n.Content[i+1])
		in := actionInput{name: k.Value}
		switch {
		case !inputName.MatchString(k.Value):
			d.errAt(k, "input name %q must start with a letter or _ and hold only letters, digits, - and _", k.Value)
		case slices.ContainsFunc(out, func(in actionInput) bool { return in.name == k.Value }):
			d.errAt(k, "duplicate input %q", k.Value)
		}
		if !isNull(v) {
			d.mapping(v, "input "+strconv.Quote(k.Value), map[string]func(k, v *yaml.Node){
				"description": func(_, v *yaml.Node) { d.str(v, "description") },
				"required":    func(_, v *yaml.Node) { in.required = d.boolean(v, "required") },
				"default": func(_, v *yaml.Node) {
					first := len(d.refs)
					s := d.str(v, "default")
					d.refuseRefs(first, func(path []string) bool {
						return path[0] != "github" && !readsSecret(path) && path[0] != "matrix" && path[0] != "needs"
					}, "an input's default can't use %s")
					in.value = &s
				},
			})
		}
		out = append(out, in)
	}
	return out
}

func (d *decoder) actionOutputs(n *yaml.Node) map[string]string {
	out := map[string]string{}
	n = deref(n)
	if isNull(n) {
		return out
	}
	if n.Kind != yaml.MappingNode {
		d.errAt(n, "outputs must be a mapping")
		return out
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], deref(n.Content[i+1])
		if _, dup := out[k.Value]; dup {
			d.errAt(k, "duplicate output %q", k.Value)
			continue
		}
		if !ValidOutputName(k.Value) {
			d.errAt(k, "output name %q must be letters, digits, - and _, and start with a letter or _", k.Value)
		}
		out[k.Value] = ""
		seen := d.mapping(v, "output "+strconv.Quote(k.Value), map[string]func(k, v *yaml.Node){
			"description": func(_, v *yaml.Node) { d.str(v, "description") },
			"value":       func(_, v *yaml.Node) { out[k.Value] = d.str(v, "output") },
		})
		if v.Kind == yaml.MappingNode && seen["value"] == nil {
			d.errAt(k, `output %q requires "value"`, k.Value)
		}
	}
	return out
}

func callsReadServerURL(steps []Step) bool {
	return slices.ContainsFunc(steps, func(s Step) bool {
		return s.call != nil && s.call.action != nil && s.call.action.readsServerURL
	})
}

// flatten replaces the Steps that call an action with the action's own.
func (d *decoder) flatten(j *Job) {
	var out []Step
	var walk func(steps []Step, parent int)
	walk = func(steps []Step, parent int) {
		for _, s := range steps {
			if s.call == nil {
				s.Frame = parent
				out = append(out, s)
				continue
			}
			a := s.call.action
			f := Frame{Parent: parent, ID: s.ID, Name: cmp.Or(s.Name, a.name), If: s.If, Env: s.Env, TimeoutMinutes: s.TimeoutMinutes,
				With: s.call.with, Defaults: map[string]string{}, Outputs: a.outputs, Origin: a.source.Origin, Path: path.Dir(a.source.File)}
			for _, in := range a.inputs {
				if _, given := f.With[in.name]; !given {
					f.Defaults[in.name] = ""
					if in.value != nil {
						f.Defaults[in.name] = *in.value
					}
				}
			}
			j.Frames = append(j.Frames, f)
			walk(a.steps, len(j.Frames)-1)
		}
	}
	walk(j.Steps, -1)
	j.Steps = out
}

// An environment's branch rule checks the ref of the Run, not where the code it calls came from.
func (d *decoder) fixedToCommits(steps []Step) {
	if !d.chain.pinned {
		d.errAt(d.environmentAt, "a job with an environment needs a full commit SHA in uses %q, which leads to it", d.chain.unpinnedBy)
	}
	var walk func(steps []Step, top *yaml.Node)
	walk = func(steps []Step, top *yaml.Node) {
		for _, s := range steps {
			if s.call == nil {
				continue
			}
			at := top
			if at == nil {
				at = s.call.at
			}
			if !s.call.uses.Pinned() {
				d.errAt(at, "a job with an environment needs a full commit SHA in uses %q", s.call.uses.Written)
			}
			if s.call.action != nil {
				walk(s.call.action.steps, at)
			}
		}
	}
	walk(steps, nil)
}
