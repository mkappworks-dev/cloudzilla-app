package runner

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
)

const dockerHubAuth = "https://index.docker.io/v1/"

// pullPrivate pulls with credentials that reach neither an argument nor the operator's Docker config. What the
// tag named before is recorded first: a later Job of another repository could run a newly pulled image without
// credentials, so it has to go even if this process is killed.
func (e *Executor) pullPrivate(ctx context.Context, d docker, jobID int64, image string, cred runnerapi.ServiceCredentials) error {
	if cred.Username == "" || cred.Password == "" {
		return errors.New("credentials are empty (a fork pull request's Run gets no secrets)")
	}
	// Held to the end of the pull, or a sweep could remove the image after it was recorded as already here.
	e.imagesMu.Lock()
	defer e.imagesMu.Unlock()
	before, err := d.imageID(ctx, image)
	if err != nil {
		return err
	}
	if err := e.recordPrivateImage(privateImage{jobID, image, before}); err != nil {
		return fmt.Errorf("record the private image: %w", err)
	}
	dir, err := e.credentialDir()
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if err := writeDockerConfig(dir, operatorDockerDir(), image, cred); err != nil {
		return fmt.Errorf("write the pull credentials: %w", err)
	}
	c := d.cmd(ctx, "--config="+dir, "pull", "--quiet", "--", image)
	for _, kv := range os.Environ() {
		// Docker prefers this variable's credentials to the config's.
		if !strings.HasPrefix(kv, "DOCKER_AUTH_CONFIG=") {
			c.Env = append(c.Env, kv)
		}
	}
	if out, err := c.CombinedOutput(); err != nil {
		return fmt.Errorf("pull %s: %w: %s", image, err, trimOut(out))
	}
	return nil
}

// imageID is "" for an image the host does not have.
func (d docker) imageID(ctx context.Context, image string) (string, error) {
	out, err := d.cmd(ctx, "image", "inspect", "--format={{.Id}}", "--", image).CombinedOutput()
	id := strings.TrimSpace(string(out))
	if err != nil {
		if strings.Contains(strings.ToLower(id), "no such image") {
			return "", nil
		}
		return "", fmt.Errorf("docker image: %w: %s", err, trimOut(out))
	}
	if id == "" || strings.ContainsAny(id, " \n") {
		return "", fmt.Errorf("docker image: unexpected ID %q", trimOut(out))
	}
	return id, nil
}

func registryOf(image string) string {
	host, _, ok := strings.Cut(image, "/")
	if !ok || !strings.ContainsAny(host, ".:") && host != "localhost" || host == "docker.io" || host == "index.docker.io" {
		return dockerHubAuth
	}
	return host
}

func operatorDockerDir() string {
	if dir := os.Getenv("DOCKER_CONFIG"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".docker")
}

// writeDockerConfig links the operator's contexts and TLS files into dir, because docker looks for the daemon's address
// in the same directory as the credentials.
func writeDockerConfig(dir, operator, image string, cred runnerapi.ServiceCredentials) error {
	cfg := map[string]any{"auths": map[string]any{registryOf(image): map[string]string{
		"auth": base64.StdEncoding.EncodeToString([]byte(cred.Username + ":" + cred.Password))}}}
	if operator != "" {
		var theirs struct {
			CurrentContext string `json:"currentContext"`
		}
		b, err := os.ReadFile(filepath.Join(operator, "config.json"))
		if err == nil {
			err = json.Unmarshal(b, &theirs)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if theirs.CurrentContext != "" {
			cfg["currentContext"] = theirs.CurrentContext
		}
		for _, name := range []string{"contexts", "ca.pem", "cert.pem", "key.pem"} {
			from, err := filepath.Abs(filepath.Join(operator, name))
			if err != nil {
				return err
			}
			if _, err := os.Stat(from); err != nil {
				continue
			}
			if err := os.Symlink(from, filepath.Join(dir, name)); err != nil {
				return err
			}
		}
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "config.json"), b, 0o600)
}

type privateImage struct {
	job   int64
	image string
	// before is the ID the tag had on the host before the pull, "" if none.
	before string
}

func (e *Executor) readPrivateImages() ([]privateImage, error) {
	b, err := os.ReadFile(e.PrivateImages)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []privateImage
	for line := range strings.Lines(string(b)) {
		id, rest, ok := strings.Cut(strings.TrimSpace(line), " ")
		image, before, _ := strings.Cut(rest, " ")
		job, err := strconv.ParseInt(id, 10, 64)
		// A line cut short by a crash names an image whose pull never started.
		if ok && err == nil && workflow.ValidImage(image) {
			out = append(out, privateImage{job, image, before})
		}
	}
	return out, nil
}

func (e *Executor) writePrivateImages(list []privateImage) error {
	var b strings.Builder
	for _, p := range list {
		b.WriteString(strings.TrimSpace(fmt.Sprintf("%d %s %s", p.job, p.image, p.before)) + "\n")
	}
	tmp := e.PrivateImages + ".tmp"
	if err := os.WriteFile(tmp, []byte(b.String()), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, e.PrivateImages)
}

// The caller holds imagesMu.
func (e *Executor) recordPrivateImage(p privateImage) error {
	if e.PrivateImages == "" {
		return errors.New("no file to record it in")
	}
	list, err := e.readPrivateImages()
	if err != nil {
		return err
	}
	return e.writePrivateImages(append(list, p))
}

// An image that could not be removed keeps its record, so the next sweep tries again.
func (e *Executor) removePrivateImages(ctx context.Context, d docker, of func(jobID int64) bool) error {
	if e.PrivateImages == "" {
		return nil
	}
	e.imagesMu.Lock()
	defer e.imagesMu.Unlock()
	list, err := e.readPrivateImages()
	if err != nil || len(list) == 0 {
		return err
	}
	var keep []privateImage
	var errs []error
	for _, p := range list {
		inUse := slices.ContainsFunc(list, func(o privateImage) bool { return o.image == p.image && !of(o.job) })
		if of(p.job) && !inUse {
			err := d.removePulled(ctx, p)
			if err == nil {
				continue
			}
			errs = append(errs, err)
		}
		keep = append(keep, p)
	}
	return errors.Join(append(errs, e.writePrivateImages(keep))...)
}

func (d docker) removePulled(ctx context.Context, p privateImage) error {
	id, err := d.imageID(ctx, p.image)
	if err != nil || id == "" || id == p.before {
		return err
	}
	return d.run(ctx, nil, "image", "rm", "--", p.image)
}
