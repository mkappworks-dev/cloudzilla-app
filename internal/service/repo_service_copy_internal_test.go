package service

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUnfinishedPacks_AreNeitherCopiedNorCounted(t *testing.T) {
	src, dst := t.TempDir(), filepath.Join(t.TempDir(), "copy")
	branch := filepath.Join("refs", "heads", "pack", "tmp_pack_branch")
	pack := filepath.Join("objects", "pack", "pack-1.pack")
	unfinished := filepath.Join("objects", "pack", "tmp_pack_1")
	for _, name := range []string{branch, pack, unfinished} {
		path := filepath.Join(src, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("1234"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if size, err := DirSize(src); err != nil || size != 8 {
		t.Errorf("DirSize = %d, %v, want 8", size, err)
	}
	if err := copyDir(src, dst); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{branch: true, pack: true, unfinished: false} {
		if _, err := os.Stat(filepath.Join(dst, name)); (err == nil) != want {
			t.Errorf("%s copied = %v, want %v", name, err == nil, want)
		}
	}
}
