package runner

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
)

func stubWrite(t *testing.T, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(os.Getenv("STUB_DIR"), name), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func stubRead(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(os.Getenv("STUB_DIR"), name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func serviceExecutor(t *testing.T) *Executor {
	t.Helper()
	e := newExecutor(&fakeAPI{})
	e.HealthEvery = 5 * time.Millisecond
	e.PrivateImages = filepath.Join(os.Getenv("STUB_DIR"), "private-images")
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	return e
}

func TestServices_ExactArgumentsInBothUserModes(t *testing.T) {
	hostile := runnerapi.ServiceSpec{
		Name: "postgres", Image: "postgres:18", Env: map[string]string{"POSTGRES_PASSWORD": "pg-secret", "EMPTY": "", "A": "#not a comment = x "},
		Health: &runnerapi.ServiceHealth{Cmd: "--privileged", Interval: "2s --cap-add=ALL", Timeout: "3s", StartPeriod: "1s", Retries: 4},
	}
	common := []string{"run", "--detach", "--name=cz-job-7-postgres", "--network-alias=postgres", "--env-file=*",
		wantLabels[0], wantLabels[1],
		"--privileged=false", "--cap-drop=ALL", "--security-opt=no-new-privileges", "--cpus=1", "--memory=1g", "--memory-swap=1g",
		"--pids-limit=512", "--network=cz-job-7"}
	rest := []string{"--health-cmd=--privileged", "--health-interval=2s --cap-add=ALL", "--health-timeout=3s", "--health-start-period=1s",
		"--health-retries=4", "--", "postgres:18"}
	for mode, user := range map[string][]string{
		ServiceUserJob:   {"--user=1000:1000"},
		ServiceUserImage: {"--cap-add=CHOWN", "--cap-add=DAC_OVERRIDE", "--cap-add=FOWNER", "--cap-add=SETGID", "--cap-add=SETUID"},
	} {
		t.Run(mode, func(t *testing.T) {
			calls := stubDocker(t)
			e := serviceExecutor(t)
			e.Limits.ServiceUser = mode
			if err := e.startServices(context.Background(), docker{}, 7, "cz-job-7", []runnerapi.ServiceSpec{hostile}); err != nil {
				t.Fatal(err)
			}
			got := calls()
			if len(got) != 1 {
				t.Fatalf("calls = %q", got)
			}
			envPath := ""
			for i, a := range got[0] {
				if p, ok := strings.CutPrefix(a, "--env-file="); ok {
					envPath, got[0][i] = p, "--env-file=*"
				}
			}
			if want := slices.Concat(common, user, rest); !slices.Equal(got[0], want) {
				t.Errorf("got\n%q\nwant\n%q", got[0], want)
			}
			if body := stubRead(t, "env-cz-job-7-postgres"); body != "A=#not a comment = x \nEMPTY=\nPOSTGRES_PASSWORD=pg-secret\n" {
				t.Errorf("env file = %q", body)
			}
			if mode := stubRead(t, "env-mode"); mode != "-rw-------\n" {
				t.Errorf("env file mode = %q", mode)
			}
			if _, err := os.Stat(envPath); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("env file is still there: %v", err)
			}
		})
	}
}

func TestServices_RefusedBeforeAnythingStarts(t *testing.T) {
	ok := runnerapi.ServiceSpec{Name: "db", Image: "postgres:18"}
	for name, tt := range map[string]struct {
		bad  runnerapi.ServiceSpec
		says string
	}{
		"image not allowed": {runnerapi.ServiceSpec{Name: "x", Image: "evil/miner"}, "allowed_images"},
		"image as a flag":   {runnerapi.ServiceSpec{Name: "x", Image: "--privileged"}, "not a valid image"},
		"name with a space": {runnerapi.ServiceSpec{Name: "x --privileged", Image: "postgres:18"}, "not a valid host name"},
		"empty name":        {runnerapi.ServiceSpec{Image: "postgres:18"}, "not a valid host name"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := stubDocker(t)
			e := serviceExecutor(t)
			e.Config.AllowedImages = []string{"postgres:*"}
			err := e.startServices(context.Background(), docker{}, 7, "n", []runnerapi.ServiceSpec{ok, tt.bad})
			if err == nil || !strings.Contains(err.Error(), tt.says) {
				t.Errorf("err = %v", err)
			}
			if got := calls(); len(got) != 0 {
				t.Errorf("docker was called: %q", got)
			}
		})
	}
}

func TestServices_EnvThatTheFileCannotHoldNamesTheVariableOnly(t *testing.T) {
	for _, v := range []string{"hunter2\nLD_PRELOAD=x", "hunter2\r", "hunter2\x00"} {
		if _, err := dockerEnvFile(map[string]string{"KEY": v}); err == nil || !strings.Contains(err.Error(), "KEY") || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%q: err = %v", v, err)
		}
	}
	if _, err := dockerEnvFile(map[string]string{"A B": "x"}); err == nil {
		t.Error("a bad name was accepted")
	}
}

func TestServices_AwaitHealth(t *testing.T) {
	services := []runnerapi.ServiceSpec{{Name: "a", Image: "x"}, {Name: "b", Image: "x"}}
	for name, tt := range map[string]struct {
		state, slow, reason string
	}{
		"no health check":        {"running 0 none", "", ""},
		"healthy after a while":  {"running 0 healthy", "3", ""},
		"exited":                 {"exited 3 none", "", "exited with code 3"},
		"unhealthy":              {"running 0 unhealthy", "", "is unhealthy"},
		"starting for too long":  {"running 0 starting", "", "was not healthy after 60ms"},
		"exited after a restart": {"exited 0 starting", "2", "exited with code 0"},
	} {
		t.Run(name, func(t *testing.T) {
			stubDocker(t)
			stubWrite(t, "state-cz-job-7-b", tt.state+"\n")
			if tt.slow != "" {
				stubWrite(t, "slow", tt.slow)
			}
			e := serviceExecutor(t)
			if tt.state == "running 0 starting" {
				e.HealthWait = 60 * time.Millisecond
			}
			err := e.awaitServices(context.Background(), docker{}, 7, services)
			if tt.reason == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var se *ServiceError
			if !errors.As(err, &se) || se.Service != "b" || se.Reason != tt.reason {
				t.Fatalf("err = %v", err)
			}
			if se.Logs != "log of cz-job-7-b\nand its stderr\n" || strings.Contains(se.Error(), "log of") {
				t.Errorf("logs = %q, message = %q", se.Logs, se)
			}
		})
	}
}

func TestServices_AwaitStopsWithTheJobAndAsksForFiftyLines(t *testing.T) {
	calls := stubDocker(t)
	stubWrite(t, "state-cz-job-7-a", "running 0 starting\n")
	e := serviceExecutor(t)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := e.awaitServices(ctx, docker{}, 7, []runnerapi.ServiceSpec{{Name: "a"}}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("stopped after %v", d)
	}
	stubWrite(t, "state-cz-job-7-a", "exited 1 none\n")
	_ = e.awaitServices(context.Background(), docker{}, 7, []runnerapi.ServiceSpec{{Name: "a"}})
	last := calls()
	if got := strings.Join(last[len(last)-1], " "); got != "logs --tail=50 -- cz-job-7-a" {
		t.Errorf("last call = %q", got)
	}
}

func TestServices_PrivatePull(t *testing.T) {
	calls := stubDocker(t)
	e := serviceExecutor(t)
	operator := os.Getenv("DOCKER_CONFIG")
	const theirs = `{"auths":{"ghcr.io":{"auth":"operator"}},"credsStore":"desktop","currentContext":"remote"}`
	if err := os.WriteFile(filepath.Join(operator, "config.json"), []byte(theirs), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(operator, "contexts"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DOCKER_AUTH_CONFIG", "operator-auth")
	spec := runnerapi.ServiceSpec{Name: "db", Image: "ghcr.io/acme/db:1", Credentials: &runnerapi.ServiceCredentials{Username: "bot", Password: "pull-secret"}}
	if err := e.startServices(context.Background(), docker{}, 7, "cz-job-7", []runnerapi.ServiceSpec{spec}); err != nil {
		t.Fatal(err)
	}

	auth := base64.StdEncoding.EncodeToString([]byte("bot:pull-secret"))
	if got, want := stubRead(t, "pull-config"), `{"auths":{"ghcr.io":{"auth":"`+auth+`"}},"currentContext":"remote"}`; got != want {
		t.Errorf("pull config = %s, want %s", got, want)
	}
	if ls := stubRead(t, "pull-dir"); !strings.Contains(ls, "contexts -> "+operator) || !strings.Contains(ls, "-rw-------") {
		t.Errorf("pull dir:\n%s", ls)
	}
	if got := stubRead(t, "pull-env"); got != "" {
		t.Errorf("the operator's DOCKER_AUTH_CONFIG reached the pull: %q", got)
	}
	if got := stubRead(t, "recorded-at-pull"); got != "7 ghcr.io/acme/db:1\n" {
		t.Errorf("record at the pull = %q", got)
	}
	for _, c := range calls() {
		for _, a := range c {
			if strings.Contains(a, "pull-secret") || strings.Contains(a, auth) {
				t.Errorf("a credential is in an argument: %q", c)
			}
			if dir, ok := strings.CutPrefix(a, "--config="); ok {
				if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("the pull config is still there: %v", err)
				}
			}
		}
	}
	entries, _ := os.ReadDir(operator)
	if b, _ := os.ReadFile(filepath.Join(operator, "config.json")); string(b) != theirs || len(entries) != 2 {
		t.Errorf("the operator's config changed: %s with %d entries", b, len(entries))
	}

	if err := e.removeJob(context.Background(), docker{}, 7); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(calls(), func(c call) bool { return strings.Join(c, " ") == "image rm -- ghcr.io/acme/db:1" }) {
		t.Errorf("the private image was kept: %q", calls())
	}
	if got := stubRead(t, "private-images"); got != "" {
		t.Errorf("record after the Job = %q", got)
	}
}

func TestServices_PrivatePullOfATagTheHostHad(t *testing.T) {
	cred := runnerapi.ServiceCredentials{Username: "u", Password: "p"}
	for name, tt := range map[string]struct {
		image, pulled string
		others        string
		removed       bool
		left          string
	}{
		"same image":             {"acme/db", "sha256:old", "", false, ""},
		"the pull moved the tag": {"acme/db", "sha256:new", "", true, ""},
		"the pull failed":        {"acme/STUBFAIL", "", "", false, ""},
		"held by another Job":    {"acme/db", "sha256:new", "6 acme/db\n", false, "6 acme/db\n7 acme/db sha256:old\n"},
		"another image's record": {"acme/db", "sha256:new", "6 acme/other\n", true, "6 acme/other\n"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := stubDocker(t)
			e := serviceExecutor(t)
			stubWrite(t, "has-image", "sha256:old\n")
			stubWrite(t, "pulled", tt.pulled+"\n")
			stubWrite(t, "private-images", tt.others)
			if err := e.pullPrivate(context.Background(), docker{}, 7, tt.image, cred); (err != nil) != (tt.pulled == "") {
				t.Fatal(err)
			}
			if err := e.removeJob(context.Background(), docker{}, 7); err != nil {
				t.Fatal(err)
			}
			if got := slices.ContainsFunc(calls(), func(c call) bool { return c[0] == "image" && c[1] == "rm" }); got != tt.removed {
				t.Errorf("removed = %v, want %v", got, tt.removed)
			}
			if left := stubRead(t, "private-images"); left != tt.left {
				t.Errorf("records left = %q, want %q", left, tt.left)
			}
		})
	}
}

func TestServices_PrivatePullRefusals(t *testing.T) {
	cred := runnerapi.ServiceCredentials{Username: "u", Password: "p"}
	for name, tt := range map[string]struct {
		cred  runnerapi.ServiceCredentials
		image string
		setup func(t *testing.T, e *Executor)
		says  string
	}{
		"empty password":      {runnerapi.ServiceCredentials{Username: "u"}, "a/b", nil, "gets no secrets"},
		"empty username":      {runnerapi.ServiceCredentials{Password: "p"}, "a/b", nil, "gets no secrets"},
		"no record file":      {cred, "a/b", func(_ *testing.T, e *Executor) { e.PrivateImages = "" }, "record the private image"},
		"docker is not ready": {cred, "a/b", func(t *testing.T, _ *Executor) { stubWrite(t, "image-error", "") }, "daemon is busy"},
		"registry refuses":    {cred, "a/STUBFAIL", nil, "denied"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := stubDocker(t)
			e := serviceExecutor(t)
			if tt.setup != nil {
				tt.setup(t, e)
			}
			if err := e.pullPrivate(context.Background(), docker{}, 7, tt.image, tt.cred); err == nil || !strings.Contains(err.Error(), tt.says) {
				t.Errorf("err = %v", err)
			}
			for _, c := range calls() {
				if tt.says != "denied" && strings.HasPrefix(c[0], "--config=") {
					t.Errorf("pulled anyway: %q", c)
				}
			}
		})
	}
}

func TestRegistryOf(t *testing.T) {
	for image, want := range map[string]string{
		"postgres": dockerHubAuth, "acme/db:1": dockerHubAuth, "docker.io/acme/db": dockerHubAuth, "ghcr.io/acme/db": "ghcr.io",
		"localhost/db": "localhost", "localhost:5000/db": "localhost:5000", "registry:5000/a/b@sha256:0": "registry:5000",
	} {
		if got := registryOf(image); got != want {
			t.Errorf("%s = %s, want %s", image, got, want)
		}
	}
}

func TestExecute_CleanupRemovesServicesHoweverTheJobEnds(t *testing.T) {
	for name, tt := range map[string]struct {
		step string
		run  func(e *Executor) (context.Context, context.CancelFunc)
	}{
		"success": {"true", nil},
		"failure": {"STUBFAIL", nil},
		"timeout": {"STUBHANG", func(e *Executor) (context.Context, context.CancelFunc) {
			e.Minute = 100 * time.Millisecond
			return context.WithCancel(context.Background())
		}},
		"runner stopped": {"STUBHANG", func(*Executor) (context.Context, context.CancelFunc) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			hanging := filepath.Join(os.Getenv("STUB_DIR"), "hanging")
			go func() {
				for ctx.Err() == nil {
					if _, err := os.Stat(hanging); err == nil {
						cancel()
					}
					time.Sleep(5 * time.Millisecond)
				}
			}()
			return ctx, cancel
		}},
	} {
		t.Run(name, func(t *testing.T) {
			calls := stubDocker(t)
			stubWrite(t, "list-ps", "cz-job-7\ncz-job-7-db\ncz-job-71-db\n")
			e := serviceExecutor(t)
			stubWrite(t, "has-image", "sha256:a\n")
			stubWrite(t, "private-images", "7 acme/db\n8 acme/other\n")
			ctx, cancel := context.WithCancel(context.Background())
			if tt.run != nil {
				cancel()
				ctx, cancel = tt.run(e)
			}
			defer cancel()
			spec := jobSpec(runnerapi.StepSpec{Run: tt.step})
			if name == "timeout" {
				spec.TimeoutMinutes = 5
			}
			e.Execute(ctx, spec)
			var got []string
			for _, c := range calls() {
				if c[0] == "rm" || len(c) > 1 && c[1] == "rm" {
					got = append(got, strings.Join(c, " "))
				}
			}
			want := []string{"rm -f -v cz-job-7", "rm -f -v cz-job-7-db", "volume rm -f cz-job-7", "network rm cz-job-7", "image rm -- acme/db"}
			if !slices.Equal(got, want) {
				t.Errorf("cleanup = %q, want %q", got, want)
			}
			if left := stubRead(t, "private-images"); left != "8 acme/other\n" {
				t.Errorf("records left = %q", left)
			}
		})
	}
}

func TestSweep_SparesTheHeldJobsServicesAndImages(t *testing.T) {
	calls := stubDocker(t)
	stubWrite(t, "list-ps", "cz-job-1\ncz-job-1-db\ncz-job-12\ncz-job-12-db\n")
	stubWrite(t, "has-image", "sha256:a\n")
	stubWrite(t, "private-images", "1 acme/held\n12 acme/dead\n13 --bad\n14")
	e := serviceExecutor(t)
	e.held.Store(1)
	e.Sweep(context.Background())
	var got []string
	for _, c := range calls() {
		if c[0] == "rm" || c[0] == "image" && c[1] == "rm" {
			got = append(got, strings.Join(c, " "))
		}
	}
	if want := []string{"rm -f -v cz-job-12", "rm -f -v cz-job-12-db", "image rm -- acme/dead"}; !slices.Equal(got, want) {
		t.Errorf("removed %q, want %q", got, want)
	}
	if left := stubRead(t, "private-images"); left != "1 acme/held\n" {
		t.Errorf("records left = %q", left)
	}

	stubWrite(t, "image-error", "")
	e.held.Store(0)
	e.Sweep(context.Background())
	if left := stubRead(t, "private-images"); left != "1 acme/held\n" {
		t.Errorf("a failed removal dropped the record: %q", left)
	}
}

func TestLimits_ServiceFlags(t *testing.T) {
	for _, tune := range []func(*Limits){
		func(l *Limits) { l.ServiceUser = "root" }, func(l *Limits) { l.ServiceUser = "" },
		func(l *Limits) { l.ServiceCPUs = "" }, func(l *Limits) { l.ServiceMemory = "" },
	} {
		l := DefaultLimits()
		tune(&l)
		if l.Validate() == nil {
			t.Errorf("%+v accepted", l)
		}
	}
}

func servicesSpec(steps ...runnerapi.StepSpec) *runnerapi.JobSpec {
	spec := jobSpec(steps...)
	spec.Secrets = map[string]string{"PG": "hunter2", "OUT": "cz-job-7"}
	spec.Services = []runnerapi.ServiceSpec{
		{Name: "postgres", Image: "postgres:18", Env: map[string]string{"POSTGRES_PASSWORD": "${{ secrets.PG }}"}, Health: &runnerapi.ServiceHealth{Cmd: "pg_isready"}},
		{Name: "redis", Image: "redis:8"},
	}
	return spec
}

func TestExecute_AJobWithServices(t *testing.T) {
	calls := stubDocker(t)
	stubWrite(t, "list-ps", "cz-job-7\ncz-job-7-postgres\ncz-job-7-redis\n")
	e := serviceExecutor(t)
	e.Execute(context.Background(), servicesSpec(runnerapi.StepSpec{Run: "true"}))
	api := e.API.(*fakeAPI)
	if api.result != "success" {
		t.Fatalf("result = %q %q", api.result, api.message)
	}
	var got []string
	for _, c := range calls() {
		for _, a := range c {
			if strings.Contains(a, "hunter2") {
				t.Errorf("a secret is in docker's arguments: %q", c)
			}
		}
		switch {
		case c[0] == "run":
			got = append(got, "run "+c[3]+" "+c[len(c)-1])
		case c[0] == "network", c[0] == "volume":
			got = append(got, c[0]+" "+c[1])
		case c[0] == "exec" && (c.has("-i") || strings.HasSuffix(c[len(c)-1], ".path")):
		default:
			got = append(got, c[0])
		}
	}
	want := []string{"network create", "volume create", "run --network-alias=postgres postgres:18", "run --network-alias=redis redis:8",
		"create", "cp", "start", "inspect", "inspect", "exec", "ps", "rm", "rm", "rm", "volume rm", "network rm"}
	if !slices.Equal(got, want) {
		t.Errorf("order =\n%q\nwant\n%q", got, want)
	}
	if env := stubRead(t, "env-cz-job-7-postgres"); env != "POSTGRES_PASSWORD=hunter2\n" {
		t.Errorf("env = %q", env)
	}
	if log := api.postedText(-1); log != "" {
		t.Errorf("a passing job shows its services' output: %q", log)
	}
}

func TestExecute_ServiceOutputIsMaskedWhenAStepFails(t *testing.T) {
	stubDocker(t)
	e := serviceExecutor(t)
	e.Execute(context.Background(), servicesSpec(runnerapi.StepSpec{Run: "STUBFAIL"}))
	want := "Last 100 lines of service \"postgres\":\nlog of ***-postgres\nand its stderr\nLast 100 lines of service \"redis\":\nlog of ***-redis\nand its stderr\n"
	if got := e.API.(*fakeAPI).postedText(-1); got != want {
		t.Errorf("log = %q", got)
	}
}

func TestExecute_AnUnhealthyServiceFailsTheJobBeforeAnyStep(t *testing.T) {
	calls := stubDocker(t)
	stubWrite(t, "state-cz-job-7-redis", "exited 1 none\n")
	e := serviceExecutor(t)
	e.Execute(context.Background(), servicesSpec(runnerapi.StepSpec{Run: "true"}))
	api := e.API.(*fakeAPI)
	if api.result != "failure" || api.message != `service "redis" exited with code 1` {
		t.Errorf("result = %q %q", api.result, api.message)
	}
	if got := api.postedText(-1); got != "Last 50 lines of service \"redis\":\nlog of ***-redis\nand its stderr\n" {
		t.Errorf("log = %q", got)
	}
	if ex := execs(calls()); len(ex) != 0 {
		t.Errorf("a step ran: %q", ex)
	}
}

func TestExecute_EmptyServiceCredentialsMentionForkRuns(t *testing.T) {
	stubDocker(t)
	e := serviceExecutor(t)
	spec := servicesSpec(runnerapi.StepSpec{Run: "true"})
	spec.Secrets = nil
	spec.Services[1].Credentials = &runnerapi.ServiceCredentials{Username: "u", Password: "${{ secrets.REG }}"}
	e.Execute(context.Background(), spec)
	if api := e.API.(*fakeAPI); api.result != "failure" || api.message != `service "redis": credentials are empty (a fork pull request's Run gets no secrets)` {
		t.Errorf("result = %q %q", api.result, api.message)
	}
}

func TestExecute_TheFailureMessageIsMasked(t *testing.T) {
	stubDocker(t)
	e := serviceExecutor(t)
	spec := servicesSpec(runnerapi.StepSpec{Run: "true"})
	spec.Services[0].Name = "hunter2 "
	e.Execute(context.Background(), spec)
	if api := e.API.(*fakeAPI); api.result != "failure" || strings.Contains(api.message, "hunter2") {
		t.Errorf("result = %q %q", api.result, api.message)
	}
}
