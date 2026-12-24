package runner

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
)

// hashFiles is GitHub's hashFiles(): the SHA-256 of the matching files' SHA-256s in path order, "" with no match. Links
// are not followed, because a checkout can hold one that points anywhere on the runner host.
func hashFiles(ctx context.Context, dir string, patterns []string) (string, error) {
	match := workflow.PathMatcher(patterns)
	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err := cmp.Or(err, ctx.Err()); err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		switch rel = filepath.ToSlash(rel); {
		case d.IsDir() && rel == ".git":
			return filepath.SkipDir
		case d.Type().IsRegular() && match(rel):
			files = append(files, rel)
		}
		return nil
	})
	if err != nil || len(files) == 0 {
		return "", err
	}
	slices.Sort(files)
	all := sha256.New()
	for _, f := range files {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		sum, err := fileSHA256(filepath.Join(dir, filepath.FromSlash(f)))
		if err != nil {
			return "", err
		}
		all.Write(sum)
	}
	return hex.EncodeToString(all.Sum(nil)), nil
}

func fileSHA256(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil, err
	}
	return h.Sum(nil), nil
}
