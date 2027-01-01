package gittransport_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/gittransport"
)

// wholeDelta turns any file of from bytes into content without copying from it.
func wholeDelta(from int, content []byte) []byte {
	d := binary.AppendUvarint(nil, uint64(from))
	d = binary.AppendUvarint(d, uint64(len(content)))
	for len(content) > 0 {
		n := min(127, len(content))
		d = append(append(d, byte(n)), content[:n]...)
		content = content[n:]
	}
	return d
}

func isPacked(t *testing.T, dir string) bool {
	t.Helper()
	packs, err := filepath.Glob(filepath.Join(dir, "objects", "pack", "*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(packs) != 0 && len(packs) != 2 {
		t.Fatalf("files among the packs: %v", packs)
	}
	return len(packs) == 2
}

func TestLimitedPack_LargeDeltasAreStoredLoose(t *testing.T) {
	const size = 2000
	chain := func(b *packBuilder, versions [][]byte) {
		at := b.blob(versions[0])
		for _, v := range versions[1:] {
			at = b.offsetDelta(at, wholeDelta(size, v))
		}
	}
	version := func(i int) []byte { return bytes.Repeat([]byte{byte(i)}, size) }
	versions := func(n int) (vs [][]byte) {
		for i := range n {
			vs = append(vs, version(i))
		}
		return vs
	}
	twice := &packBuilder{}
	chain(twice, versions(3))
	twice.blob(version(2))
	twice.refDelta(plumbing.ComputeHash(plumbing.BlobObject, version(2)), wholeDelta(size, version(3)))
	wide := &packBuilder{}
	at := wide.blob(version(0))
	for _, v := range versions(20)[1:] {
		wide.offsetDelta(at, wholeDelta(size, v))
	}
	within, over := &packBuilder{}, &packBuilder{}
	chain(within, versions(5))
	chain(over, versions(6))
	for name, tc := range map[string]struct {
		pack   *packBuilder
		max    int64
		n      int
		packed bool
	}{
		"a chain within the limit":      {within, testObjectLimit, 5, true},
		"a chain over the limit":        {over, testObjectLimit, 6, false},
		"no limit":                      {over, 0, 6, true},
		"many deltas side by side":      {wide, testObjectLimit, 20, true},
		"a base that is in there twice": {twice, testObjectLimit, 4, false},
	} {
		repo, dir, err := storeFetched(t, tc.max, tc.pack.pack(), 1<<10)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got := isPacked(t, dir); got != tc.packed {
			t.Errorf("%s: kept as a pack = %v, want %v", name, got, tc.packed)
		}
		for _, v := range versions(tc.n) {
			o, err := repo.Storer.EncodedObject(plumbing.BlobObject, plumbing.ComputeHash(plumbing.BlobObject, v))
			if err != nil || !bytes.Equal(content(t, o), v) {
				t.Errorf("%s: a version doesn't read back (%v)", name, err)
			}
		}
	}
}

func TestLimitedPack_LooseObjectsCountLikeAPushs(t *testing.T) {
	const size, n = 4000, 30
	b := &packBuilder{}
	first := []byte(randomText(t, size))
	at := b.blob(first)
	for i := range n {
		at = b.offsetDelta(at, wholeDelta(size, []byte(randomText(t, size-4)+fmt.Sprintf("%04d", i))))
	}
	pack := b.pack()
	s := &space{left: 1 << 30}
	dir, err := fetchInto(t, gittransport.PackLimits{ObjectBytes: testObjectLimit, Reserve: s.reserve}, pack)
	if use := diskUse(t, dir); err != nil || isPacked(t, dir) || s.held != use {
		t.Fatalf("reserved %d bytes for %d (%v)", s.held, use, err)
	}
	dir, err = fetchInto(t, gittransport.PackLimits{ObjectBytes: testObjectLimit, Reserve: (&space{left: s.held - 1}).reserve}, pack)
	if left := objectFiles(t, dir); !errors.Is(err, errNoSpace) || len(left) > 0 {
		t.Errorf("a byte short: err = %v, left %v", err, left)
	}
}

func TestLimitedPack_NativeGitsPacksStayPacked(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	const limit, large = 1 << 20, 900 << 10
	dir := t.TempDir()
	git := func(args ...string) []byte {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "maintenance.auto=false"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return out
	}
	git("init", "-q")
	rnd := rand.New(rand.NewSource(1))
	data := make([]byte, large)
	_, _ = rnd.Read(data)
	lines := strings.Split(randomText(t, 40_000), "0")
	const commits = 120
	for i := range commits {
		at := rnd.Intn(large - 4096)
		_, _ = rnd.Read(data[at : at+4096])
		lines[rnd.Intn(len(lines))] = strconv.Itoa(i)
		for name, b := range map[string][]byte{"data.bin": data, "source.txt": []byte(strings.Join(lines, "\n"))} {
			if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		git("add", ".")
		git("commit", "-q", "-m", strconv.Itoa(i))
	}
	for name, repack := range map[string][]string{
		"defaults": {"repack", "-adfq"},
		"deep":     {"repack", "-adfq", "--depth=250", "--window=250"},
	} {
		git(repack...)
		packs, err := filepath.Glob(filepath.Join(dir, ".git", "objects", "pack", "*.pack"))
		if err != nil || len(packs) != 1 {
			t.Fatalf("packs = %v (%v)", packs, err)
		}
		pack, err := os.ReadFile(packs[0])
		if err != nil {
			t.Fatal(err)
		}
		repo, into, err := storeFetched(t, limit, pack, 32<<10)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if !isPacked(t, into) {
			t.Errorf("%s: stored loose", name)
		}
		tip, err := repo.CommitObject(plumbing.NewHash(strings.TrimSpace(string(git("rev-parse", "HEAD")))))
		if err != nil {
			t.Fatal(err)
		}
		it, err := repo.Log(&gogit.LogOptions{From: tip.Hash})
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for c, err := it.Next(); err == nil; c, err = it.Next() {
			if _, err := c.File("data.bin"); err != nil {
				t.Fatal(err)
			}
			n++
		}
		if n != commits {
			t.Errorf("%s: %d commits, want %d", name, n, commits)
		}
	}
}
