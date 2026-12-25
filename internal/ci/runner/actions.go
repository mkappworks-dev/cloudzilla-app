package runner

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/logmask"
	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
)

type actionAPI interface {
	Action(ctx context.Context, jobID int64, token string, index int) (io.ReadCloser, error)
}

const (
	actionsDir   = "actions"
	maxPathBytes = 32 << 10
)

// frame is one call of an action while it runs. Its caller's values are worked out once, when its first Step is
// reached: with can read the output of the Step before it.
type frame struct {
	runnerapi.FrameSpec
	entered, skipped bool
	// The first failure, as the Job's message gives it.
	failed string
	env    map[string]string
	inputs map[string]any
	steps  map[string]map[string]string
	dir    string
	ctx    context.Context
	cancel context.CancelFunc
}

func newJobState(ctx context.Context, spec *runnerapi.JobSpec, masker *logmask.Masker) *jobState {
	job := &jobState{JobSpec: spec, masker: masker}
	job.frames = append(job.frames, &frame{entered: true, env: spec.Env, steps: map[string]map[string]string{}, ctx: ctx, cancel: func() {}})
	for _, f := range spec.Frames {
		job.frames = append(job.frames, &frame{FrameSpec: f, steps: map[string]map[string]string{}, cancel: func() {}})
	}
	return job
}

// A server that sends a frame out of order would otherwise index past the list or loop.
func checkFrames(spec *runnerapi.JobSpec) error {
	for i, f := range spec.Frames {
		if f.Parent < 0 || f.Parent > i || f.Action < 0 || f.Action > len(spec.Actions) {
			return fmt.Errorf("the server sent an invalid call of the action %q", f.Name)
		}
	}
	for _, st := range spec.Steps {
		if st.Frame < 0 || st.Frame > len(spec.Frames) {
			return fmt.Errorf("the server sent step %d without its action", st.Position+1)
		}
	}
	return nil
}

func (f *frame) fail(st runnerapi.StepSpec, err error) {
	if f.failed == "" {
		f.failed = fmt.Sprintf("step %d (%s): %v", st.Position+1, st.Name, err)
	}
}

func (f *frame) context(job *jobState, env map[string]string, status string) workflow.Context {
	github := maps.Clone(job.GitHub)
	if github == nil {
		github = map[string]string{}
	}
	github["action_path"] = f.dir
	return workflow.Context{GitHub: github, Env: env, Secrets: map[string]string{}, Steps: f.steps, Inputs: f.inputs, Status: status}
}

func (f *frame) expired(job *jobState) error {
	for ; f.entered; f = job.frames[f.Parent] {
		if f == job.frames[0] {
			return nil
		}
		if f.TimeoutMinutes > 0 && errors.Is(f.ctx.Err(), context.DeadlineExceeded) && job.frames[f.Parent].ctx.Err() == nil {
			return fmt.Errorf("%s timed out after %d minutes", f.Name, f.TimeoutMinutes)
		}
	}
	return nil
}

func (j *jobState) chain(frame int) []int {
	var out []int
	for ; frame > 0; frame = j.frames[frame].Parent {
		out = append(out, frame)
	}
	slices.Reverse(out)
	return out
}

// leaveFrames ends the calls that next is not part of, innermost first.
func (j *jobState) leaveFrames(next int) {
	keep := j.chain(next)
	for len(j.open) > 0 {
		last := j.open[len(j.open)-1]
		if slices.Contains(keep, last) {
			return
		}
		j.open = j.open[:len(j.open)-1]
		f := j.frames[last]
		f.cancel()
		parent := j.frames[f.Parent]
		if err := j.passOutputs(f); err != nil && f.failed == "" {
			f.failed = fmt.Sprintf("%s: %v", f.Name, err)
		}
		if parent.failed == "" {
			parent.failed = f.failed
		}
	}
}

func (j *jobState) passOutputs(f *frame) error {
	if f.ID == "" || f.skipped {
		return nil
	}
	ctx := f.context(j, f.env, "success")
	out := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(f.Outputs)) {
		v, err := workflow.Interpolate(f.Outputs[name], ctx)
		if err != nil {
			return fmt.Errorf("output %s: %w", name, err)
		}
		out[name] = v
	}
	return j.setOutputs(f.Parent, f.ID, out)
}

func (j *jobState) setOutputs(frame int, id string, outputs map[string]string) error {
	if j.outputBytes += sizeOf(outputs); j.outputBytes > maxOutputBytes {
		return errOutputTooLarge
	}
	j.frames[frame].steps[id] = outputs
	return nil
}

// enterFrames returns the innermost frame, and an error for the first Step of a call that could not start.
func (e *Executor) enterFrames(job *jobState, to int) (*frame, error) {
	fr := job.frames[0]
	for _, i := range job.chain(to) {
		parent := fr
		fr = job.frames[i]
		if !fr.entered {
			fr.entered = true
			job.open = append(job.open, i)
			if err := e.enter(job, fr, parent); err != nil {
				fr.skipped = true
				return fr, err
			}
		}
	}
	if !fr.skipped && fr.ctx.Err() != nil && job.frames[0].ctx.Err() == nil {
		fr.skipped = true
		if err := fr.expired(job); err != nil && fr.failed == "" {
			fr.failed = err.Error()
		}
	}
	return fr, nil
}

func (e *Executor) enter(job *jobState, fr, parent *frame) error {
	fr.ctx = parent.ctx
	if parent.skipped {
		fr.skipped = true
		return nil
	}
	call := runnerapi.StepSpec{Frame: fr.Parent, If: fr.If}
	env, envErr := workflow.ResolveEnv(fr.Env, e.exprContext(job, call, "success"))
	call.Env = env
	skip, err := e.skipStep(job, call, parent.failed != "", envErr)
	if fr.skipped = skip; err != nil || skip {
		return err
	}
	if envErr != nil {
		return envErr
	}
	fr.env = maps.Clone(parent.env)
	if fr.env == nil {
		fr.env = map[string]string{}
	}
	maps.Copy(fr.env, env)
	fr.dir = path.Join(checkoutDir, fr.Path)
	if fr.Action > 0 {
		fr.dir = path.Join(workspaceDir, actionsDir, fmt.Sprint(fr.Action), fr.Path)
	}
	caller := e.exprContext(job, call, "success")
	action := fr.context(job, fr.env, "success")
	fr.inputs = map[string]any{}
	size := 0
	for _, from := range []struct {
		raw map[string]string
		ctx workflow.Context
	}{{fr.Defaults, action}, {fr.With, caller}} {
		for name, raw := range from.raw {
			v, err := workflow.Interpolate(raw, from.ctx)
			if err != nil {
				return fmt.Errorf("input %s: %w", name, err)
			}
			if size += len(v); size > workflow.MaxEnvBytes {
				return fmt.Errorf("the inputs are over the limit of %d MiB", workflow.MaxEnvBytes>>20)
			}
			fr.inputs[name] = v
		}
	}
	if fr.TimeoutMinutes > 0 {
		fr.ctx, fr.cancel = context.WithTimeout(parent.ctx, e.minutes(fr.TimeoutMinutes))
	}
	return nil
}

// Straight from the server into the container: nothing of an action is unpacked on the host.
func (e *Executor) copyActions(ctx context.Context, d docker, job *jobState, container string, log io.Writer) error {
	for i, name := range job.Actions {
		_, _ = fmt.Fprintf(log, "Downloading %s\n", name)
		if err := e.copyAction(ctx, d, job, container, i+1); err != nil {
			return fmt.Errorf("download %s: %w", name, err)
		}
	}
	return nil
}

func (e *Executor) copyAction(ctx context.Context, d docker, job *jobState, container string, index int) error {
	body, err := e.API.Action(ctx, job.JobID, job.Token, index)
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }()
	pr, pw := io.Pipe()
	read := make(chan error, 1)
	go func() {
		err := retarAction(body, pw, path.Join(actionsDir, fmt.Sprint(index)))
		pw.CloseWithError(err)
		read <- err
	}()
	err = d.run(ctx, pr, "cp", "-", container+":"+workspaceDir)
	_ = pr.Close()
	// The cause: docker only says that its input ended early.
	if readErr := <-read; readErr != nil && !errors.Is(readErr, io.ErrClosedPipe) {
		return readErr
	}
	return err
}

func retarAction(r io.Reader, w io.Writer, dir string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	tr, tw := tar.NewReader(gz), tar.NewWriter(w)
	made := map[string]bool{".": true}
	var mkdir func(p string) error
	mkdir = func(p string) error {
		if made[p] {
			return nil
		}
		made[p] = true
		if err := mkdir(path.Dir(p)); err != nil {
			return err
		}
		return tw.WriteHeader(&tar.Header{Name: p + "/", Typeflag: tar.TypeDir, Mode: 0o777})
	}
	if err := mkdir(dir); err != nil {
		return err
	}
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return tw.Close()
		}
		if err != nil {
			return err
		}
		if h.Name == "" || path.IsAbs(h.Name) || path.Clean(h.Name) != h.Name || strings.HasPrefix(h.Name, "../") {
			return fmt.Errorf("the archive holds the name %q", h.Name)
		}
		out := &tar.Header{Name: path.Join(dir, h.Name), ModTime: h.ModTime, Typeflag: h.Typeflag}
		switch h.Typeflag {
		case tar.TypeReg:
			out.Size, out.Mode = h.Size, 0o666|h.Mode&0o111
		case tar.TypeSymlink:
			out.Linkname, out.Mode = h.Linkname, 0o777
		default:
			continue
		}
		if err := mkdir(path.Dir(out.Name)); err != nil {
			return err
		}
		if err := tw.WriteHeader(out); err != nil {
			return err
		}
		if _, err := io.Copy(tw, tr); err != nil {
			return err
		}
	}
}

func pathPath(position int) string { return fmt.Sprintf("%s/%d.path", stepDir, position) }

// keepPath puts the directories of $GITHUB_PATH in front of PATH for the later Steps, the last line first.
func (j *jobState) keepPath(ctx context.Context, d docker, container string, st runnerapi.StepSpec) error {
	file, err := readStepFile(ctx, d, container, pathPath(st.Position))
	if err != nil && !errors.Is(err, errOutputTooLarge) {
		return fmt.Errorf("read GITHUB_PATH: %w", err)
	}
	if err != nil || len(file) > maxPathBytes {
		return fmt.Errorf("GITHUB_PATH is over the limit of %d KiB", maxPathBytes>>10)
	}
	dirs := slices.Clone(j.path)
	for i, line := range strings.Split(file, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			continue
		}
		if !path.IsAbs(line) || strings.ContainsAny(line, ":\x00") {
			return fmt.Errorf("GITHUB_PATH line %d: want an absolute directory without a colon", i+1)
		}
		dirs = slices.Insert(dirs, 0, line)
	}
	if len(strings.Join(dirs, ":")) > maxPathBytes {
		return fmt.Errorf("the directories added to PATH are over the limit of %d KiB", maxPathBytes>>10)
	}
	j.path = dirs
	return nil
}

// Only the container knows the PATH of its image, so the shell adds to it.
func pathLine(dirs []string) string {
	if len(dirs) == 0 {
		return ""
	}
	return "export PATH='" + strings.ReplaceAll(strings.Join(dirs, ":"), "'", `'\''`) + "'\"${PATH:+:$PATH}\"\n"
}
