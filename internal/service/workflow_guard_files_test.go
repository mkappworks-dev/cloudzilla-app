package service

import (
	"fmt"
	"sort"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/memory"
)

func TestGuardedCIFilesDiffer(t *testing.T) {
	repo, err := gogit.Init(memory.NewStorage(), nil)
	if err != nil {
		t.Fatal(err)
	}
	tree := func(entries ...object.TreeEntry) plumbing.Hash {
		t.Helper()
		sort.Sort(object.TreeEntrySorter(entries))
		obj := repo.Storer.NewEncodedObject()
		if err := (&object.Tree{Entries: entries}).Encode(obj); err != nil {
			t.Fatal(err)
		}
		h, err := repo.Storer.SetEncodedObject(obj)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	file := func(name, content string) object.TreeEntry {
		return object.TreeEntry{Name: name, Mode: filemode.Regular, Hash: plumbing.ComputeHash(plumbing.BlobObject, []byte(content))}
	}
	dir := func(name string, entries ...object.TreeEntry) object.TreeEntry {
		return object.TreeEntry{Name: name, Mode: filemode.Dir, Hash: tree(entries...)}
	}
	action, build := dir("setup", file("action.yml", "a")), file("build.sh", "a")
	base := tree(build, dir("tools", action), dir(".cloudzilla", dir("actions", dir("x", file("run.sh", "a")))))
	local := func(content string) object.TreeEntry {
		return dir(".cloudzilla", dir("actions", dir("x", file("run.sh", content))))
	}
	raw := func(entries ...object.TreeEntry) plumbing.Hash {
		t.Helper()
		obj := repo.Storer.NewEncodedObject()
		obj.SetType(plumbing.TreeObject)
		w, err := obj.Writer()
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			_, _ = fmt.Fprintf(w, "%o %s\x00%s", uint32(e.Mode), e.Name, e.Hash[:])
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		h, err := repo.Storer.SetEncodedObject(obj)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	evil := dir("x", dir("workflows", file("ci.yml", "evil")))
	as := func(mode filemode.FileMode) object.TreeEntry {
		return object.TreeEntry{Name: ".cloudzilla", Mode: mode, Hash: evil.Hash}
	}
	for name, tt := range map[string]struct {
		next plumbing.Hash
		want bool
	}{
		"nothing":               {base, false},
		"a script":              {tree(file("build.sh", "b"), dir("tools", action), local("a")), false},
		"another directory":     {tree(build, dir("tools", action, dir("new", file("x.yml", "a"))), local("a")), false},
		"a published action":    {tree(build, dir("tools", dir("setup", file("action.yml", "b"))), local("a")), true},
		"its removal":           {tree(build, local("a")), true},
		"its move":              {tree(build, dir("lib", action), local("a")), true},
		"a second one by name":  {tree(build, dir("tools", action, dir("setup", file("action.yml", "evil"))), local("a")), true},
		"a local script":        {tree(build, dir("tools", action), local("b")), true},
		"a tree as a link":      {tree(build, dir("tools", action), as(filemode.Symlink)), true},
		"a tree as a file":      {tree(build, dir("tools", action), as(filemode.Regular)), true},
		"a tree as a submodule": {tree(build, dir("tools", action), as(filemode.Submodule)), true},
		"a second .cloudzilla":  {raw(as(filemode.Regular), local("a"), build, dir("tools", action)), true},
		"a new order":           {raw(build, dir("tools", action), local("a")), true},
		"a submodule for .cloudzilla": {tree(build, dir("tools", action), object.TreeEntry{Name: ".cloudzilla", Mode: filemode.Submodule,
			Hash: plumbing.NewHash("1234567890123456789012345678901234567890")}), true},
		"a submodule": {tree(build, dir("tools", action), local("a"), object.TreeEntry{Name: "sub", Mode: filemode.Submodule, Hash: plumbing.NewHash("1234567890123456789012345678901234567890")}), false},
		"a link for the directory": {tree(build, dir("tools", action), object.TreeEntry{Name: ".cloudzilla", Mode: filemode.Symlink,
			Hash: plumbing.ComputeHash(plumbing.BlobObject, []byte("tools"))}), true},
	} {
		if got, err := guardedCIFilesDiffer(repo, base, tt.next); err != nil || got != tt.want {
			t.Errorf("%s: %t, %v; want %t", name, got, err, tt.want)
		}
	}

	bomb := tree(file("x", "x"))
	for range 64 {
		bomb = tree(object.TreeEntry{Name: "a", Mode: filemode.Dir, Hash: bomb}, object.TreeEntry{Name: "b", Mode: filemode.Dir, Hash: bomb})
	}
	if got, err := guardedCIFilesDiffer(repo, plumbing.ZeroHash, bomb); err != nil || got {
		t.Errorf("a tree of 2^64 paths: %t, %v", got, err)
	}
}
