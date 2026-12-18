package service

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var (
	maxOSVDownloadBytes int64 = 1 << 30
	osvDownloadTimeout        = 15 * time.Minute
)

// maxOSVDocumentBytes caps one decompressed document, so a zip bomb fails one entry instead of the sync.
const maxOSVDocumentBytes = 16 << 20

// osvInput is every OSV document of one sync input.
type osvInput struct {
	docs      []OSVDocument
	malformed int
}

func (in *osvInput) add(data []byte, readErr error) {
	if readErr != nil {
		in.malformed++
		return
	}
	doc, err := ParseOSV(data)
	if err != nil {
		in.malformed++
		return
	}
	in.docs = append(in.docs, doc)
}

// readOSVInput reads a directory (recursively, .json and .zip files), a zip, a single .json file, or an https URL of
// a zip. client is used only for a URL; nil means a default client.
func readOSVInput(ctx context.Context, from string, client *http.Client) (osvInput, error) {
	var in osvInput
	switch {
	case strings.HasPrefix(from, "https://"):
		path, err := downloadOSV(ctx, from, client)
		if err != nil {
			return in, err
		}
		defer func() { _ = os.Remove(path) }()
		return in, in.readZip(path)
	case strings.Contains(from, "://"):
		return in, fmt.Errorf("advisories: only an https URL can be fetched, got %q", from)
	}
	info, err := os.Stat(from)
	if err != nil {
		return in, fmt.Errorf("advisories: %w", err)
	}
	if !info.IsDir() {
		return in, in.readFile(from)
	}
	err = filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		return in.readFile(path)
	})
	return in, err
}

func (in *osvInput) readFile(path string) error {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".zip":
		return in.readZip(path)
	case ".json":
		in.add(readCapped(os.Open(path)))
	}
	return nil
}

func (in *osvInput) readZip(path string) error {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return fmt.Errorf("advisories: open %s: %w", filepath.Base(path), err)
	}
	defer func() { _ = zr.Close() }()
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || !strings.EqualFold(filepath.Ext(f.Name), ".json") {
			continue
		}
		in.add(readCapped(f.Open()))
	}
	return nil
}

func readCapped(r io.ReadCloser, err error) ([]byte, error) {
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	data, err := io.ReadAll(io.LimitReader(r, maxOSVDocumentBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxOSVDocumentBytes {
		return nil, errors.New("document too large")
	}
	return data, nil
}

func downloadOSV(ctx context.Context, from string, client *http.Client) (string, error) {
	if client == nil {
		client = &http.Client{}
	}
	ctx, cancel := context.WithTimeout(ctx, osvDownloadTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, from, nil)
	if err != nil {
		return "", fmt.Errorf("advisories: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("advisories: fetch: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("advisories: fetch: %s", resp.Status)
	}
	f, err := os.CreateTemp("", "cz-osv-*.zip")
	if err != nil {
		return "", fmt.Errorf("advisories: %w", err)
	}
	n, err := io.Copy(f, io.LimitReader(resp.Body, maxOSVDownloadBytes+1))
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil && n > maxOSVDownloadBytes {
		err = fmt.Errorf("download is larger than %d bytes", maxOSVDownloadBytes)
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return "", fmt.Errorf("advisories: fetch: %w", err)
	}
	return f.Name(), nil
}
