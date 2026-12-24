package runner

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

const credentialDirPrefix = "cz-runner-credentials-"

// credentialDir makes a 0700 directory for a file that docker reads a secret from. It is made below Credentials, where a
// kill -9 leaves it for ClearCredentials to find.
func (e *Executor) credentialDir() (string, error) {
	if e.Credentials != "" {
		if err := os.MkdirAll(e.Credentials, 0o700); err != nil {
			return "", err
		}
	}
	return os.MkdirTemp(e.Credentials, credentialDirPrefix)
}

// ClearCredentials is for the start of the runner, when no Job of its own can be using one.
func (e *Executor) ClearCredentials() {
	if e.Credentials == "" {
		return
	}
	entries, _ := os.ReadDir(e.Credentials)
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), credentialDirPrefix) {
			continue
		}
		dir := filepath.Join(e.Credentials, entry.Name())
		if err := os.RemoveAll(dir); err != nil {
			slog.Warn("remove leftover credentials failed", "path", dir, "error", err)
		}
	}
}
