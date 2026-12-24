package workflow

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
)

const maxServices = 5

var (
	serviceNameRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,63}$`)
	envNameRe     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	// No leading -, which docker would read as a flag.
	imageRe = regexp.MustCompile(`^[A-Za-z0-9._/:@][A-Za-z0-9._/:@-]{0,254}$`)
)

func ValidEnvName(s string) bool { return envNameRe.MatchString(s) }

func ValidImage(s string) bool { return imageRe.MatchString(s) }

func (d *decoder) services(n *yaml.Node) []runnerapi.ServiceSpec {
	n = deref(n)
	if n.Kind != yaml.MappingNode {
		d.errAt(n, "services must be a mapping of names to services")
		return nil
	}
	if count := len(n.Content) / 2; count > maxServices {
		d.errAt(n, "%d services is over the limit of %d per job", count, maxServices)
		return nil
	}
	var out []runnerapi.ServiceSpec
	seen := map[string]bool{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := n.Content[i]
		// Host names ignore case.
		if name := strings.ToLower(k.Value); seen[name] {
			d.errAt(k, "duplicate service %q", k.Value)
			continue
		} else if seen[name] = true; !serviceNameRe.MatchString(k.Value) {
			d.errAt(k, "service name %q must be a host name: letters, digits, - and _, up to 63", k.Value)
			continue
		}
		out = append(out, d.service(k, n.Content[i+1]))
	}
	return out
}

func (d *decoder) service(k, v *yaml.Node) runnerapi.ServiceSpec {
	s := runnerapi.ServiceSpec{Name: k.Value}
	seen := d.mapping(v, "service "+strconv.Quote(k.Value), map[string]func(k, v *yaml.Node){
		"image": func(_, v *yaml.Node) {
			if s.Image = d.literal(v, "service image"); s.Image != "" && !ValidImage(s.Image) {
				d.errAt(v, "service image %q is not a valid image reference", s.Image)
			}
		},
		"env": func(_, v *yaml.Node) {
			s.Env = d.envMap(v)
			for _, name := range slices.Sorted(maps.Keys(s.Env)) {
				if !ValidEnvName(name) {
					d.errAt(v, "service env: %q is not a valid variable name", name)
				}
			}
		},
		"credentials": func(k, v *yaml.Node) { s.Credentials = d.credentials(k, v) },
		"options": func(_, v *yaml.Node) {
			var err error
			if s.Health, err = parseHealthOptions(d.literal(v, "options")); err != nil {
				d.errAt(v, "options: %v", err)
			}
		},
		"ports": func(at, v *yaml.Node) {
			d.errAt(at, `key "ports" is not supported: Steps reach this service at %q; ports are not mapped`, k.Value+firstPort(v))
		},
	})
	if s.Image == "" && deref(v).Kind == yaml.MappingNode && seen["image"] == nil {
		d.errAt(k, "service %q: image is required", k.Value)
	}
	return s
}

// literal is a string that is used before any expression can be resolved.
func (d *decoder) literal(n *yaml.Node, what string) string {
	n = deref(n)
	switch {
	case n.Kind != yaml.ScalarNode || isNull(n) || strings.TrimSpace(n.Value) == "":
		d.errAt(n, "%s must be a string that is not empty", what)
	case strings.Contains(n.Value, "${{"):
		d.errAt(n, "%s can't hold an expression", what)
	default:
		return n.Value
	}
	return ""
}

func (d *decoder) credentials(k, n *yaml.Node) *runnerapi.ServiceCredentials {
	c := &runnerapi.ServiceCredentials{}
	seen := d.mapping(n, "credentials", map[string]func(k, v *yaml.Node){
		"username": func(_, v *yaml.Node) { c.Username = d.str(v, "username") },
		"password": func(_, v *yaml.Node) { c.Password = d.str(v, "password") },
	})
	if deref(n).Kind == yaml.MappingNode && (seen["username"] == nil || seen["password"] == nil) {
		d.errAt(k, "credentials requires username and password")
	}
	return c
}

// firstPort is ":<container port>" of the first entry of a ports list, "" if it can't be read.
func firstPort(n *yaml.Node) string {
	n = deref(n)
	if n.Kind == yaml.SequenceNode && len(n.Content) > 0 {
		n = deref(n.Content[0])
	}
	if n.Kind != yaml.ScalarNode {
		return ""
	}
	port, _, _ := strings.Cut(n.Value[strings.LastIndexByte(n.Value, ':')+1:], "/")
	if _, err := strconv.ParseUint(port, 10, 16); err != nil {
		return ""
	}
	return ":" + port
}

const healthFlagNames = "--health-cmd, --health-interval, --health-timeout, --health-retries and --health-start-period"

// parseHealthOptions turns docker's health flags into fields. A flag passed on as text would let a Workflow ask for
// --privileged.
func parseHealthOptions(s string) (*runnerapi.ServiceHealth, error) {
	words, err := splitWords(s)
	if err != nil || len(words) == 0 {
		return nil, err
	}
	h := &runnerapi.ServiceHealth{}
	for i := 0; i < len(words); i++ {
		flag, value, inline := strings.Cut(words[i], "=")
		var field *string
		switch flag {
		case "--health-cmd":
			field = &h.Cmd
		case "--health-interval":
			field = &h.Interval
		case "--health-timeout":
			field = &h.Timeout
		case "--health-start-period":
			field = &h.StartPeriod
		case "--health-retries":
		default:
			return nil, fmt.Errorf("%q is not supported (use %s)", flag, healthFlagNames)
		}
		if !inline {
			if i++; i < len(words) {
				value = words[i]
			}
		}
		if value == "" {
			return nil, fmt.Errorf("%s needs a value", flag)
		}
		switch flag {
		case "--health-retries":
			if h.Retries, err = strconv.Atoi(value); err != nil || h.Retries < 1 {
				return nil, fmt.Errorf("%s must be a positive integer", flag)
			}
			continue
		case "--health-interval", "--health-timeout", "--health-start-period":
			if t, err := time.ParseDuration(value); err != nil || t < time.Millisecond {
				return nil, fmt.Errorf("%s must be a duration such as 10s", flag)
			}
		}
		*field = value
	}
	return h, nil
}

// splitWords splits as a shell does, with quotes and backslashes and no expansion.
func splitWords(s string) ([]string, error) {
	var out []string
	var b strings.Builder
	var quote byte
	inWord := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0 && c == quote:
			quote = 0
		case quote == '\'':
			b.WriteByte(c)
		case c == '\\' && i+1 < len(s) && (quote == 0 || s[i+1] == '"' || s[i+1] == '\\'):
			i++
			b.WriteByte(s[i])
			inWord = true
		case quote != 0:
			b.WriteByte(c)
		case c == '\'' || c == '"':
			quote, inWord = c, true
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			if inWord {
				out = append(out, b.String())
				b.Reset()
				inWord = false
			}
		default:
			b.WriteByte(c)
			inWord = true
		}
	}
	if quote != 0 {
		return nil, errors.New("a quote is not closed")
	}
	if inWord {
		out = append(out, b.String())
	}
	return out, nil
}
