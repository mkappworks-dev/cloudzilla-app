package runner

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const maxOutputBytes = 1 << 20

var (
	errOutputTooLarge = errors.New("the outputs are larger than 1 MiB")
	outputNameRe      = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)
)

// parseOutputs reads what a Step wrote to GITHUB_OUTPUT: name=value lines and name<<DELIMITER blocks, where a later
// value replaces an earlier one. An error gives the line's number and never its text, which can be a secret.
func parseOutputs(file string) (map[string]string, error) {
	if len(file) > maxOutputBytes {
		return nil, errOutputTooLarge
	}
	if strings.ContainsRune(file, 0) {
		return nil, errors.New("GITHUB_OUTPUT holds a NUL byte")
	}
	out := map[string]string{}
	lines := strings.Split(file, "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSuffix(lines[i], "\r")
		if line == "" {
			continue
		}
		bad := func(why string) error { return fmt.Errorf("GITHUB_OUTPUT line %d: %s", i+1, why) }
		eq, block := strings.Index(line, "="), strings.Index(line, "<<")
		if eq < 0 && block < 0 {
			return nil, bad("want name=value or name<<DELIMITER")
		}
		isBlock := block >= 0 && (eq < 0 || block < eq)
		name := line[:max(eq, 0)]
		if isBlock {
			name = line[:block]
		}
		if !outputNameRe.MatchString(name) {
			return nil, bad("an output name is letters, digits, - and _, and starts with a letter or _")
		}
		if !isBlock {
			out[name] = line[eq+1:]
			continue
		}
		delimiter := line[block+2:]
		if delimiter == "" {
			return nil, bad("the delimiter is empty")
		}
		end := i + 1
		for end < len(lines) && strings.TrimSuffix(lines[end], "\r") != delimiter {
			end++
		}
		if end == len(lines) {
			return nil, bad("the closing delimiter is missing")
		}
		out[name] = strings.TrimSuffix(strings.Join(lines[i+1:end], "\n"), "\r")
		i = end
	}
	return out, nil
}
