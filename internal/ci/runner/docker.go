package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
)

// Set by runner flags and never by a workflow.
type Limits struct {
	CPUs   string
	Memory string
	PIDs   int
	// The uid:gid every container runs as; it must not be root.
	User string
	// ServiceUser is ServiceUserJob or ServiceUserImage.
	ServiceUser   string
	ServiceCPUs   string
	ServiceMemory string
}

const (
	ServiceUserJob   = "job"
	ServiceUserImage = "image"
)

func DefaultLimits() Limits {
	return Limits{CPUs: "2", Memory: "4g", PIDs: 512, User: "1000:1000", ServiceUser: ServiceUserJob, ServiceCPUs: "1", ServiceMemory: "1g"}
}

func (l Limits) Validate() error {
	uid, _, _ := strings.Cut(l.User, ":")
	if uid == "" || uid == "0" || uid == "root" {
		return errors.New("user must be a non-root uid[:gid]")
	}
	if l.CPUs == "" || l.Memory == "" || l.PIDs < 1 {
		return errors.New("cpus, memory and pids-limit must all be set")
	}
	if l.ServiceUser != ServiceUserJob && l.ServiceUser != ServiceUserImage {
		return fmt.Errorf("service-user must be %s or %s", ServiceUserJob, ServiceUserImage)
	}
	if l.ServiceCPUs == "" || l.ServiceMemory == "" {
		return errors.New("service-cpus and service-memory must be set")
	}
	return nil
}

// The Job's network and workspace volume are the only things a container gets. Nothing a workflow says reaches this
// function, so none of it can be loosened.
func (l Limits) hardening(network, volume string) []string {
	return append(l.confine(network, l.CPUs, l.Memory), "--user="+l.User, "--volume="+volume+":"+workspaceDir)
}

// What an image needs to prepare its data directory as root and then switch to its own user.
var serviceImageCaps = []string{"CHOWN", "DAC_OVERRIDE", "FOWNER", "SETGID", "SETUID"}

// serviceHardening gives a service no workspace volume. ServiceUserImage is the operator's choice, never a workflow's.
func (l Limits) serviceHardening(network string) []string {
	flags := l.confine(network, l.ServiceCPUs, l.ServiceMemory)
	if l.ServiceUser != ServiceUserImage {
		return append(flags, "--user="+l.User)
	}
	for _, c := range serviceImageCaps {
		flags = append(flags, "--cap-add="+c)
	}
	return flags
}

func (l Limits) confine(network, cpus, memory string) []string {
	return []string{
		"--privileged=false",
		"--cap-drop=ALL",
		"--security-opt=no-new-privileges",
		"--cpus=" + cpus,
		"--memory=" + memory,
		"--memory-swap=" + memory,
		"--pids-limit=" + strconv.Itoa(l.PIDs),
		"--network=" + network,
	}
}

// The volume's root is root-owned and docker cp cannot change that, so a non-root Step can write only to directories
// created below it with a world-writable mode: the checkout and a home for tool caches.
const (
	workspaceDir = "/workspace"
	checkoutDir  = workspaceDir + "/src"
	homeDir      = workspaceDir + "/home"
)

type docker struct{ bin string }

func (d docker) cmd(ctx context.Context, args ...string) *exec.Cmd {
	bin := d.bin
	if bin == "" {
		bin = "docker"
	}
	return exec.CommandContext(ctx, bin, args...)
}

func (d docker) run(ctx context.Context, stdin io.Reader, args ...string) error {
	c := d.cmd(ctx, args...)
	c.Stdin = stdin
	out, err := c.CombinedOutput()
	if err != nil {
		return fmt.Errorf("docker %s: %w: %s", args[0], err, trimOut(out))
	}
	return nil
}

func (d docker) output(ctx context.Context, args ...string) (string, error) {
	out, err := d.cmd(ctx, args...).Output()
	if err != nil {
		return "", fmt.Errorf("docker %s: %w", args[0], err)
	}
	return string(out), nil
}

func trimOut(b []byte) string {
	return lastLines(b, 2<<10)
}

// lastLines never starts inside a line: half of a secret does not match its mask.
func lastLines(b []byte, max int) string {
	if len(b) <= max {
		return string(b)
	}
	cut := b[len(b)-max:]
	nl := bytes.IndexByte(cut, '\n')
	if nl < 0 {
		return fmt.Sprintf("(a line of more than %d KiB)", max>>10)
	}
	return string(cut[nl+1:])
}
