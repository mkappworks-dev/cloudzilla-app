package workflow

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

const (
	actionDir   = ".cloudzilla/actions/"
	workflowDir = ".cloudzilla/workflows/"
	// Only in a repository of another host, whose files were written for it.
	githubWorkflowDir = ".github/workflows/"

	maxUsesBytes = 1 << 10
)

// Origin is where a file comes from. The zero value is the Run's own repository and commit; an empty Host is this
// Instance.
type Origin struct {
	Host  string `json:"host,omitempty"`
	Owner string `json:"owner,omitempty"`
	Repo  string `json:"repo,omitempty"`
	SHA   string `json:"sha,omitempty"`
}

func (o Origin) Own() bool { return o == Origin{} }

func (o Origin) Name() string {
	name := o.Owner + "/" + o.Repo
	if o.Host != "" {
		name = o.Host + "/" + name
	}
	return name
}

// Uses is a parsed uses: value. Path is an action's directory, empty for the root, or a workflow's file.
type Uses struct {
	Written string
	// The file that holds it.
	From   Origin
	Origin Origin
	Ref    string
	Path   string
	// Local means the same repository and commit as the file that names it, so Origin is that file's.
	Local bool
}

func (u Uses) Pinned() bool { return u.Local || fullSHA.MatchString(u.Ref) }

var (
	fullSHA     = regexp.MustCompile(`^[0-9a-f]{40}$`)
	anySHA      = regexp.MustCompile(`^[0-9A-Fa-f]{40}$`)
	usesSegment = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	usesHost    = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?(:[0-9]{1,5})?$`)
	usesRef     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/+-]*$`)
)

func isWorkflowFile(p string) bool {
	return strings.HasSuffix(p, ".yml") || strings.HasSuffix(p, ".yaml")
}

// A bare name means the host of the file it is written in, never github.com by default.
func parseUses(s string, from Origin, wantWorkflow bool) (Uses, error) {
	u := Uses{Written: s, From: from}
	if len(s) > maxUsesBytes {
		return u, fmt.Errorf("uses is over the limit of %d bytes", maxUsesBytes)
	}
	if strings.HasPrefix(s, "docker://") {
		return u, errors.New("uses: docker:// is not supported: set the job's container instead")
	}
	if p, ok := strings.CutPrefix(s, "./"); ok {
		if strings.Contains(p, "@") {
			return u, fmt.Errorf("uses %q: a path in the same repository takes no @ref", s)
		}
		u.Local, u.Origin = true, from
		if err := u.setPath(strings.Split(strings.TrimSuffix(p, "/"), "/")); err != nil {
			return u, err
		}
		return u, u.check(wantWorkflow)
	}
	rest, ok := strings.CutPrefix(s, "https://")
	if !ok && strings.Contains(s, "://") {
		return u, fmt.Errorf("uses %q: an outside source needs an https:// address", s)
	}
	at := strings.LastIndexByte(rest, '@')
	if at < 0 {
		return u, fmt.Errorf("uses %q needs a @ref, or a ./ path for this repository", s)
	}
	parts := strings.Split(strings.TrimSuffix(rest[:at], "/"), "/")
	u.Ref = rest[at+1:]
	if !usesRef.MatchString(u.Ref) || strings.Contains(u.Ref, "..") {
		return u, fmt.Errorf("uses %q: %q is not a branch, a tag or a commit", s, u.Ref)
	}
	if anySHA.MatchString(u.Ref) {
		u.Ref = strings.ToLower(u.Ref)
	}
	u.Origin.Host = from.Host
	if ok {
		if u.Origin.Host = strings.ToLower(parts[0]); !usesHost.MatchString(u.Origin.Host) {
			return u, fmt.Errorf("uses %q: %q is not a host name", s, parts[0])
		}
		parts = parts[1:]
	}
	if len(parts) < 2 {
		return u, fmt.Errorf("uses %q must name an owner and a repository, as in owner/repo@ref", s)
	}
	for _, p := range parts[:2] {
		if !usesSegment.MatchString(p) || p == "." || p == ".." {
			return u, fmt.Errorf("uses %q: %q is not a name", s, p)
		}
	}
	u.Origin.Owner, u.Origin.Repo = parts[0], parts[1]
	if err := u.setPath(parts[2:]); err != nil {
		return u, err
	}
	return u, u.check(wantWorkflow)
}

func (u *Uses) setPath(parts []string) error {
	for _, p := range parts {
		if !usesSegment.MatchString(p) || p == "." || p == ".." {
			return fmt.Errorf("uses %q: %q is not a valid part of a path", u.Written, p)
		}
	}
	u.Path = path.Join(parts...)
	return nil
}

func (u Uses) check(wantWorkflow bool) error {
	outside := u.Origin.Host != ""
	isWorkflow := isWorkflowFile(u.Path)
	switch {
	case wantWorkflow && !isWorkflow:
		return fmt.Errorf("uses %q: a job calls a workflow file (.yml); an action belongs on a step", u.Written)
	case !wantWorkflow && isWorkflow:
		return fmt.Errorf("uses %q: a step runs an action's directory; a workflow is called by a job", u.Written)
	case wantWorkflow:
		dir := path.Dir(u.Path) + "/"
		if dir != workflowDir && (!outside || dir != githubWorkflowDir) {
			return fmt.Errorf("uses %q: a called workflow must be in %s", u.Written, workflowDir)
		}
	case u.Local && !outside && !strings.HasPrefix(u.Path, actionDir):
		return fmt.Errorf("uses %q: an action of the same repository must be in %s<name>", u.Written, actionDir)
	}
	return nil
}

// WrittenUses lists the uses: values of a workflow or an action as the file has them, or nothing when it can't be read.
func WrittenUses(content []byte) []string {
	doc, errs := (&decoder{}).readDocument(content, "file")
	if len(errs) > 0 {
		return nil
	}
	var out []string
	add := func(n *yaml.Node) {
		if v := valueOf(n, "uses"); v != nil && v.Kind == yaml.ScalarNode {
			out = append(out, v.Value)
		}
	}
	steps := func(n *yaml.Node) {
		if list := valueOf(n, "steps"); list != nil && list.Kind == yaml.SequenceNode {
			for _, s := range list.Content {
				add(s)
			}
		}
	}
	steps(valueOf(doc, "runs"))
	if jobs := valueOf(doc, "jobs"); jobs != nil && jobs.Kind == yaml.MappingNode {
		for i := 1; i < len(jobs.Content); i += 2 {
			add(jobs.Content[i])
			steps(jobs.Content[i])
		}
	}
	return out
}

func valueOf(n *yaml.Node, key string) *yaml.Node {
	if n = deref(n); n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return deref(n.Content[i+1])
		}
	}
	return nil
}
