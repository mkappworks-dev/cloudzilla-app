package seed

import (
	"errors"
	"fmt"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

const ciWorkflowPath = ".cloudzilla/workflows/ci.yml"

// ciWorkflow has no pull_request trigger: the seed creates pull requests through PullService, which would start their
// Runs in a background goroutine that can outlive the seed. Runs are dispatched on the pull request branches instead,
// and the Checks tab finds them by head commit.
const ciWorkflow = `name: CI
on:
  push:
    branches: [main]
  workflow_dispatch:
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - name: Install dependencies
        run: make deps
      - name: Build
        run: make build
  test:
    runs-on: ubuntu-latest
    needs: build
    steps:
      - name: Lint
        run: make lint
      - name: Run tests
        run: make test
`

const seedRunnerLabel = "ubuntu-latest"

// seedActions gives one of the admin's repositories finished Runs: passed and failed on main, one per unmerged pull
// request branch, and a cancelled one. A repository-scoped runner plays them through CIRunnerService, as cz-runner would.
func (s *seeder) seedActions() error {
	admin := s.people[0]
	r := s.ciRepo(admin)
	if r == nil || !s.svcs.WorkflowRun.Enabled() {
		return nil
	}
	regToken, err := s.svcs.CIRunner.CreateRegistrationToken(s.ctx, r.Repository, admin.ID)
	if err != nil {
		return err
	}
	runner, _, err := s.svcs.CIRunner.Register(s.ctx, regToken, "seed-runner", []string{seedRunnerLabel}, "seed")
	if err != nil {
		return err
	}

	type planned struct {
		ref     string
		outcome model.CIStatus
	}
	plan := []planned{{"main", model.CIStatusSuccess}, {"main", model.CIStatusFailure}}
	for _, f := range unmergedFeatures(r) {
		outcome := model.CIStatusSuccess
		if len(plan)%3 == 0 {
			outcome = model.CIStatusFailure
		}
		plan = append(plan, planned{f.Branch, outcome})
	}
	plan = append(plan, planned{"main", model.CIStatusCancelled}, planned{"main", model.CIStatusSuccess})

	for _, p := range plan {
		run, err := s.svcs.WorkflowRun.Dispatch(s.ctx, r.Repository, admin.ID, ciWorkflowPath, p.ref)
		if err != nil {
			return fmt.Errorf("dispatch on %s: %w", p.ref, err)
		}
		if p.outcome == model.CIStatusCancelled {
			err = s.svcs.WorkflowRun.Cancel(s.ctx, r.Repository, run.Number, admin.ID)
		} else {
			err = s.playRun(runner, run.ID, p.outcome)
		}
		if err != nil {
			return fmt.Errorf("run #%d on %s: %w", run.Number, p.ref, err)
		}
		s.report.Runs++
	}
	return nil
}

// ciRepo is the admin's repository with the most unmerged pull requests, so its Checks tabs have Runs to show. Every
// repository the admin owns carries the workflow file; only this one gets Runs.
func (s *seeder) ciRepo(admin *person) *seedRepo {
	var best *seedRepo
	for _, r := range s.repos {
		if containsPerson(r.owners, admin) && (best == nil || len(unmergedFeatures(r)) > len(unmergedFeatures(best))) {
			best = r
		}
	}
	return best
}

// unmergedFeatures are the branches whose pull request stays open or closed. pr.State can't tell: the seed closes
// pull requests after creating them, so the in-memory copy still reads open.
func unmergedFeatures(r *seedRepo) []featureResult {
	var out []featureResult
	for _, f := range r.history.Features {
		if !f.Merge {
			out = append(out, f)
		}
	}
	return out
}

// playRun claims and finishes each Job of run in turn. A failing Run fails its test Job's last Step.
func (s *seeder) playRun(runner *model.CIRunner, runID int64, outcome model.CIStatus) error {
	for {
		spec, err := s.svcs.CIRunner.Claim(s.ctx, runner, nil)
		if err != nil || spec == nil {
			return err
		}
		if spec.RunID != runID {
			return fmt.Errorf("claimed job %d of run %d, want run %d", spec.JobID, spec.RunID, runID)
		}
		result := model.CIStatusSuccess
		if outcome == model.CIStatusFailure && strings.HasPrefix(spec.Name, "test") {
			result = model.CIStatusFailure
		}
		if err := s.playJob(runner, spec, result); err != nil {
			return err
		}
	}
}

func (s *seeder) playJob(runner *model.CIRunner, spec *runnerapi.JobSpec, result model.CIStatus) error {
	tok, err := s.svcs.CIRunner.VerifyJobToken(s.ctx, spec.Token)
	if err != nil {
		return err
	}
	for i, st := range spec.Steps {
		stepResult := model.CIStatusSuccess
		if result == model.CIStatusFailure && i == len(spec.Steps)-1 {
			stepResult = model.CIStatusFailure
		}
		if err := s.svcs.CIRunner.SetStep(s.ctx, runner, spec.JobID, st.Position, model.CIStatusRunning); err != nil {
			return err
		}
		// Without an object store (the seed tests) the Runs still get their states, only without logs.
		if _, err := s.svcs.WorkflowLog.AppendLog(s.ctx, tok, st.Position, i, []byte(seedStepLog(st, stepResult))); err != nil &&
			!errors.Is(err, service.ErrStorageUnconfigured) {
			return err
		}
		if err := s.svcs.CIRunner.SetStep(s.ctx, runner, spec.JobID, st.Position, stepResult); err != nil {
			return err
		}
	}
	msg := ""
	if result == model.CIStatusFailure {
		msg = "Process completed with exit code 2."
	}
	return s.svcs.CIRunner.Finish(s.ctx, runner, spec.JobID, result, msg)
}

func seedStepLog(st runnerapi.StepSpec, result model.CIStatus) string {
	var b strings.Builder
	fmt.Fprintf(&b, "$ %s\n", strings.TrimSpace(st.Run))
	switch {
	case strings.Contains(st.Run, "deps"):
		b.WriteString("Resolving dependencies...\nDownloaded 42 modules in 3.1s\n")
	case strings.Contains(st.Run, "build"):
		b.WriteString("Compiling 128 files\nBuild finished in 8.4s\n")
	case strings.Contains(st.Run, "lint"):
		b.WriteString("Checked 128 files, 0 issues\n")
	case result == model.CIStatusFailure:
		b.WriteString("ok   ./internal/config   0.21s\nok   ./internal/store    1.87s\n--- FAIL: TestRetryBackoff (0.04s)\n" +
			"    retry_test.go:41: backoff = 400ms, want 200ms\nFAIL ./internal/retry  0.09s\n")
	default:
		b.WriteString("ok   ./internal/config   0.21s\nok   ./internal/store    1.87s\nok   ./internal/retry    0.09s\n")
	}
	return b.String()
}
