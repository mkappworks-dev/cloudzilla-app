package runner

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

const (
	labelRunner = "cz.runner"
	labelJob    = "cz.job"
	jobPrefix   = "cz-job-"
)

func (e *Executor) labels(jobID int64, rest ...string) []string {
	return append([]string{fmt.Sprintf("--label=%s=%s", labelRunner, e.Config.Owner()), fmt.Sprintf("--label=%s=%d", labelJob, jobID)}, rest...)
}

func (e *Executor) ownFilter() string {
	return "--filter=label=" + labelRunner + "=" + e.Config.Owner()
}

// Sweep removes what a kill -9 or a crash left. Two runners sharing one config on one host would sweep each other's
// Jobs, so don't.
func (e *Executor) Sweep(ctx context.Context) {
	d := docker{bin: e.Docker}
	filter := e.ownFilter()
	for _, k := range []struct {
		list   []string
		remove []string
	}{
		{[]string{"ps", "-a", filter, "--format={{.Names}}"}, []string{"rm", "-f", "-v"}},
		{[]string{"volume", "ls", filter, "--format={{.Name}}"}, []string{"volume", "rm", "-f"}},
		{[]string{"network", "ls", filter, "--format={{.Name}}"}, []string{"network", "rm"}},
	} {
		out, err := d.output(ctx, k.list...)
		if err != nil {
			slog.Warn("sweep: list failed", "error", err)
			continue
		}
		for name := range strings.FieldsSeq(out) {
			// The prefix check keeps a stray label on something else from being removed, or read as a flag.
			if !strings.HasPrefix(name, jobPrefix) || e.holds(name) {
				continue
			}
			if err := d.run(ctx, nil, append(k.remove[:len(k.remove):len(k.remove)], name)...); err != nil {
				slog.Warn("sweep: remove failed", "name", name, "error", err)
				continue
			}
			slog.Info("removed a leftover job resource", "name", name, "kind", k.remove[0])
		}
	}
	if err := e.removePrivateImages(ctx, d, func(job int64) bool { return job != e.held.Load() }); err != nil {
		slog.Warn("sweep: remove private images failed", "error", err)
	}
}

// holds is asked after the listing, so a Job claimed while the sweep runs keeps what it has just made.
func (e *Executor) holds(name string) bool {
	job := fmt.Sprintf("%s%d", jobPrefix, e.held.Load())
	return name == job || strings.HasPrefix(name, job+"-")
}

func (e *Executor) SweepEvery(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			e.Sweep(ctx)
		}
	}
}
