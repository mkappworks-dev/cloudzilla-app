package runner

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

const credentialDirPrefix = "cz-runner-credentials-"

func (e *Executor) credentialDir() (string, error) {
	if e.Credentials != "" {
		if err := os.MkdirAll(e.Credentials, 0o700); err != nil {
			return "", err
		}
	}
	return os.MkdirTemp(e.Credentials, credentialDirPrefix)
}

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
