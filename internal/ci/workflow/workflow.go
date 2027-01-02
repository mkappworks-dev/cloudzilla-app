package workflow

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/glob"
	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
)

type Limits struct {
	MaxJobs       int
	MaxSteps      int
	MaxJobMinutes int
}

var DefaultLimits = Limits{MaxJobs: 50, MaxSteps: 200, MaxJobMinutes: 360}

const defaultTimeoutMinutes = 60

const (
	maxListBytes     = 64 << 10
	maxPathBytes     = 4 << 10
	maxExpandedBytes = 4 << 20
	maxYAMLDepth     = 100
	// Messages quote the file, so without these one long name in many errors outgrows it by far.
	maxErrors     = 100
	maxErrorBytes = 1000
)

type Error struct {
	File    string
	Line    int
	Column  int
	Message string
	// The file a uses: names has to be fetched first.
	Pending bool
}

func (e Error) Error() string {
	return fmt.Sprintf("%s:%d:%d: %s", e.File, e.Line, e.Column, e.Message)
}

type Workflow struct {
	Name        string
	On          Triggers
	Env         map[string]string
	Concurrency *Concurrency
	Permissions jobgrant.Permissions
	// Jobs are concrete: a matrix job appears once per combination, in declaration order.
	Jobs []*Job
}

type Triggers struct {
	Push        *PushTrigger
	PullRequest *PullRequestTrigger
	MergeGroup  bool
	Dispatch    bool
	Call        *CallTrigger
	// In declaration order, which is the order the Run workflow form shows.
	DispatchInputs []Input
	// Cron strings that ParseCron accepts.
	Schedule []string
}

type PushTrigger struct {
	Branches, Tags []string
	PathFilter
}

type PullRequestTrigger struct {
	Types []string
	PathFilter
}

// The parser refuses an event that sets both.
type PathFilter struct{ Paths, PathsIgnore []string }

type Concurrency struct {
	Group            string
	CancelInProgress bool
}

type Job struct {
	// ID is the key under jobs; Name is the display name, with matrix values appended.
	ID                                                              string
	Name                                                            string
	RunsOn                                                          []string
	Needs                                                           []string
	If                                                              *Expr
	Env                                                             map[string]string
	Container                                                       string
	TimeoutMinutes                                                  int
	FailFast                                                        bool
	Matrix                                                          map[string]string
	Steps                                                           []Step
	Artifacts                                                       []Artifact
	Services                                                        []runnerapi.ServiceSpec
	Caches                                                          []runnerapi.CacheSpec
	Permissions                                                     jobgrant.Permissions
	ReadsToken, ReadsTokenSecret, ReadsServerURL, ReadsNeedsOutputs bool
	Outputs                                                         map[string]string
	// Both unresolved: the name is for the server, the URL for the runner once the Steps have run.
	Environment, EnvironmentURL string
	// The calls of actions. A Step names its innermost one.
	Frames []Frame
	// The name of the status, without its ci/.
	Check string
	// Set on a calling Job, which has no Steps of its own.
	Call *Call
	// The Name of the calling Job, for a called one. Its ID, Name and Needs start with it.
	Parent string
	// For a called Job, names to those of the repository's secrets. Nil is all of them, and an empty one is the Workflow
	// token.
	Secrets map[string]string
	// Empty when the Job shares the caches of the Run's repository.
	CacheNamespace string
	// The repositories of the Workflows it was reached through.
	Workflows []Origin
}

type Step struct {
	ID               string
	Name             string
	Run              string
	Env              map[string]string
	If               *Expr
	TimeoutMinutes   int
	WorkingDirectory string
	Shell            string
	// An index into the Job's Frames, or -1.
	Frame int
	call  *stepUses
}

type Artifact struct{ Name, Path string }

var rejectedKeys = map[string]bool{
	"uses": true, "volumes": true,
	"pull_request_target": true,
}

var yamlLine = regexp.MustCompile(`line (\d+)`)

func Parse(file string, data []byte) (*Workflow, []Error) {
	return ParseWithLimits(file, data, DefaultLimits)
}

// ParseWithLimits refuses uses, which only ParseWithUses can look up.
func ParseWithLimits(file string, data []byte, lim Limits) (*Workflow, []Error) {
	return parse(&decoder{file: file, lim: lim, stepsRun: noSteps}, data)
}

// ParseWithUses returns the Workflow beside its errors when all of them are Pending: its triggers hold, its Jobs do not.
func ParseWithUses(file string, data []byte, lim Limits, r Resolver) (*Workflow, []Error) {
	x := &expansion{resolver: r, files: map[string]resolved{}, docs: map[string]*yaml.Node{}}
	c := chain{ids: []string{(&Source{File: file}).id()}, labels: []string{file}, pinned: true, sameOwner: true}
	return parse(&decoder{file: file, lim: lim, stepsRun: noSteps, expansion: x, chain: c}, data)
}

func parse(d *decoder, data []byte) (*Workflow, []Error) {
	doc, errs := d.document(data, "workflow")
	if len(errs) > 0 {
		return nil, errs
	}
	w := d.workflow(doc)
	if len(d.errs) > 0 {
		sort.SliceStable(d.errs, func(i, j int) bool {
			if d.errs[i].Line != d.errs[j].Line {
				return d.errs[i].Line < d.errs[j].Line
			}
			return d.errs[i].Column < d.errs[j].Column
		})
		if slices.ContainsFunc(d.errs, func(e Error) bool { return !e.Pending }) {
			return nil, d.errs
		}
		return w, d.errs
	}
	return w, nil
}

func (d *decoder) document(data []byte, what string) (*yaml.Node, []Error) {
	if d.expansion == nil {
		return d.readDocument(data, what)
	}
	// One file can be called hundreds of times.
	if doc := d.expansion.docs[string(data)]; doc != nil {
		return doc, nil
	}
	doc, errs := d.readDocument(data, what)
	if len(errs) == 0 {
		d.expansion.docs[string(data)] = doc
	}
	return doc, errs
}

func (d *decoder) readDocument(data []byte, what string) (*yaml.Node, []Error) {
	file := d.file
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		line := 1
		if m := yamlLine.FindStringSubmatch(err.Error()); m != nil {
			line, _ = strconv.Atoi(m[1])
		}
		return nil, []Error{{File: file, Line: line, Column: 1, Message: "invalid YAML: " + strings.TrimPrefix(err.Error(), "yaml: ")}}
	}
	if len(doc.Content) == 0 {
		return nil, []Error{{File: file, Line: 1, Column: 1, Message: what + " is empty"}}
	}
	if budget := maxExpandedBytes; !fitsExpanded(&doc, &budget, maxYAMLDepth) {
		return nil, []Error{{File: file, Line: 1, Column: 1, Message: fmt.Sprintf("%s is over %d MiB with its YAML aliases expanded, or nested too deeply", what, maxExpandedBytes>>20)}}
	}
	return doc.Content[0], nil
}

// The size of the file does not bound the work of decoding it: aliases can repeat one long string many thousands of
// times, or refer to a node that contains them. budget is what is left of the size.
func fitsExpanded(n *yaml.Node, budget *int, depth int) bool {
	*budget -= len(n.Value) + 1
	if *budget < 0 || depth == 0 {
		return false
	}
	if n.Kind == yaml.AliasNode {
		return fitsExpanded(n.Alias, budget, depth-1)
	}
	for _, c := range n.Content {
		if !fitsExpanded(c, budget, depth-1) {
			return false
		}
	}
	return true
}

type decoder struct {
	file     string
	lim      Limits
	errs     []Error
	refs     []ref
	stepsRun int
	canHash  bool
	inAction bool
	// Nil when uses can't be looked up.
	expansion     *expansion
	chain         chain
	environmentAt *yaml.Node
	inCallOutputs bool
	callOutputs   []ref
	// The Workflow's own permissions, for its Jobs that name none.
	permissionsBelow jobgrant.Permissions
	declaredSecrets  []CallSecret
}

const (
	noSteps  = -1
	allSteps = math.MaxInt
)

type ref struct {
	at       *yaml.Node
	path     []string
	stepsRun int
}

func (d *decoder) note(n *yaml.Node, e *Expr) {
	if e.hashesFiles && !d.canHash {
		d.errAt(n, "hashFiles() can only be used in a cache's key and restore-keys")
	} else if e.hashesFiles {
		d.hashPatterns(n, e)
	}
	walkRefs(e.root, func(path []string) {
		d.checkScope(n, path)
		d.refs = append(d.refs, ref{n, path, d.stepsRun})
	})
}

func (d *decoder) checkScope(n *yaml.Node, path []string) {
	switch {
	case path[0] == "jobs" && !d.inCallOutputs:
		d.errAt(n, "%s can only be used in the outputs of workflow_call", strings.Join(path, "."))
	case !d.inAction && path[0] == "github" && path[1] == "action_path":
		d.errAt(n, "github.action_path can only be used in an action")
	case d.inAction && (readsSecret(path) || path[0] == "matrix" || path[0] == "needs"):
		d.errAt(n, "an action can't read %s: take it as an input", strings.Join(path, "."))
	}
}

func (d *decoder) refuseRefs(first int, match func(path []string) bool, format string) {
	for _, r := range d.refs[first:] {
		if match(r.path) {
			d.errAt(r.at, format, strings.Join(r.path, "."))
		}
	}
}

func readsSecret(path []string) bool {
	return path[0] == "secrets" || path[0] == "github" && path[1] == "token"
}

func (d *decoder) asWritten(what string, decode func()) {
	first := len(d.refs)
	decode()
	d.refuseRefs(first, readsOutput, what+" can't use %s")
	d.refs = append(d.refs[:first], slices.DeleteFunc(d.refs[first:], func(r ref) bool { return readsOutput(r.path) })...)
}

func hasRef(refs []ref, path ...string) bool {
	return slices.ContainsFunc(refs, func(r ref) bool { return slices.Equal(r.path, path) })
}

func (d *decoder) errAt(n *yaml.Node, format string, a ...any) {
	if len(d.errs) == maxErrors {
		return
	}
	msg := fmt.Sprintf(format, a...)
	if len(msg) > maxErrorBytes {
		msg = strings.ToValidUTF8(msg[:maxErrorBytes], "") + "…"
	}
	d.errs = append(d.errs, Error{File: d.file, Line: n.Line, Column: n.Column, Message: msg})
}

func deref(n *yaml.Node) *yaml.Node {
	for n != nil && n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	return n
}

func isNull(n *yaml.Node) bool { return n.Kind == yaml.ScalarNode && n.Tag == "!!null" }

func (d *decoder) mapping(n *yaml.Node, what string, fields map[string]func(k, v *yaml.Node)) map[string]*yaml.Node {
	seen := map[string]*yaml.Node{}
	n = deref(n)
	if n.Kind != yaml.MappingNode {
		d.errAt(n, "%s must be a mapping", what)
		return seen
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], deref(n.Content[i+1])
		if _, dup := seen[k.Value]; dup {
			d.errAt(k, "duplicate key %q", k.Value)
			continue
		}
		seen[k.Value] = k
		if f, ok := fields[k.Value]; ok {
			f(k, v)
		} else {
			d.unknownKey(k, k.Value)
		}
	}
	return seen
}

func (d *decoder) unknownKey(at *yaml.Node, key string) {
	if rejectedKeys[key] {
		d.errAt(at, "key %q is not supported", key)
		return
	}
	d.errAt(at, "unknown key %q", key)
}

func (d *decoder) str(n *yaml.Node, what string) string {
	n = deref(n)
	if n.Kind != yaml.ScalarNode {
		d.errAt(n, "%s must be a string", what)
		return ""
	}
	if isNull(n) {
		return ""
	}
	d.template(n, what, n.Value)
	return n.Value
}

func (d *decoder) template(n *yaml.Node, what, s string) {
	segs, err := splitTemplate(s)
	if err != nil {
		d.errAt(n, "%s: %v", what, err)
	}
	for _, sg := range segs {
		if sg.expr != nil {
			d.note(n, sg.expr)
		}
	}
}

func (d *decoder) strList(n *yaml.Node, what string) []string {
	n = deref(n)
	if n.Kind == yaml.ScalarNode {
		return []string{d.str(n, what)}
	}
	if n.Kind != yaml.SequenceNode {
		d.errAt(n, "%s must be a string or a list of strings", what)
		return nil
	}
	var out []string
	for _, c := range n.Content {
		out = append(out, d.str(c, what))
	}
	return out
}

// For lists whose items are compiled or repeated in messages.
func (d *decoder) shortList(n *yaml.Node, what string) []string {
	out := d.strList(n, what)
	if totalLen(out)+len(out) > maxListBytes {
		d.errAt(n, "%s is over the limit of %d KiB", what, maxListBytes>>10)
		// Not empty, which the callers would report as a second error.
		return out[:1]
	}
	return out
}

func (d *decoder) envMap(n *yaml.Node) map[string]string {
	out := map[string]string{}
	n = deref(n)
	if isNull(n) {
		return out
	}
	if n.Kind != yaml.MappingNode {
		d.errAt(n, "env must be a mapping")
		return out
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		out[n.Content[i].Value] = d.str(n.Content[i+1], "env value")
	}
	return out
}

func (d *decoder) cond(n *yaml.Node) *Expr {
	n = deref(n)
	if n.Kind != yaml.ScalarNode {
		d.errAt(n, "if must be an expression")
		return nil
	}
	e, err := ParseExpr(n.Value)
	if err != nil {
		d.errAt(n, "if: %v", err)
		return nil
	}
	d.note(n, e)
	return e
}

func (d *decoder) minutes(n *yaml.Node) int {
	n = deref(n)
	v, err := strconv.Atoi(n.Value)
	if n.Kind != yaml.ScalarNode || n.Tag != "!!int" || err != nil || v <= 0 {
		d.errAt(n, "timeout-minutes must be a positive integer")
		return 0
	}
	if d.lim.MaxJobMinutes > 0 && v > d.lim.MaxJobMinutes {
		d.errAt(n, "timeout-minutes %d is over the limit of %d", v, d.lim.MaxJobMinutes)
	}
	return v
}

func (d *decoder) boolean(n *yaml.Node, what string) bool {
	n = deref(n)
	v, err := strconv.ParseBool(n.Value)
	if n.Kind != yaml.ScalarNode || n.Tag != "!!bool" || err != nil {
		d.errAt(n, "%s must be true or false", what)
	}
	return v
}

func (d *decoder) workflow(root *yaml.Node) *Workflow {
	root = deref(root)
	w := &Workflow{Env: map[string]string{}}
	var jobsNode *yaml.Node
	var def runDefaults
	seen := d.mapping(root, "workflow", map[string]func(k, v *yaml.Node){
		"name":        func(_, v *yaml.Node) { w.Name = d.str(v, "name") },
		"on":          func(_, v *yaml.Node) { w.On = d.triggers(v) },
		"env":         func(_, v *yaml.Node) { w.Env = d.envMap(v) },
		"concurrency": func(_, v *yaml.Node) { w.Concurrency = d.concurrency(v) },
		"defaults":    func(_, v *yaml.Node) { def = d.defaults(v) },
		"permissions": func(_, v *yaml.Node) { w.Permissions = d.permissions(v); d.withinCeiling(v, w.Permissions) },
		"jobs":        func(_, v *yaml.Node) { jobsNode = v },
	})
	if root.Kind != yaml.MappingNode {
		return nil
	}
	if seen["on"] == nil {
		d.errAt(root, `"on" is required`)
	}
	if seen["jobs"] == nil {
		d.errAt(root, `"jobs" is required`)
	} else {
		inherited := d.refs
		d.workflowRefs(inherited)
		d.permissionsBelow = w.Permissions
		if w.On.Call != nil {
			d.declaredSecrets = w.On.Call.Secrets
		}
		w.Jobs = d.jobs(jobsNode, def)
		if slices.ContainsFunc(w.Jobs, func(j *Job) bool { return j.Call == nil && j.Environment == "" }) {
			d.readableSecrets(inherited)
		}
		for _, j := range w.Jobs {
			// A called Job got these from its own file.
			if j.Parent != "" {
				continue
			}
			j.ReadsToken = j.ReadsToken || hasRef(inherited, "github", "token")
			j.ReadsTokenSecret = j.ReadsTokenSecret || hasRef(inherited, "secrets", TokenSecret)
			j.ReadsServerURL = j.ReadsServerURL || hasRef(inherited, "github", "server_url")
			if j.Permissions == nil {
				j.Permissions = w.Permissions
			}
			if d.chain.called {
				if j.Permissions == nil {
					j.Permissions = d.chain.grant
				}
				env := maps.Clone(w.Env)
				maps.Copy(env, j.Env)
				j.Env, j.Secrets, j.CacheNamespace, j.Workflows = env, d.chain.secrets, strings.Join(d.chain.foreign, " > "), d.chain.workflows
			}
		}
	}
	if w.Name == "" {
		w.Name = path.Base(d.file)
	}
	return w
}

func (d *decoder) concurrency(n *yaml.Node) *Concurrency {
	n = deref(n)
	if n.Kind == yaml.ScalarNode {
		return &Concurrency{Group: d.str(n, "concurrency group")}
	}
	c := &Concurrency{}
	seen := d.mapping(n, "concurrency", map[string]func(k, v *yaml.Node){
		"group":              func(_, v *yaml.Node) { c.Group = d.str(v, "concurrency group") },
		"cancel-in-progress": func(_, v *yaml.Node) { c.CancelInProgress = d.boolean(v, "cancel-in-progress") },
	})
	if seen["group"] == nil && n.Kind == yaml.MappingNode {
		d.errAt(n, `concurrency requires "group"`)
	}
	return c
}

func (d *decoder) triggers(n *yaml.Node) Triggers {
	var t Triggers
	n = deref(n)
	seen := map[string]bool{}
	add := func(at *yaml.Node, name string, v *yaml.Node) {
		if seen[name] {
			d.errAt(at, "duplicate key %q", name)
			return
		}
		seen[name] = true
		switch name {
		case "push":
			t.Push = d.push(v)
		case "pull_request":
			t.PullRequest = d.pullRequest(v)
		case "merge_group":
			t.MergeGroup = true
			d.mergeGroup(v)
		case "schedule":
			t.Schedule = d.schedule(at, v)
		case "workflow_call":
			t.Call = d.callTrigger(v)
		case "workflow_dispatch":
			t.Dispatch = true
			if v != nil && !isNull(v) {
				d.mapping(v, "workflow_dispatch", map[string]func(k, v *yaml.Node){
					"inputs": func(_, v *yaml.Node) { t.DispatchInputs = d.dispatchInputs(v) },
				})
			}
		default:
			d.unknownKey(at, name)
		}
	}
	switch n.Kind {
	case yaml.ScalarNode:
		add(n, n.Value, nil)
	case yaml.SequenceNode:
		for _, c := range n.Content {
			if !seen[c.Value] {
				add(c, c.Value, nil)
			}
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			add(n.Content[i], n.Content[i].Value, deref(n.Content[i+1]))
		}
	default:
		d.errAt(n, `"on" must be an event name, a list or a mapping`)
	}
	return t
}

func (d *decoder) push(v *yaml.Node) *PushTrigger {
	p := &PushTrigger{}
	if v == nil || isNull(v) {
		return p
	}
	seen := d.mapping(v, "push", map[string]func(k, v *yaml.Node){
		"branches":     func(_, v *yaml.Node) { p.Branches = d.patterns(v, "branches") },
		"tags":         func(_, v *yaml.Node) { p.Tags = d.patterns(v, "tags") },
		"paths":        func(_, v *yaml.Node) { p.Paths = d.pathPatterns(v, "paths") },
		"paths-ignore": func(_, v *yaml.Node) { p.PathsIgnore = d.pathPatterns(v, "paths-ignore") },
	})
	d.onePathFilter(seen, "push")
	return p
}

// A pattern that cannot match would skip the Workflow, which passes its required checks, so it is an error here.
func (d *decoder) pathPatterns(n *yaml.Node, what string) []string {
	ps := d.patterns(n, what)
	for _, p := range ps {
		d.pathPattern(n, what, p)
	}
	return ps
}

func (d *decoder) pathPattern(n *yaml.Node, what, p string) {
	if problem := glob.PathProblem(strings.TrimPrefix(p, "!")); problem != "" {
		d.errAt(n, "%s: %q %s", what, p, problem)
	}
}

func (d *decoder) onePathFilter(seen map[string]*yaml.Node, event string) {
	if seen["paths"] == nil || seen["paths-ignore"] == nil {
		return
	}
	at := seen["paths"]
	if seen["paths-ignore"].Line > at.Line {
		at = seen["paths-ignore"]
	}
	d.errAt(at, "%s takes paths or paths-ignore, not both (use ! patterns in paths)", event)
}

func (d *decoder) patterns(n *yaml.Node, what string) []string {
	ps := d.shortList(n, what)
	positive := false
	for _, p := range ps {
		positive = positive || !strings.HasPrefix(p, "!")
	}
	if len(ps) > 0 && !positive {
		d.errAt(n, "%s needs at least one pattern that does not start with !", what)
	}
	return ps
}

func (d *decoder) pullRequest(v *yaml.Node) *PullRequestTrigger {
	p := &PullRequestTrigger{Types: []string{"opened", "reopened", "synchronize"}}
	if v == nil || isNull(v) {
		return p
	}
	seen := d.mapping(v, "pull_request", map[string]func(k, v *yaml.Node){
		"types": func(_, v *yaml.Node) {
			p.Types = nil
			for _, ty := range d.strList(v, "types") {
				if ty != "opened" && ty != "reopened" && ty != "synchronize" {
					d.errAt(deref(v), "pull_request type %q is not supported (use opened, reopened or synchronize)", ty)
				}
				p.Types = append(p.Types, ty)
			}
		},
		"paths":        func(_, v *yaml.Node) { p.Paths = d.pathPatterns(v, "paths") },
		"paths-ignore": func(_, v *yaml.Node) { p.PathsIgnore = d.pathPatterns(v, "paths-ignore") },
	})
	d.onePathFilter(seen, "pull_request")
	return p
}

func (d *decoder) mergeGroup(v *yaml.Node) {
	if v == nil || isNull(v) {
		return
	}
	d.mapping(v, "merge_group", map[string]func(k, v *yaml.Node){
		"types": func(_, v *yaml.Node) {
			for _, ty := range d.strList(v, "types") {
				if ty != "checks_requested" {
					d.errAt(deref(v), "merge_group type %q is not supported (use checks_requested)", ty)
				}
			}
		},
	})
}

type rawJob struct {
	id      string
	key     *yaml.Node
	needsAt *yaml.Node
	needs   []string
	job     Job
	matrix  *matrixSpec
	refs    []ref
	call    *jobUses
	called  *Workflow
}

type runDefaults struct{ shell, workingDirectory string }

func (d *decoder) defaults(n *yaml.Node) runDefaults {
	var def runDefaults
	d.mapping(n, "defaults", map[string]func(k, v *yaml.Node){
		"run": func(_, v *yaml.Node) {
			d.mapping(v, "defaults.run", map[string]func(k, v *yaml.Node){
				"shell":             func(_, v *yaml.Node) { def.shell = d.shell(v) },
				"working-directory": func(_, v *yaml.Node) { def.workingDirectory = d.workingDirectory(v) },
			})
		},
	})
	return def
}

func (def runDefaults) over(outer runDefaults) runDefaults {
	return runDefaults{shell: cmp.Or(def.shell, outer.shell), workingDirectory: cmp.Or(def.workingDirectory, outer.workingDirectory)}
}

func (def runDefaults) fill(steps []Step) {
	for i := range steps {
		if steps[i].call != nil {
			continue
		}
		steps[i].Shell = cmp.Or(steps[i].Shell, def.shell)
		steps[i].WorkingDirectory = cmp.Or(steps[i].WorkingDirectory, def.workingDirectory)
	}
}

func (d *decoder) workingDirectory(n *yaml.Node) string {
	first := len(d.refs)
	dir := d.str(n, "working-directory")
	d.refuseRefs(first, readsSecret, "working-directory can't use %s: it is shown in the log")
	if len(dir) > maxPathBytes {
		d.errAt(n, "working-directory is over the limit of %d bytes", maxPathBytes)
		return ""
	}
	return dir
}

func (d *decoder) shell(n *yaml.Node) string {
	sh := d.str(n, "shell")
	if sh != "sh" && sh != "bash" {
		d.errAt(n, `shell must be "sh" or "bash"`)
	}
	return sh
}

func (d *decoder) jobs(n *yaml.Node, def runDefaults) []*Job {
	n = deref(n)
	if n.Kind != yaml.MappingNode || len(n.Content) == 0 {
		d.errAt(n, "jobs must be a mapping with at least one job")
		return nil
	}
	if count := len(n.Content) / 2; count > d.lim.MaxJobs {
		d.errAt(n, "job limit exceeded: %d jobs, the limit is %d per run", count, d.lim.MaxJobs)
		return nil
	}
	var raws []*rawJob
	byID := map[string]*rawJob{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := n.Content[i]
		if _, dup := byID[k.Value]; dup {
			d.errAt(k, "duplicate job id %q", k.Value)
			continue
		}
		r := d.job(k, deref(n.Content[i+1]), def)
		byID[k.Value] = r
		raws = append(raws, r)
	}
	d.graph(raws, byID)
	d.callOutputRefs(byID)
	return d.expand(n, raws)
}

func (d *decoder) job(key, n *yaml.Node, wfDefaults runDefaults) *rawJob {
	r := &rawJob{id: key.Value, key: key}
	j := &r.job
	d.refs = nil
	j.ID, j.FailFast, j.TimeoutMinutes = key.Value, true, defaultTimeoutMinutes
	if d.expansion != nil && callsWorkflow(n) {
		return d.callingJob(r, n)
	}
	before := len(d.errs)
	var stepsAt *yaml.Node
	var def runDefaults
	var environmentRefs []ref
	seen := d.mapping(n, "job "+strconv.Quote(key.Value), map[string]func(k, v *yaml.Node){
		"name":            func(_, v *yaml.Node) { d.asWritten("name", func() { j.Name = d.str(v, "name") }) },
		"runs-on":         func(_, v *yaml.Node) { d.asWritten("runs-on", func() { j.RunsOn = d.strList(v, "runs-on") }) },
		"needs":           func(_, v *yaml.Node) { r.needsAt = v; r.needs = d.strList(v, "needs") },
		"if":              func(_, v *yaml.Node) { j.If = d.cond(v) },
		"env":             func(_, v *yaml.Node) { j.Env = d.envMap(v) },
		"services":        func(_, v *yaml.Node) { j.Services = d.services(v) },
		"cache":           func(_, v *yaml.Node) { j.Caches = d.caches(v) },
		"container":       func(_, v *yaml.Node) { d.asWritten("container", func() { j.Container = d.str(v, "container") }) },
		"timeout-minutes": func(_, v *yaml.Node) { j.TimeoutMinutes = d.minutes(v) },
		"strategy":        func(_, v *yaml.Node) { r.matrix = d.strategy(v, j) },
		"defaults":        func(_, v *yaml.Node) { def = d.defaults(v) },
		"permissions":     func(_, v *yaml.Node) { j.Permissions = d.permissions(v); d.withinCeiling(v, j.Permissions) },
		"steps":           func(_, v *yaml.Node) { stepsAt = v; j.Steps = d.steps(v) },
		"environment":     func(_, v *yaml.Node) { d.environmentAt = v; environmentRefs = d.environment(v, j) },
		"outputs":         func(_, v *yaml.Node) { d.afterSteps(func() { j.Outputs = d.outputs(v) }) },
		"artifacts":       func(_, v *yaml.Node) { d.afterSteps(func() { j.Artifacts = d.artifacts(v) }) },
	})
	d.stepRefs(d.refs, j.Steps)
	if seen["environment"] == nil {
		d.readableSecrets(d.refs)
	} else {
		d.calledEnvironment()
	}
	j.ReadsNeedsOutputs = slices.ContainsFunc(d.refs, func(r ref) bool { return readsNeedsOutput(r.path) })
	r.refs = slices.Concat(d.refs, environmentRefs)
	j.Needs = r.needs
	def.over(wfDefaults).fill(j.Steps)
	j.ReadsToken, j.ReadsTokenSecret = hasRef(d.refs, "github", "token"), hasRef(d.refs, "secrets", TokenSecret)
	j.ReadsServerURL = hasRef(d.refs, "github", "server_url") || callsReadServerURL(j.Steps)
	// Past the limits no action is loaded and no error is added, so an unchanged count does not mean a whole Job.
	if len(d.errs) > before || n.Kind != yaml.MappingNode || len(d.errs) == maxErrors || d.expansion != nil && d.expansion.full {
		return r
	}
	if seen["environment"] != nil && d.expansion != nil {
		d.fixedToCommits(j.Steps)
	}
	d.flatten(j)
	if seen["runs-on"] == nil {
		d.errAt(key, "job %q: runs-on is required", key.Value)
	}
	if stepsAt == nil {
		d.errAt(key, "job %q: steps must not be empty", key.Value)
	} else if len(j.Steps) == 0 {
		d.errAt(stepsAt, "job %q: steps must not be empty", key.Value)
	}
	return r
}

func (d *decoder) steps(n *yaml.Node) []Step {
	n = deref(n)
	if n.Kind != yaml.SequenceNode {
		d.errAt(n, "steps must be a list")
		return nil
	}
	var out []Step
	defer func() { d.stepsRun = noSteps }()
	ids := map[string]bool{}
	for i, c := range n.Content {
		c = deref(c)
		d.stepsRun = i
		s := Step{Frame: -1}
		before := len(d.errs)
		fields := map[string]func(k, v *yaml.Node){
			"id":                func(_, v *yaml.Node) { s.ID = d.stepID(v, ids) },
			"name":              func(_, v *yaml.Node) { s.Name = d.str(v, "name") },
			"run":               func(_, v *yaml.Node) { s.Run = d.str(v, "run") },
			"env":               func(_, v *yaml.Node) { s.Env = d.envMap(v) },
			"if":                func(_, v *yaml.Node) { s.If = d.cond(v) },
			"timeout-minutes":   func(_, v *yaml.Node) { s.TimeoutMinutes = d.minutes(v) },
			"working-directory": func(_, v *yaml.Node) { s.WorkingDirectory = d.workingDirectory(v) },
			"shell":             func(_, v *yaml.Node) { s.Shell = d.shell(v) },
		}
		if d.inAction {
			delete(fields, "timeout-minutes")
		}
		var with map[string]string
		if d.expansion != nil {
			fields["with"] = func(_, v *yaml.Node) { with = d.stringMap(v, "with") }
			fields["uses"] = func(_, v *yaml.Node) {
				if u := d.usesValue(v, false); u != nil {
					s.call = &stepUses{at: v, uses: *u}
				}
			}
		}
		seen := d.mapping(c, "step", fields)
		if len(d.errs) == before {
			d.finishStep(c, &s, seen, with)
		}
		out = append(out, s)
	}
	return out
}

func (d *decoder) finishStep(n *yaml.Node, s *Step, seen map[string]*yaml.Node, with map[string]string) {
	switch {
	case s.call != nil:
		for _, k := range []string{"run", "shell", "working-directory"} {
			if seen[k] != nil {
				d.errAt(seen[k], "a step with uses takes no %q", k)
				return
			}
		}
		s.call.with, s.call.withAt = with, seen["with"]
		d.loadAction(s.call)
	case seen["with"] != nil:
		d.errAt(seen["with"], `"with" needs "uses"`)
	case seen["run"] == nil && d.expansion != nil:
		d.errAt(n, `step requires "run" or "uses"`)
	case seen["run"] == nil:
		d.errAt(n, `step requires "run"`)
	case d.inAction && s.Shell == "":
		d.errAt(n, `a step of an action requires "shell"`)
	case d.inAction:
		d.expansion.steps++
	}
}

func (d *decoder) artifacts(n *yaml.Node) []Artifact {
	n = deref(n)
	if n.Kind != yaml.SequenceNode {
		d.errAt(n, "artifacts must be a list")
		return nil
	}
	var out []Artifact
	for _, c := range n.Content {
		c = deref(c)
		var a Artifact
		seen := d.mapping(c, "artifact", map[string]func(k, v *yaml.Node){
			"name": func(_, v *yaml.Node) { a.Name = d.str(v, "artifact name") },
			"path": func(_, v *yaml.Node) { d.asWritten("artifact path", func() { a.Path = d.str(v, "artifact path") }) },
		})
		for _, req := range []string{"name", "path"} {
			if seen[req] == nil && c.Kind == yaml.MappingNode {
				d.errAt(c, "artifact requires %q", req)
			}
		}
		out = append(out, a)
	}
	return out
}

func (d *decoder) graph(raws []*rawJob, byID map[string]*rawJob) {
	for _, r := range raws {
		for _, dep := range r.needs {
			if byID[dep] == nil {
				d.errAt(deref(r.needsAt), "job %q: needs unknown job %q", r.id, dep)
			}
		}
		d.needsRefs(r, byID)
	}
	const (
		visiting = 1
		done     = 2
	)
	state := map[string]int{}
	var stack []string
	var visit func(r *rawJob)
	visit = func(r *rawJob) {
		state[r.id] = visiting
		stack = append(stack, r.id)
		for _, dep := range r.needs {
			t := byID[dep]
			if t == nil {
				continue
			}
			switch state[dep] {
			case visiting:
				// needs may repeat a Job any number of times, and each message is as long as the cycle.
				if len(d.errs) == maxErrors {
					return
				}
				start := 0
				for stack[start] != dep {
					start++
				}
				cycle := append(append([]string{}, stack[start:]...), dep)
				d.errAt(byID[dep].key, "needs cycle: %s", strings.Join(cycle, " -> "))
			case 0:
				visit(t)
			}
		}
		stack = stack[:len(stack)-1]
		state[r.id] = done
	}
	for _, r := range raws {
		if state[r.id] == 0 {
			visit(r)
		}
	}
}
