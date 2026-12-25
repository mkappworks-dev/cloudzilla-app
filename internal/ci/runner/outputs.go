package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
)

const maxOutputBytes = runnerapi.MaxOutputBytes

var errOutputTooLarge = errors.New("the job's outputs are larger than 1 MiB")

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
		if !workflow.ValidOutputName(name) {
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

func outputPath(position int) string { return fmt.Sprintf("%s/%d.out", stepDir, position) }

type cappedBuffer struct {
	buf  bytes.Buffer
	max  int
	over bool
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	if c.over = c.buf.Len()+len(p) > c.max; c.over {
		return 0, errOutputTooLarge
	}
	return c.buf.Write(p)
}

func readOutputs(ctx context.Context, d docker, container string, position int) (map[string]string, error) {
	file := &cappedBuffer{max: maxOutputBytes}
	c := d.cmd(ctx, "exec", "--", container, "sh", "-c", `[ ! -e "$1" ] || cat "$1"`, "sh", outputPath(position))
	c.Stdout = file
	err := c.Run()
	if file.over {
		return nil, errOutputTooLarge
	}
	if err != nil {
		return nil, fmt.Errorf("read GITHUB_OUTPUT: %w", err)
	}
	return parseOutputs(file.buf.String())
}

func sizeOf(outputs map[string]string) int {
	n := 0
	for k, v := range outputs {
		n += len(k) + len(v)
	}
	return n
}

func (j *jobState) keepOutputs(ctx context.Context, d docker, container string, st runnerapi.StepSpec) error {
	outputs, err := readOutputs(ctx, d, container, st.Position)
	if err != nil {
		return err
	}
	if j.outputBytes += sizeOf(outputs); j.outputBytes > maxOutputBytes {
		return errOutputTooLarge
	}
	j.steps[st.ID] = outputs
	return nil
}

func (e *Executor) jobOutputs(job *jobState, status string, log io.Writer) (map[string]string, error) {
	ctx := e.exprContext(job, runnerapi.StepSpec{}, status)
	out := map[string]string{}
	size := 0
	for _, name := range slices.Sorted(maps.Keys(job.Outputs)) {
		v, err := workflow.Interpolate(job.Outputs[name], ctx)
		if err != nil {
			return nil, fmt.Errorf("output %s: %w", name, err)
		}
		if v == "" {
			continue
		}
		if job.masker.Mask(v) != v {
			_, _ = fmt.Fprintf(log, "Output %q is left out: it holds a secret\n", name)
			continue
		}
		if size += len(name) + len(v); size > maxOutputBytes {
			return nil, errOutputTooLarge
		}
		out[name] = v
	}
	return out, nil
}

// A url that can't be used is dropped, not fatal: the deployment is done by then.
func (e *Executor) environmentURL(job *jobState, status string, log io.Writer) string {
	if job.EnvironmentURL == "" {
		return ""
	}
	v, err := workflow.Interpolate(job.EnvironmentURL, e.exprContext(job, runnerapi.StepSpec{}, status))
	reason := ""
	switch v = strings.TrimSpace(v); {
	case err != nil:
		reason = err.Error()
	case job.masker.Mask(v) != v:
		reason = errHoldsSecret.Error()
	case v == "":
		reason = "the value is empty"
	case !workflow.ValidEnvironmentURL(v):
		reason = fmt.Sprintf("it must start with https:// or http:// and be at most %d bytes", workflow.MaxEnvironmentURLBytes)
	default:
		return v
	}
	_, _ = fmt.Fprintf(log, "The environment url is left out: %s\n", reason)
	return ""
}
