package workflow

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

const maxDispatchInputs = 25

const (
	InputString      = "string"
	InputBoolean     = "boolean"
	InputChoice      = "choice"
	InputNumber      = "number"
	InputEnvironment = "environment"
)

type Input struct {
	Name, Description, Type string
	Required                bool
	// Nil when none is declared.
	Default *string
	// For an environment they come from WithEnvironments: the file does not know which exist.
	Options []string
}

var inputName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)

func (d *decoder) dispatchInputs(n *yaml.Node) []Input {
	n = deref(n)
	if isNull(n) {
		return nil
	}
	if n.Kind != yaml.MappingNode {
		d.errAt(n, "inputs must be a mapping")
		return nil
	}
	if count := len(n.Content) / 2; count > maxDispatchInputs {
		d.errAt(n, "%d inputs is over the limit of %d", count, maxDispatchInputs)
		return nil
	}
	var out []Input
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := n.Content[i]
		switch {
		case !inputName.MatchString(k.Value):
			d.errAt(k, "input name %q must start with a letter or _ and hold only letters, digits, - and _", k.Value)
		case slices.ContainsFunc(out, func(in Input) bool { return in.Name == k.Value }):
			d.errAt(k, "duplicate input %q", k.Value)
		default:
			out = append(out, d.dispatchInput(k, deref(n.Content[i+1])))
		}
	}
	return out
}

func (d *decoder) dispatchInput(key, n *yaml.Node) Input {
	in := Input{Name: key.Value, Type: InputString}
	if isNull(n) {
		return in
	}
	var defaultAt *yaml.Node
	seen := d.mapping(n, "input "+strconv.Quote(key.Value), map[string]func(k, v *yaml.Node){
		"description": func(_, v *yaml.Node) { in.Description = d.str(v, "description") },
		"required":    func(_, v *yaml.Node) { in.Required = d.boolean(v, "required") },
		"default": func(_, v *yaml.Node) {
			s := d.str(v, "default")
			in.Default, defaultAt = &s, v
		},
		"options": func(_, v *yaml.Node) { in.Options = d.shortList(v, "options") },
		"type": func(_, v *yaml.Node) {
			in.Type = d.str(v, "type")
			switch in.Type {
			case InputString, InputBoolean, InputChoice, InputNumber, InputEnvironment:
			default:
				d.errAt(v, "input type %q is not supported (use string, boolean, choice, number or environment)", in.Type)
			}
		},
	})
	switch {
	case in.Type == InputChoice && len(in.Options) == 0:
		d.errAt(key, "input %q: a choice needs options", in.Name)
	case in.Type != InputChoice && seen["options"] != nil:
		d.errAt(seen["options"], "input %q: only a choice takes options", in.Name)
	case in.Type == InputEnvironment:
		if in.Default != nil && *in.Default != "" && !ValidEnvironmentName(*in.Default) {
			d.errAt(defaultAt, "input %q: default is not a valid environment name", in.Name)
		}
	case defaultAt != nil && (in.Type != InputNumber || *in.Default != ""):
		if _, err := in.parse(*in.Default); err != nil {
			d.errAt(defaultAt, "input %q: default %v", in.Name, err)
		}
	}
	return in
}

// The result is a string, bool or float64, as expressions evaluate to.
func (in Input) parse(s string) (any, error) {
	switch in.Type {
	case InputBoolean:
		switch strings.ToLower(s) {
		case "true":
			return true, nil
		case "false":
			return false, nil
		}
		return nil, fmt.Errorf("must be true or false")
	case InputNumber:
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
			return nil, fmt.Errorf("must be a number")
		}
		return f, nil
	case InputChoice:
		if !slices.Contains(in.Options, s) {
			return nil, fmt.Errorf("must be one of: %s", strings.Join(in.Options, ", "))
		}
	case InputEnvironment:
		if len(in.Options) == 0 {
			return nil, fmt.Errorf("needs an environment, and the repository has none")
		}
		i := slices.IndexFunc(in.Options, func(o string) bool { return strings.EqualFold(o, s) })
		if i < 0 {
			return nil, fmt.Errorf("must be one of the environments: %s", strings.Join(in.Options, ", "))
		}
		return in.Options[i], nil
	}
	if strings.ContainsRune(s, 0) {
		return nil, fmt.Errorf("must not contain a NUL character")
	}
	return s, nil
}

// In the spelling a form control understands: a number box shows nothing for +5, and a box is checked by true, not True.
func (in Input) DefaultText() string {
	if in.Default == nil {
		return ""
	}
	if v, err := in.parse(*in.Default); err == nil {
		return toStr(v)
	}
	return *in.Default
}

func WithEnvironments(declared []Input, names []string) []Input {
	out := slices.Clone(declared)
	for i := range out {
		if out[i].Type == InputEnvironment {
			out[i].Options = names
		}
	}
	return out
}

type InputError struct{ Name, Message string }

// The values are typed for expressions, with nil for a number left out. A given empty value stands for "no value", so it
// does not fall back to the default.
func ResolveInputs(declared []Input, given map[string]string) (map[string]any, []InputError) {
	out := make(map[string]any, len(declared))
	var errs []InputError
	for _, in := range declared {
		s, ok := given[in.Name]
		if !ok && in.Default != nil {
			s = *in.Default
		}
		if s == "" && (in.Type != InputChoice || !slices.Contains(in.Options, "")) {
			switch {
			case in.Required:
				errs = append(errs, InputError{in.Name, in.Name + " is required"})
			case in.Type == InputBoolean:
				out[in.Name] = false
			case in.Type == InputNumber:
				out[in.Name] = nil
			default:
				out[in.Name] = ""
			}
			continue
		}
		v, err := in.parse(s)
		if err != nil {
			errs = append(errs, InputError{in.Name, in.Name + " " + err.Error()})
			continue
		}
		out[in.Name] = v
	}
	var unknown []string
	for name := range given {
		if !slices.ContainsFunc(declared, func(in Input) bool { return in.Name == name }) {
			unknown = append(unknown, name)
		}
	}
	slices.Sort(unknown)
	for _, name := range unknown {
		errs = append(errs, InputError{name, name + " is not an input of this workflow"})
	}
	return out, errs
}

func FormatInput(v any) string { return toStr(v) }
