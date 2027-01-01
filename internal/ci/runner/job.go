package runner

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/logmask"
	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
)

type API interface {
	Heartbeat(ctx context.Context, jobID int64) (bool, error)
	SetStep(ctx context.Context, jobID int64, position int, status string) error
	Finish(ctx context.Context, jobID int64, req runnerapi.FinishRequest) error
	logSink
	cacheAPI
	actionAPI
	UploadArtifact(ctx context.Context, jobID int64, token, name string, size int64, r io.Reader) error
}

type Executor struct {
	Config     *Config
	Limits     Limits
	API        API
	Docker     string
	Checkout   Checkout
	Out        io.Writer
	Masker     *logmask.Masker
	FlushEvery time.Duration
	// What a timeout-minutes of 1 lasts; tests shorten it.
	Minute                  time.Duration
	HeartbeatEvery          time.Duration
	HealthWait, HealthEvery time.Duration
	PrivateImages           string
	Credentials             string
	imagesMu                sync.Mutex

	// The id of the Job being executed, 0 when idle; Sweep leaves its resources alone.
	held atomic.Int64
}

const jobOutput = -1

// idleSeconds keeps the Job's container alive until the runner removes it; busybox's sleep has no "infinity".
const idleSeconds = "2147483647"

func (e *Executor) minutes(n int) time.Duration {
	if e.Minute == 0 {
		return time.Duration(n) * time.Minute
	}
	return time.Duration(n) * e.Minute
}

type jobState struct {
	*runnerapi.JobSpec
	masker *logmask.Masker
	// frames[0] is the Job itself.
	frames      []*frame
	open        []int
	path        []string
	outputBytes int
	caches      []cacheEntry
}

// A Job the server cancelled mid-run is torn down without a result, since the server already ended it.
func (e *Executor) Execute(ctx context.Context, spec *runnerapi.JobSpec) {
	e.held.Store(spec.JobID)
	defer e.held.Store(0)
	jobCtx, cancel := context.WithTimeout(ctx, e.minutes(spec.TimeoutMinutes))
	defer cancel()

	var stopped atomic.Bool
	hbDone := make(chan struct{})
	go func() {
		defer close(hbDone)
		e.heartbeat(jobCtx, spec.JobID, func() { stopped.Store(true); cancel() })
	}()

	masker := e.Masker
	if len(spec.Secrets) > 0 || spec.WorkflowToken != "" {
		masker = logmask.Combine(e.Masker, logmask.New(append(slices.Collect(maps.Values(spec.Secrets)), spec.WorkflowToken)))
	}
	fin := e.run(jobCtx, spec, masker)
	fin.Message = masker.Mask(fin.Message)
	cancel()
	<-hbDone

	if stopped.Load() {
		slog.Info("job was cancelled by the server", "job", spec.JobID)
		return
	}
	switch {
	case errors.Is(context.Cause(jobCtx), context.DeadlineExceeded) && fin.Result != "success":
		fin.Result, fin.Message = "failure", fmt.Sprintf("job timed out after %d minutes", spec.TimeoutMinutes)
	case ctx.Err() != nil && fin.Result != "success":
		fin.Result, fin.Message = "cancelled", "runner stopped"
	}
	finCtx, done := context.WithTimeout(context.Background(), 15*time.Second)
	defer done()
	if err := e.API.Finish(finCtx, spec.JobID, fin); err != nil {
		slog.Error("report job result failed", "job", spec.JobID, "error", err)
	}
}

func (e *Executor) heartbeat(ctx context.Context, jobID int64, stop func()) {
	every := e.HeartbeatEvery
	if every == 0 {
		every = runnerapi.HeartbeatEverySeconds * time.Second
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			cont, err := e.API.Heartbeat(ctx, jobID)
			switch {
			case errors.Is(err, ErrUnauthorized):
				stop()
				return
			case err != nil:
				// A missed beat is survivable: the server waits 60 s.
				slog.Warn("heartbeat failed", "job", jobID, "error", err)
			case !cont:
				stop()
				return
			}
		}
	}
}

func failure(message string) runnerapi.FinishRequest {
	return runnerapi.FinishRequest{Result: "failure", Message: message}
}

func (e *Executor) run(ctx context.Context, spec *runnerapi.JobSpec, masker *logmask.Masker) (fin runnerapi.FinishRequest) {
	if err := e.Limits.Validate(); err != nil {
		return failure(err.Error())
	}
	if err := checkFrames(spec); err != nil {
		return failure(err.Error())
	}
	image, err := e.Config.ResolveImage(spec.Container, spec.RunsOn)
	if err != nil {
		return failure(err.Error())
	}
	d := docker{bin: e.Docker}
	job := newJobState(ctx, spec, masker)
	name := fmt.Sprintf("cz-job-%d", spec.JobID)
	network, volume := name, name

	defer func() {
		// A cancelled or timed-out Job still has to be cleaned up, so this does not use ctx.
		cctx, done := context.WithTimeout(context.Background(), time.Minute)
		defer done()
		if err := e.removeJob(cctx, d, spec.JobID); err != nil {
			slog.Warn("job cleanup is incomplete; the sweep will retry", "job", spec.JobID, "error", err)
		}
	}()

	// The log outlives ctx: output of a cancelled or timed-out Job is still worth posting while its token lives.
	logs := newLogStream(context.WithoutCancel(ctx), e.API, spec.JobID, spec.Token, masker, e.FlushEvery)
	defer logs.Close()
	jobLog := e.stepOut(logs.Writer(jobOutput))
	if spec.WorkflowToken != "" {
		_, _ = fmt.Fprintf(jobLog, "Workflow token permissions: %s\n", spec.Permissions)
	}

	if err := d.run(ctx, nil, append([]string{"network", "create"}, e.labels(spec.JobID, network)...)...); err != nil {
		return failure("could not create the job network: " + err.Error())
	}
	if err := d.run(ctx, nil, append([]string{"volume", "create"}, e.labels(spec.JobID, volume)...)...); err != nil {
		return failure("could not create the workspace volume: " + err.Error())
	}
	env, err := workflow.ResolveEnv(spec.Env, e.exprContext(job, runnerapi.StepSpec{}, "success"))
	if err != nil {
		return failure(err.Error())
	}
	resolved := *spec
	resolved.Env = env
	job.JobSpec, job.frames[0].env = &resolved, env
	services, err := resolveServices(spec.Services, e.exprContext(job, runnerapi.StepSpec{}, "success"))
	if err != nil {
		return failure(err.Error())
	}
	if err := e.startServices(ctx, d, spec.JobID, network, services); err != nil {
		return failure(err.Error())
	}
	if err := e.populate(ctx, d, job, image, network, volume, name, jobLog); err != nil {
		return failure("checkout failed: " + err.Error())
	}
	for i := range job.caches {
		save, note := e.restoreCache(ctx, d, spec, name, job.caches[i])
		job.caches[i].save = save
		_, _ = fmt.Fprintln(jobLog, note)
	}
	if err := e.awaitServices(ctx, d, spec.JobID, services); err != nil {
		var se *ServiceError
		if errors.As(err, &se) {
			writeServiceLog(jobLog, se.Service, serviceErrorLines, se.Logs)
		}
		return failure(err.Error())
	}

	for _, st := range spec.Steps {
		if ctx.Err() != nil {
			break
		}
		job.leaveFrames(st.Frame)
		fr, err := e.enterFrames(job, st.Frame)
		if err != nil {
			e.setStep(ctx, spec, st.Position, "failure")
			fr.fail(st, err)
			continue
		}
		if fr.skipped {
			e.setStep(ctx, spec, st.Position, "skipped")
			continue
		}
		env, envErr := workflow.ResolveEnv(st.Env, e.exprContext(job, runnerapi.StepSpec{Frame: st.Frame}, "success"))
		st.Env = env
		skip, err := e.skipStep(job, st, fr.failed != "", envErr)
		if err == nil && !skip {
			err = envErr
		}
		if err != nil {
			e.setStep(ctx, spec, st.Position, "failure")
			fr.fail(st, err)
			continue
		}
		if skip {
			e.setStep(ctx, spec, st.Position, "skipped")
			continue
		}
		e.setStep(ctx, spec, st.Position, "running")
		err = e.runStep(ctx, d, job, st, name, e.stepOut(logs.Writer(st.Position)))
		var unstarted *notStarted
		ran := !errors.As(err, &unstarted) && ctx.Err() == nil
		if ran {
			if pathErr := job.keepPath(ctx, d, name, st); err == nil {
				err = pathErr
			}
		}
		if st.ID != "" && ran {
			if outErr := job.keepOutputs(ctx, d, name, st); err == nil {
				err = outErr
			}
		}
		if err != nil {
			e.setStep(ctx, spec, st.Position, "failure")
			fr.fail(st, err)
			continue
		}
		e.setStep(ctx, spec, st.Position, "success")
	}
	job.leaveFrames(0)
	failed := job.frames[0].failed
	if ctx.Err() != nil {
		return runnerapi.FinishRequest{Result: "cancelled", Message: ctx.Err().Error()}
	}
	if failed != "" {
		for _, s := range services {
			writeServiceLog(jobLog, s.Name, serviceStepLines, d.tail(ctx, serviceContainer(spec.JobID, s.Name), serviceStepLines))
		}
	}
	status := "success"
	if failed != "" {
		status = "failure"
	}
	if fin.Outputs, err = e.jobOutputs(job, status, jobLog); err != nil {
		_, _ = fmt.Fprintf(jobLog, "The job passes on no outputs: %v\n", err)
		failed = cmp.Or(failed, err.Error())
	}
	fin.EnvironmentURL = e.environmentURL(job, status, jobLog)
	// Artifacts are collected whether or not the Job passed: a failing test run's report is the one wanted most.
	// They go up before Finish because the per-job token dies with the Job.
	if err := e.uploadArtifacts(ctx, d, job, name); err != nil && failed == "" {
		failed = err.Error()
	}
	if failed != "" {
		fin.Result, fin.Message = "failure", failed
		return fin
	}
	for _, c := range job.caches {
		if c.save {
			_, _ = fmt.Fprintln(jobLog, e.saveCache(ctx, d, spec, name, c))
		}
	}
	fin.Result = "success"
	return fin
}

func (e *Executor) stepOut(w io.Writer) io.Writer {
	if e.Out == nil {
		return w
	}
	return io.MultiWriter(w, e.Out)
}

func (e *Executor) setStep(ctx context.Context, spec *runnerapi.JobSpec, pos int, status string) {
	if err := e.API.SetStep(ctx, spec.JobID, pos, status); err != nil && ctx.Err() == nil {
		slog.Warn("report step status failed", "job", spec.JobID, "step", pos, "error", err)
	}
}

// The container idles so each Step can `docker exec` into it and see what earlier Steps left behind.
func (e *Executor) populate(ctx context.Context, d docker, spec *jobState, image, network, volume, name string, log io.Writer) error {
	dir, err := os.MkdirTemp("", "cz-runner-checkout-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if err := e.Checkout(ctx, spec.JobSpec, dir); err != nil {
		return err
	}
	e.resolveCaches(ctx, spec, dir, log)
	create := append(append([]string{"create", "--name", name}, e.labels(spec.JobID)...), e.Limits.hardening(network, volume)...)
	if err := d.run(ctx, nil, append(create, "--entrypoint=sleep", "--", image, idleSeconds)...); err != nil {
		return err
	}
	pr, pw := io.Pipe()
	go func() { pw.CloseWithError(tarWorkspace(dir, pw)) }()
	defer func() { _ = pr.Close() }()
	if err := d.run(ctx, pr, "cp", "-", name+":"+workspaceDir); err != nil {
		return err
	}
	if err := e.copyActions(ctx, d, spec, name, log); err != nil {
		return err
	}
	return d.run(ctx, nil, "start", name)
}

func (e *Executor) skipStep(job *jobState, st runnerapi.StepSpec, failedBefore bool, envErr error) (bool, error) {
	cond := st.If
	if cond == "" {
		cond = "success()"
	}
	expr, err := workflow.ParseExpr(cond)
	if err != nil {
		return false, err
	}
	if envErr != nil && expr.ReadsEnv() {
		return false, envErr
	}
	status := "success"
	if failedBefore {
		status = "failure"
	}
	ok, err := expr.Bool(e.exprContext(job, st, status))
	return !ok, err
}

func (e *Executor) exprContext(spec *jobState, st runnerapi.StepSpec, status string) workflow.Context {
	fr := spec.frames[st.Frame]
	env := maps.Clone(fr.env)
	if env == nil {
		env = map[string]string{}
	}
	maps.Copy(env, st.Env)
	if st.Frame > 0 {
		return fr.context(spec, env, status)
	}
	github, secrets := maps.Clone(spec.GitHub), maps.Clone(spec.Secrets)
	if github == nil {
		github = map[string]string{}
	}
	if secrets == nil {
		secrets = map[string]string{}
	}
	github["token"] = spec.WorkflowToken
	if _, stored := secrets[workflow.TokenSecret]; !stored {
		secrets[workflow.TokenSecret] = spec.WorkflowToken
	}
	return workflow.Context{GitHub: github, Env: env, Matrix: spec.Matrix, Secrets: secrets, Needs: spec.Needs, NeedsOutputs: spec.NeedsOutputs, Steps: fr.steps,
		Inputs: spec.Inputs, Status: status}
}

var errHoldsSecret = errors.New("the value holds a secret")

func (e *Executor) publicContext(job *jobState, st runnerapi.StepSpec) workflow.Context {
	ctx := e.exprContext(job, st, "success")
	ctx.Secrets = nil
	ctx.Check = func(v string) error {
		if job.masker.Mask(v) != v {
			return errHoldsSecret
		}
		return nil
	}
	return ctx
}

// Neither token is part of it: the per-job one is the runner's, and a Step gets the Workflow token by naming it. The
// values in spec and st are resolved already; resolving them again would run an expression that came from an output.
func (e *Executor) stepEnv(spec *jobState, st runnerapi.StepSpec) (map[string]string, error) {
	env := map[string]string{
		"CI": "true", "CLOUDZILLA_ACTIONS": "true", "GITHUB_WORKSPACE": checkoutDir, "HOME": homeDir,
		"GITHUB_SHA": spec.SHA, "GITHUB_REF": spec.Ref, "GITHUB_REPOSITORY": spec.Repository,
		"GITHUB_REF_NAME": spec.GitHub["ref_name"], "GITHUB_EVENT_NAME": spec.GitHub["event_name"],
		"GITHUB_ACTOR": spec.GitHub["actor"], "GITHUB_RUN_NUMBER": spec.GitHub["run_number"],
		"GITHUB_SERVER_URL": spec.GitHub["server_url"],
	}
	size := 0
	for _, layer := range []map[string]string{spec.frames[st.Frame].env, st.Env} {
		for k, v := range layer {
			if !workflow.ValidEnvName(k) {
				return nil, fmt.Errorf("invalid environment variable name %q", k)
			}
			if size += len(v); size > workflow.MaxEnvBytes {
				return nil, workflow.ErrEnvTooLarge
			}
			env[k] = v
		}
	}
	env["GITHUB_OUTPUT"], env["GITHUB_PATH"] = outputPath(st.Position), pathPath(st.Position)
	if st.Frame > 0 {
		env["GITHUB_ACTION_PATH"] = spec.frames[st.Frame].dir
	}
	return env, nil
}

// Single quotes keep every byte literal, newlines included.
func envFile(env map[string]string) string {
	var b strings.Builder
	for _, k := range slices.Sorted(maps.Keys(env)) {
		b.WriteString("export " + k + "='" + strings.ReplaceAll(env[k], "'", `'\''`) + "'\n")
	}
	return b.String()
}

func shellCommand(shell string) (entrypoint string, args []string, err error) {
	switch shell {
	case "", "sh":
		return "sh", []string{"-e"}, nil
	case "bash":
		return "bash", []string{"--noprofile", "--norc", "-eo", "pipefail"}, nil
	}
	return "", nil, fmt.Errorf("unsupported shell %q", shell)
}

func workdir(rel string) (string, error) {
	if rel == "" {
		return checkoutDir, nil
	}
	clean := path.Clean(rel)
	if path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("working-directory %q must stay inside the workspace", rel)
	}
	return path.Join(checkoutDir, clean), nil
}

// A Step's env file and script travel over stdin and the volume rather than argv, which any local user of the runner
// host can read from ps while the Step runs.
const stepDir = homeDir + "/" + workflow.StepDir

// exec inherits the container's user, limits, network and volume, so args takes no flag that could loosen them.
type stepRun struct {
	envPath, envBody       string
	scriptPath, scriptBody string
	args                   []string
}

const stepWrapper = `env=$1; scr=$2; shift 2; . "$env"; rm -f "$env"; : > "$GITHUB_OUTPUT"; : > "$GITHUB_PATH"; "$@" "$scr"; rc=$?; rm -f "$scr"; exit $rc`

func (e *Executor) stepRun(spec *jobState, st runnerapi.StepSpec, container string) (*stepRun, error) {
	script, err := workflow.Interpolate(st.Run, e.exprContext(spec, st, "success"))
	if err != nil {
		return nil, err
	}
	env, err := e.stepEnv(spec, st)
	if err != nil {
		return nil, err
	}
	dir, err := workflow.Interpolate(st.WorkingDirectory, e.publicContext(spec, st))
	if err != nil {
		return nil, fmt.Errorf("working-directory: %w", err)
	}
	wd, err := workdir(dir)
	if err != nil {
		return nil, err
	}
	entry, shellArgs, err := shellCommand(st.Shell)
	if err != nil {
		return nil, err
	}
	r := &stepRun{
		envPath: fmt.Sprintf("%s/%d.env", stepDir, st.Position), envBody: envFile(env) + pathLine(spec.path),
		scriptPath: fmt.Sprintf("%s/%d.sh", stepDir, st.Position), scriptBody: script,
	}
	r.args = append([]string{"exec", "--workdir=" + wd, "--", container, "sh", "-c", stepWrapper, "sh", r.envPath, r.scriptPath, entry}, shellArgs...)
	return r, nil
}

type notStarted struct{ error }

func (d docker) put(ctx context.Context, container, path, body string) error {
	return d.run(ctx, strings.NewReader(body), "exec", "-i", "--", container, "sh", "-c", `umask 077; mkdir -p "${1%/*}" && cat > "$1"`, "sh", path)
}

func (e *Executor) runStep(ctx context.Context, d docker, spec *jobState, st runnerapi.StepSpec, container string, out io.Writer) error {
	run, err := e.stepRun(spec, st, container)
	if err != nil {
		return &notStarted{err}
	}
	if err := d.put(ctx, container, run.envPath, run.envBody); err != nil {
		return err
	}
	if err := d.put(ctx, container, run.scriptPath, run.scriptBody); err != nil {
		return err
	}
	args := run.args
	fr := spec.frames[st.Frame]
	stepCtx := fr.ctx
	if st.TimeoutMinutes > 0 {
		var cancel context.CancelFunc
		stepCtx, cancel = context.WithTimeout(fr.ctx, e.minutes(st.TimeoutMinutes))
		defer cancel()
	}
	// Not CommandContext: killing the docker CLI would leave the Step's processes running in the container.
	c := d.cmd(context.Background(), args...)
	c.Stdout, c.Stderr = out, out
	if err := c.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	select {
	case err := <-done:
		return exitError(err)
	case <-stepCtx.Done():
		kill, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		// SIGKILL to every process but the container's PID 1, so the Job survives its Step timing out.
		_ = d.run(kill, nil, "exec", "--", container, "sh", "-c", "kill -9 -1")
		_ = c.Process.Kill()
		<-done //nolint:errcheck // the command was just killed, so its error says nothing
		if errors.Is(stepCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
			if err := fr.expired(spec); err != nil {
				return err
			}
			return fmt.Errorf("timed out after %d minutes", st.TimeoutMinutes)
		}
		return stepCtx.Err()
	}
}

func exitError(err error) error {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return fmt.Errorf("exited with code %d", ee.ExitCode())
	}
	return err
}
