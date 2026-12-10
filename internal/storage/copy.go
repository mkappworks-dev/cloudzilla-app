package storage

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
)

type CopyStats struct {
	Copied, Present, Skipped, Failed int
	CopiedBytes, PresentBytes        int64
}

// CopyDir walks the files rather than asking consumers for their keys, so a new
// consumer needs no registration. The stats are nil if the run never started.
func CopyDir(ctx context.Context, dir string, dst Backend, report func(key string, err error)) (*CopyStats, error) {
	// NewLocal creates a missing root, which would turn a mistyped path into "0 copied".
	if st, err := os.Stat(dir); err != nil {
		return nil, fmt.Errorf("storage: local root: %w", err)
	} else if !st.IsDir() {
		return nil, fmt.Errorf("storage: local root %s is not a directory", dir)
	}
	src, err := NewLocal(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = src.Close() }()
	if err := probe(ctx, dst); err != nil {
		return nil, err
	}

	stats := &CopyStats{}
	err = fs.WalkDir(src.root.FS(), ".", func(key string, d fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		switch {
		case walkErr != nil:
			stats.Failed++
			report(key, walkErr)
		case d.IsDir() || strings.HasPrefix(path.Base(key), tmpPrefix):
		case d.Type()&fs.ModeSymlink != 0 && isDir(src.root.FS(), key):
			// The backend follows it, the walk doesn't: skipping would lose its objects.
			stats.Failed++
			report(key, errors.New("symlinked directory: its objects were not copied"))
		case !d.Type().IsRegular():
			stats.Skipped++
			report(key, errors.New("skipped: not a regular file"))
		case !ValidKey(key):
			stats.Skipped++
			report(key, fmt.Errorf("skipped: %w", ErrInvalidKey))
		default:
			copied, size, err := copyObject(ctx, src, dst, key)
			switch {
			case errors.Is(err, ErrNotFound):
				// Deleted by a running server since the walk listed it.
			case err != nil:
				stats.Failed++
				report(key, err)
			case copied:
				stats.Copied++
				stats.CopiedBytes += size
			default:
				stats.Present++
				stats.PresentBytes += size
			}
		}
		return nil
	})
	return stats, err
}

func isDir(fsys fs.FS, name string) bool {
	st, err := fs.Stat(fsys, name)
	return err == nil && st.IsDir()
}

// probe proves dst takes writes and reads. Exists can't: a missing bucket also
// answers 404, which reads as "no such object".
func probe(ctx context.Context, dst Backend) error {
	var suffix [8]byte
	_, _ = rand.Read(suffix[:])
	key := "migrate-storage-probe-" + hex.EncodeToString(suffix[:])
	body := []byte(key)
	if err := dst.Put(ctx, key, bytes.NewReader(body), int64(len(body))); err != nil {
		return fmt.Errorf("destination is not writable: %w", err)
	}
	if _, _, err := digest(ctx, dst, key); err != nil {
		return fmt.Errorf("destination is not readable: %w", err)
	}
	return dst.Delete(ctx, key)
}

func copyObject(ctx context.Context, src, dst Backend, key string) (copied bool, size int64, err error) {
	want, size, err := digest(ctx, src, key)
	if err != nil {
		return false, 0, err
	}
	got, _, err := digest(ctx, dst, key)
	if err == nil && got == want {
		return false, size, nil
	}
	if err != nil && !errors.Is(err, ErrNotFound) {
		return false, 0, err
	}
	f, err := src.Get(ctx, key)
	if err != nil {
		return false, 0, err
	}
	defer func() { _ = f.Close() }()
	if err := dst.Put(ctx, key, f, size); err != nil {
		return false, 0, err
	}
	got, _, err = digest(ctx, dst, key)
	if err != nil {
		// %v: a copy missing right after its upload is a failure, not a vanished source.
		return false, 0, fmt.Errorf("read back: %v", err)
	}
	if got != want {
		return false, 0, errors.New("the copy differs from the local file")
	}
	return true, size, nil
}

func digest(ctx context.Context, b Backend, key string) (sum [sha256.Size]byte, size int64, err error) {
	r, err := b.Get(ctx, key)
	if err != nil {
		return sum, 0, err
	}
	defer func() { _ = r.Close() }()
	h := sha256.New()
	size, err = io.Copy(h, r)
	if err != nil {
		return sum, 0, fmt.Errorf("storage: read %s: %w", key, err)
	}
	return [sha256.Size]byte(h.Sum(nil)), size, nil
}
