package runner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
)

const (
	serviceHealthWait = 5 * time.Minute
	serviceErrorLines = 50
	serviceStepLines  = 100
	// Applies to a tail of any number of lines, since one line has no limit of its own.
	serviceLogBytes = 64 << 10
)

var serviceNameRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,63}$`)

// ServiceError keeps the service's output apart from the message, because only the Job's log is masked.
type ServiceError struct {
	Service string
	Reason  string
	Logs    string
}

func (e *ServiceError) Error() string { return fmt.Sprintf("service %q %s", e.Service, e.Reason) }

func serviceContainer(jobID int64, name string) string {
	return fmt.Sprintf("%s%d-%s", jobPrefix, jobID, name)
}

// startServices expects env and credentials with their expressions resolved. What it leaves behind on an error is
// removed by removeJob, like everything else of the Job.
func (e *Executor) startServices(ctx context.Context, d docker, jobID int64, network string, services []runnerapi.ServiceSpec) error {
	for _, s := range services {
		if !serviceNameRe.MatchString(s.Name) {
			return fmt.Errorf("service name %q is not a valid host name", s.Name)
		}
		if err := e.Config.checkImage(s.Image); err != nil {
			return fmt.Errorf("service %q: %w", s.Name, err)
		}
	}
	for _, s := range services {
		if err := e.startService(ctx, d, jobID, network, s); err != nil {
			return fmt.Errorf("service %q: %w", s.Name, err)
		}
	}
	return nil
}

func (e *Executor) startService(ctx context.Context, d docker, jobID int64, network string, s runnerapi.ServiceSpec) error {
	body, err := dockerEnvFile(s.Env)
	if err != nil {
		return err
	}
	if s.Credentials != nil {
		if err := e.pullPrivate(ctx, d, jobID, s.Image, *s.Credentials); err != nil {
			return err
		}
	}
	// MkdirTemp makes the directory 0700.
	dir, err := os.MkdirTemp("", "cz-runner-service-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	env := filepath.Join(dir, "env")
	if err := os.WriteFile(env, []byte(body), 0o600); err != nil {
		return err
	}
	args := append([]string{"run", "--detach", "--name=" + serviceContainer(jobID, s.Name), "--network-alias=" + s.Name, "--env-file=" + env},
		e.labels(jobID)...)
	args = append(args, e.Limits.serviceHardening(network)...)
	args = append(args, healthFlags(s.Health)...)
	return d.run(ctx, nil, append(args, "--", s.Image)...)
}

// resolveServices fills in the expressions, which only the runner can.
func resolveServices(services []runnerapi.ServiceSpec, ctx workflow.Context) ([]runnerapi.ServiceSpec, error) {
	out := slices.Clone(services)
	size := 0
	for i, s := range services {
		env := make(map[string]string, len(s.Env))
		for k, v := range s.Env {
			var err error
			if env[k], err = workflow.Interpolate(v, ctx); err != nil {
				return nil, fmt.Errorf("service %q: env %s: %w", s.Name, k, err)
			}
			if size += len(env[k]); size > maxEnvBytes {
				return nil, errEnvTooLarge
			}
		}
		out[i].Env = env
		if s.Credentials == nil {
			continue
		}
		user, err := workflow.Interpolate(s.Credentials.Username, ctx)
		if err != nil {
			return nil, fmt.Errorf("service %q: username: %w", s.Name, err)
		}
		password, err := workflow.Interpolate(s.Credentials.Password, ctx)
		if err != nil {
			return nil, fmt.Errorf("service %q: password: %w", s.Name, err)
		}
		out[i].Credentials = &runnerapi.ServiceCredentials{Username: user, Password: password}
	}
	return out, nil
}

func writeServiceLog(w io.Writer, service string, lines int, log string) {
	if log == "" {
		_, _ = fmt.Fprintf(w, "Service %q wrote no output\n", service)
		return
	}
	_, _ = fmt.Fprintf(w, "Last %d lines of service %q:\n%s\n", lines, service, strings.TrimRight(log, "\n"))
}

func healthFlags(h *runnerapi.ServiceHealth) []string {
	if h == nil {
		return nil
	}
	var out []string
	for _, f := range []struct{ flag, value string }{
		{"--health-cmd=", h.Cmd}, {"--health-interval=", h.Interval}, {"--health-timeout=", h.Timeout}, {"--health-start-period=", h.StartPeriod},
	} {
		if f.value != "" {
			out = append(out, f.flag+f.value)
		}
	}
	if h.Retries > 0 {
		out = append(out, "--health-retries="+strconv.Itoa(h.Retries))
	}
	return out
}

// Docker reads the file line by line and has no quoting, so a value with a line break would become another variable.
func dockerEnvFile(env map[string]string) (string, error) {
	var b strings.Builder
	for _, k := range slices.Sorted(maps.Keys(env)) {
		if !envKeyRe.MatchString(k) {
			return "", fmt.Errorf("invalid environment variable name %q", k)
		}
		if strings.ContainsAny(env[k], "\n\r\x00") {
			return "", fmt.Errorf("env %s: a service's value can't contain a line break", k)
		}
		b.WriteString(k + "=" + env[k] + "\n")
	}
	return b.String(), nil
}

const serviceStateFormat = `{{.State.Status}} {{.State.ExitCode}} {{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}`

// awaitServices returns once every service is healthy, or running if it has no health check. A service that stops or
// turns unhealthy is a *ServiceError.
func (e *Executor) awaitServices(ctx context.Context, d docker, jobID int64, services []runnerapi.ServiceSpec) error {
	limit, every := e.HealthWait, e.HealthEvery
	if limit == 0 {
		limit = serviceHealthWait
	}
	if every == 0 {
		every = time.Second
	}
	deadline := time.Now().Add(limit)
	for _, s := range services {
		for {
			ready, reason, err := d.serviceState(ctx, serviceContainer(jobID, s.Name))
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				return fmt.Errorf("service %q: %w", s.Name, err)
			}
			if ready {
				break
			}
			if reason == "" && time.Now().After(deadline) {
				reason = fmt.Sprintf("was not healthy after %s", limit)
			}
			if reason != "" {
				return &ServiceError{Service: s.Name, Reason: reason, Logs: d.tail(ctx, serviceContainer(jobID, s.Name), serviceErrorLines)}
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(every):
			}
		}
	}
	return nil
}

func (d docker) serviceState(ctx context.Context, container string) (ready bool, reason string, err error) {
	out, err := d.output(ctx, "inspect", "--type=container", "--format="+serviceStateFormat, "--", container)
	if err != nil {
		return false, "", err
	}
	f := strings.Fields(out)
	if len(f) != 3 {
		return false, "", fmt.Errorf("unexpected container state %q", strings.TrimSpace(out))
	}
	status, code, health := f[0], f[1], f[2]
	switch {
	case status == "exited" || status == "dead":
		return false, "exited with code " + code, nil
	case health == "unhealthy":
		return false, "is unhealthy", nil
	}
	return status == "running" && (health == "healthy" || health == "none"), "", nil
}

// tail is the container's last lines of output, both streams, "" if they can't be read.
func (d docker) tail(ctx context.Context, container string, lines int) string {
	out, err := d.cmd(ctx, "logs", "--tail="+strconv.Itoa(lines), "--", container).CombinedOutput()
	if err != nil {
		return ""
	}
	return lastLines(out, serviceLogBytes)
}

// removeJob takes everything the Job made. Containers are found by label, so one whose start was cut short goes too.
func (e *Executor) removeJob(ctx context.Context, d docker, jobID int64) error {
	name := fmt.Sprintf("%s%d", jobPrefix, jobID)
	containers := []string{name}
	out, listErr := d.output(ctx, "ps", "-a", e.ownFilter(), fmt.Sprintf("--filter=label=%s=%d", labelJob, jobID), "--format={{.Names}}")
	for c := range strings.FieldsSeq(out) {
		if strings.HasPrefix(c, name+"-") {
			containers = append(containers, c)
		}
	}
	for _, c := range containers {
		_ = d.run(ctx, nil, "rm", "-f", "-v", c)
	}
	_ = d.run(ctx, nil, "volume", "rm", "-f", name)
	_ = d.run(ctx, nil, "network", "rm", name)
	return errors.Join(listErr, e.removePrivateImages(ctx, d, func(job int64) bool { return job == jobID }))
}
