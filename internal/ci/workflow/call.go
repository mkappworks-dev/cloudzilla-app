package workflow

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
)

// CallSeparator joins the name of a calling Job and a called one, in names, keys and statuses.
const CallSeparator = " / "

type CallTrigger struct {
	Inputs  []Input
	Secrets []CallSecret
	Outputs map[string]string
}

type CallSecret struct {
	Name     string
	Required bool
}

// Call is what the server works out when it releases a calling Job.
type Call struct {
	With   map[string]string `json:"with,omitempty"`
	Inputs []Input           `json:"inputs,omitempty"`
}

type jobUses struct {
	at        *yaml.Node
	uses      Uses
	with      map[string]string
	withAt    *yaml.Node
	secrets   map[string]string
	secretsAt *yaml.Node
	inherit   bool
}

var secretOnly = regexp.MustCompile(`^\$\{\{\s*secrets\.([A-Za-z_][A-Za-z0-9_-]*)\s*\}\}$`)

func (d *decoder) callTrigger(v *yaml.Node) *CallTrigger {
	t := &CallTrigger{}
	if v == nil || isNull(v) {
		return t
	}
	d.mapping(v, "workflow_call", map[string]func(k, v *yaml.Node){
		"inputs": func(_, v *yaml.Node) {
			t.Inputs = d.dispatchInputs(v)
			for _, in := range t.Inputs {
				if in.Type == InputChoice || in.Type == InputEnvironment {
					d.errAt(v, "input %q: workflow_call takes the types string, boolean and number", in.Name)
				}
			}
		},
		"secrets": func(_, v *yaml.Node) { t.Secrets = d.callSecrets(v) },
		"outputs": func(_, v *yaml.Node) {
			first := len(d.refs)
			d.inCallOutputs = true
			t.Outputs = d.actionOutputs(v)
			d.inCallOutputs = false
			d.refuseRefs(first, func(path []string) bool {
				return path[0] != "jobs" && path[0] != "inputs" && path[0] != "github" || readsSecret(path)
			}, "an output of workflow_call can't use %s")
			d.callOutputs = append(d.callOutputs, d.refs[first:]...)
			d.refs = d.refs[:first]
		},
	})
	return t
}

func (d *decoder) callSecrets(n *yaml.Node) []CallSecret {
	n = deref(n)
	if isNull(n) {
		return nil
	}
	if n.Kind != yaml.MappingNode {
		d.errAt(n, "secrets must be a mapping")
		return nil
	}
	if count := len(n.Content) / 2; count > maxActionInputs {
		d.errAt(n, "%d secrets is over the limit of %d", count, maxActionInputs)
		return nil
	}
	var out []CallSecret
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], deref(n.Content[i+1])
		s := CallSecret{Name: k.Value}
		switch {
		case !inputName.MatchString(k.Value):
			d.errAt(k, "secret name %q must start with a letter or _ and hold only letters, digits, - and _", k.Value)
		case slices.ContainsFunc(out, func(o CallSecret) bool { return o.Name == k.Value }):
			d.errAt(k, "duplicate secret %q", k.Value)
		}
		if !isNull(v) {
			d.mapping(v, "secret "+strconv.Quote(k.Value), map[string]func(k, v *yaml.Node){
				"description": func(_, v *yaml.Node) { d.str(v, "description") },
				"required":    func(_, v *yaml.Node) { s.Required = d.boolean(v, "required") },
			})
		}
		out = append(out, s)
	}
	return out
}

func (d *decoder) callOutputRefs(byID map[string]*rawJob) {
	for _, r := range d.callOutputs {
		if r.path[0] != "jobs" {
			continue
		}
		expr := strings.Join(r.path, ".")
		if job := byID[r.path[1]]; job == nil {
			d.errAt(r.at, "%s: there is no job %q", expr, r.path[1])
		} else if _, ok := job.job.Outputs[r.path[3]]; !ok {
			d.errAt(r.at, "%s: job %q has no output %q", expr, r.path[1], r.path[3])
		}
	}
}

func callsWorkflow(n *yaml.Node) bool {
	for i := 0; n.Kind == yaml.MappingNode && i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == "uses" {
			return true
		}
	}
	return false
}

func (d *decoder) callingJob(r *rawJob, n *yaml.Node) *rawJob {
	j := &r.job
	call := &jobUses{}
	r.call = call
	before := len(d.errs)
	known := map[string]func(k, v *yaml.Node){
		"name":        func(_, v *yaml.Node) { d.asWritten("name", func() { j.Name = d.str(v, "name") }) },
		"needs":       func(_, v *yaml.Node) { r.needsAt = v; r.needs = d.strList(v, "needs") },
		"if":          func(_, v *yaml.Node) { j.If = d.cond(v) },
		"strategy":    func(_, v *yaml.Node) { r.matrix = d.strategy(v, j) },
		"permissions": func(_, v *yaml.Node) { j.Permissions = d.permissions(v); d.withinCeiling(v, j.Permissions) },
		"uses": func(_, v *yaml.Node) {
			call.at = v
			if u := d.usesValue(v, true); u != nil {
				call.uses = *u
			}
		},
		"with": func(k, v *yaml.Node) {
			first := len(d.refs)
			call.with, call.withAt = d.stringMap(v, "with"), k
			d.refuseRefs(first, func(path []string) bool {
				return readsSecret(path) || path[0] == "env"
			}, "the with of a called workflow can't use %s")
		},
		"secrets": func(k, v *yaml.Node) { call.secretsAt = k; d.passedSecrets(call, v) },
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if k := n.Content[i]; known[k.Value] == nil {
			known[k.Value] = func(k, _ *yaml.Node) { d.errAt(k, "a job with uses takes no %q", k.Value) }
		}
	}
	d.mapping(n, "job "+strconv.Quote(r.id), known)
	d.stepRefs(d.refs, nil)
	r.refs, j.Needs = d.refs, r.needs
	if len(d.errs) > before || len(d.errs) == maxErrors {
		return r
	}
	d.loadWorkflow(r)
	return r
}

func (d *decoder) passedSecrets(call *jobUses, n *yaml.Node) {
	if n = deref(n); n.Kind == yaml.ScalarNode && n.Value == "inherit" {
		call.inherit = true
		return
	}
	call.secrets = map[string]string{}
	if isNull(n) {
		return
	}
	if n.Kind != yaml.MappingNode {
		d.errAt(n, "secrets must be inherit or a mapping")
		return
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], deref(n.Content[i+1])
		m := secretOnly.FindStringSubmatch(strings.TrimSpace(v.Value))
		if _, dup := call.secrets[k.Value]; dup {
			d.errAt(k, "duplicate key %q", k.Value)
			continue
		}
		if v.Kind != yaml.ScalarNode || m == nil {
			d.errAt(v, "secret %q must be exactly ${{ secrets.NAME }}", k.Value)
			continue
		}
		d.readableSecret(v, m[1])
		call.secrets[k.Value] = m[1]
	}
}

// readableSecret refuses a name that the caller did not hand over: it would read as empty, and hide a mistake.
func (d *decoder) readableSecret(at *yaml.Node, name string) {
	if !d.chain.called || d.chain.secrets == nil || name == TokenSecret {
		return
	}
	if _, ok := d.chain.secrets[name]; ok || slices.ContainsFunc(d.declaredSecrets, func(s CallSecret) bool { return s.Name == name }) {
		return
	}
	d.errAt(at, "secrets.%s is neither declared under workflow_call nor inherited", name)
}

func (d *decoder) readableSecrets(refs []ref) {
	for _, r := range refs {
		if r.path[0] == "secrets" {
			d.readableSecret(r.at, r.path[1])
		}
	}
}

func (d *decoder) withinCeiling(at *yaml.Node, asked jobgrant.Permissions) {
	if !d.chain.called || asked == nil {
		return
	}
	want, get := jobgrant.Effective(asked), jobgrant.Effective(asked, d.chain.ceiling)
	for _, name := range jobgrant.Names {
		if want[name] != get[name] {
			d.errAt(deref(at), "permission %s: %s is more than the calling job has (%s)", name, want[name], d.chain.ceiling)
			return
		}
	}
}

func (d *decoder) loadWorkflow(r *rawJob) {
	x, call := d.expansion, r.call
	if x.workflows++; x.workflows > d.lim.MaxJobs*maxWorkflowDepth {
		if !x.full {
			x.full = true
			d.errAt(call.at, "job limit exceeded: the called workflows have more than %d jobs, the limit per run", d.lim.MaxJobs)
		}
		return
	}
	src, err := x.resolve(call.uses, true)
	if err != nil {
		d.lookupError(call.at, err)
		return
	}
	next, err := d.chain.into(src, call.uses, false)
	if err != nil {
		d.errAt(call.at, "%v", err)
		return
	}
	asked := r.job.Permissions
	if asked == nil {
		asked = d.permissionsBelow
	}
	next.called = true
	next.grant = asked
	next.ceiling = jobgrant.Effective(asked)
	if d.chain.called {
		next.ceiling = jobgrant.Effective(asked, d.chain.ceiling)
		if asked == nil {
			next.grant, next.ceiling = d.chain.grant, d.chain.ceiling
		}
	}
	next.workflows = slices.Clone(d.chain.workflows)
	if !src.Origin.Own() && !slices.Contains(next.workflows, src.Origin) {
		next.workflows = append(next.workflows, src.Origin)
	}
	next.foreign = d.chain.foreign
	if name := src.Origin.Name(); !src.SameOwner && !slices.Contains(next.foreign, name) {
		next.foreign = append(slices.Clone(next.foreign), name)
	}
	if call.inherit {
		if !next.sameOwner {
			d.errAt(call.secretsAt, "secrets: inherit works only for a workflow of the same owner: pass each secret by name")
			return
		}
		next.secrets = d.chain.secrets
	} else {
		next.secrets = d.passOn(call.secrets)
	}

	in := &decoder{file: src.label(), lim: d.lim, stepsRun: noSteps, expansion: x, chain: next}
	doc, errs := in.document(src.Content, "workflow")
	if len(errs) > 0 {
		d.adopt(errs)
		return
	}
	w := in.workflow(doc)
	if len(in.errs) == 0 && w.On.Call == nil {
		d.errAt(call.at, "%s has no workflow_call trigger", src.label())
		return
	}
	if len(in.errs) > 0 || x.full {
		d.adopt(in.errs)
		return
	}
	d.checkCall(call, w, src.label())
	r.called = w
	r.job.Outputs = w.On.Call.Outputs
	r.job.Call = &Call{With: call.with, Inputs: w.On.Call.Inputs}
}

func (d *decoder) lookupError(at *yaml.Node, err error) {
	n := len(d.errs)
	d.errAt(at, "%v", err)
	if len(d.errs) > n {
		d.errs[n].Pending = isPending(err)
	}
}

// passOn translates the names of this file to those of the repository's secrets. An empty one is the Workflow token.
func (d *decoder) passOn(given map[string]string) map[string]string {
	out := map[string]string{}
	for name, from := range given {
		if d.chain.secrets == nil {
			out[name] = from
		} else if stored, ok := d.chain.secrets[from]; ok {
			out[name] = stored
		} else if from == TokenSecret {
			out[name] = ""
		}
	}
	return out
}

func (d *decoder) checkCall(call *jobUses, w *Workflow, label string) {
	if w.Concurrency != nil {
		d.errAt(call.at, "%s sets concurrency, which a called workflow can't", label)
	}
	for _, in := range w.On.Call.Inputs {
		given, ok := call.with[in.Name]
		switch {
		case !ok && in.Required && in.Default == nil:
			d.errAt(call.at, "%s requires the input %q", label, in.Name)
		case ok && !strings.Contains(given, "${{"):
			if _, errs := ResolveInputs([]Input{in}, map[string]string{in.Name: given}); len(errs) > 0 {
				d.errAt(call.withAt, "%s: %s", label, errs[0].Message)
			}
		}
	}
	for name := range call.with {
		if !slices.ContainsFunc(w.On.Call.Inputs, func(in Input) bool { return in.Name == name }) {
			d.errAt(call.withAt, "%s has no input %q", label, name)
		}
	}
	for name := range call.secrets {
		if !slices.ContainsFunc(w.On.Call.Secrets, func(s CallSecret) bool { return s.Name == name }) {
			d.errAt(call.secretsAt, "%s has no secret %q", label, name)
		}
	}
	for _, s := range w.On.Call.Secrets {
		_, given := call.secrets[s.Name]
		if call.inherit {
			_, given = d.chain.secrets[s.Name]
			// Which secrets the repository has is not known here.
			given = given || d.chain.secrets == nil
		}
		if s.Required && !given {
			d.errAt(call.at, "%s requires the secret %q", label, s.Name)
		}
	}
}

// under places a called Job below one concrete calling Job.
func (j Job) under(caller *Job) *Job {
	if j.Parent == "" {
		j.Parent = caller.Name
	} else {
		j.Parent = caller.Name + CallSeparator + j.Parent
	}
	j.ID, j.Name, j.Check = caller.Name+CallSeparator+j.ID, caller.Name+CallSeparator+j.Name, caller.Check+CallSeparator+j.Check
	needs := make([]string, len(j.Needs))
	for i, n := range j.Needs {
		needs[i] = caller.Name + CallSeparator + n
	}
	j.Needs = needs
	return &j
}

// checkOf names a Job's status by its key, which a new display name leaves alone.
func checkOf(j *Job) string {
	if len(j.Matrix) == 0 {
		return j.ID
	}
	if i := strings.LastIndex(j.Name, " ("); i >= 0 {
		return j.ID + j.Name[i:]
	}
	return j.Name
}

func (d *decoder) calledEnvironment() {
	if d.chain.called && !d.chain.sameOwner {
		d.errAt(deref(d.environmentAt), "a job can't use an environment here: %s belongs to another owner", d.chain.foreign[0])
	}
}

func jobLimit(n, limit int) string {
	return fmt.Sprintf("job limit exceeded: %d jobs, the limit is %d per run", n, limit)
}
