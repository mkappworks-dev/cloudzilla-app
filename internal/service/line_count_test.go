package service

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-billy/v5/memfs"
	"github.com/go-git/go-billy/v5/util"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/memory"
)

func TestCountLines_MatchesCommitStatsAndStopsExpensiveDiffs(t *testing.T) {
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	fs := memfs.New()
	repo, err := gogit.Init(memory.NewStorage(), fs)
	must(err)
	tree, err := repo.Worktree()
	must(err)
	commit := func(files map[string]string) *object.Commit {
		for name, text := range files {
			must(util.WriteFile(fs, name, []byte(text), 0o644))
			_, err := tree.Add(name)
			must(err)
		}
		hash, err := tree.Commit("c", &gogit.CommitOptions{Author: &object.Signature{Name: "a", Email: "a@example.test", When: time.Now()}})
		must(err)
		c, err := repo.CommitObject(hash)
		must(err)
		return c
	}
	shuffled := func() string {
		var b strings.Builder
		for _, n := range rand.Perm(80_000) {
			fmt.Fprintf(&b, "%d\n", n)
		}
		return b.String()
	}

	commit(map[string]string{"a.txt": "one\ntwo\nthree", "b.bin": "\x00\x01"})
	small := commit(map[string]string{"a.txt": "one\n2\nthree\nfour", "b.bin": "\x00\x02", "c.txt": "new\n"})
	stats, err := small.Stats()
	must(err)
	var want lineCount
	for _, f := range stats {
		want.additions += f.Addition
		want.deletions += f.Deletion
	}
	if got := countLines(context.Background(), repo, small); got != want {
		t.Fatalf("lines = %+v, want %+v", got, want)
	}

	commit(map[string]string{"big.txt": shuffled()})
	big := commit(map[string]string{"big.txt": shuffled()})
	start := time.Now()
	if countLines(context.Background(), repo, big).additions == 0 {
		t.Fatal("no lines counted for the big file")
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("counting took %s", took)
	}
}
