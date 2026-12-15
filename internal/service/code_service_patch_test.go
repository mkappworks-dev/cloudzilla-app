package service

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	gitconfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	czconfig "github.com/mkappworks-dev/cloudzilla-app/internal/config"
)

var updatePatchGolden = flag.Bool("update-patch-golden", false, "rewrite testdata/patch/*.golden")

type patchFixture struct {
	svc     *CodeService
	bareDir string
	root    plumbing.Hash // README.md, a.txt, old.txt, gone.txt, logo.bin
	edit    plumbing.Hash // modify a.txt, add new.txt, delete gone.txt, rename old.txt → renamed.txt
	binary  plumbing.Hash // modify logo.bin
	side    plumbing.Hash // on edit: add side.txt
	merge   plumbing.Hash // binary + side
	unicode plumbing.Hash // non-ASCII author, subject and body
}

func newPatchFixture(t *testing.T) *patchFixture {
	t.Helper()
	workDir := t.TempDir()
	work, err := gogit.PlainInit(workDir, false)
	if err != nil {
		t.Fatalf("init: %v", err)
	}
	wt, err := work.Worktree()
	if err != nil {
		t.Fatalf("worktree: %v", err)
	}
	when := time.Date(2026, 4, 29, 11, 0, 0, 0, time.FixedZone("", 2*3600))
	write := func(path, content string) {
		if err := os.WriteFile(filepath.Join(workDir, path), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
		if _, err := wt.Add(path); err != nil {
			t.Fatalf("add %s: %v", path, err)
		}
	}
	remove := func(path string) {
		if _, err := wt.Remove(path); err != nil {
			t.Fatalf("rm %s: %v", path, err)
		}
	}
	commit := func(name, email, msg string, parents ...plumbing.Hash) plumbing.Hash {
		when = when.Add(time.Hour)
		sig := &object.Signature{Name: name, Email: email, When: when}
		h, err := wt.Commit(msg, &gogit.CommitOptions{Author: sig, Committer: sig, Parents: parents})
		if err != nil {
			t.Fatalf("commit %q: %v", msg, err)
		}
		return h
	}
	checkout := func(opts *gogit.CheckoutOptions) {
		if err := wt.Checkout(opts); err != nil {
			t.Fatalf("checkout: %v", err)
		}
	}
	lines := "one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\nnine\nten\n"
	f := &patchFixture{}

	write("README.md", "# Demo\n")
	write("a.txt", lines)
	write("old.txt", "a file that moves\nwith a few lines\nso rename detection\nfinds it\n")
	write("gone.txt", "bye\n")
	write("logo.bin", "PNG\x00\x01\x02")
	f.root = commit("Daisy Duke", "daisy@example.com", "Initial commit\n")

	write("a.txt", strings.Replace(lines, "five\n", "FIVE\n", 1))
	write("new.txt", "brand new\n")
	remove("gone.txt")
	if err := os.Rename(filepath.Join(workDir, "old.txt"), filepath.Join(workDir, "renamed.txt")); err != nil {
		t.Fatalf("rename: %v", err)
	}
	remove("old.txt")
	write("renamed.txt", "a file that moves\nwith a few lines\nso rename detection\nfinds it\n")
	f.edit = commit("Daisy Duke", "daisy@example.com", "Edit, add, delete and rename\n\nTouches four files\nin one commit.\n")

	write("logo.bin", "PNG\x00\x03\x04\x05")
	f.binary = commit("Daisy Duke", "daisy@example.com", "Change the logo\n")

	checkout(&gogit.CheckoutOptions{Hash: f.edit})
	write("side.txt", "from the side\n")
	f.side = commit("Bo Duke", "bo@example.com", "Side work\n")

	checkout(&gogit.CheckoutOptions{Branch: plumbing.NewBranchReferenceName("master")})
	write("side.txt", "from the side\n")
	f.merge = commit("Daisy Duke", "daisy@example.com", "Merge branch 'side'\n", f.binary, f.side)

	write("README.md", "# Démo\n")
	f.unicode = commit("Renée Ñoño", "renee@example.com", "Fix the café ☕ heading\n\nÜmlauts in the body.\n")

	root := t.TempDir()
	f.bareDir = filepath.Join(root, "o", "r.git")
	if _, err := gogit.PlainInit(f.bareDir, true); err != nil {
		t.Fatalf("init bare: %v", err)
	}
	if _, err := work.CreateRemote(&gitconfig.RemoteConfig{Name: "bare", URLs: []string{f.bareDir}}); err != nil {
		t.Fatalf("remote: %v", err)
	}
	if err := work.Push(&gogit.PushOptions{RemoteName: "bare", RefSpecs: []gitconfig.RefSpec{"refs/heads/master:refs/heads/master"}}); err != nil {
		t.Fatalf("push: %v", err)
	}
	f.svc = NewCodeService(czconfig.GitConfig{ReposRoot: root})
	return f
}

func (f *patchFixture) patch(t *testing.T, sha plumbing.Hash, format PatchFormat) string {
	t.Helper()
	var buf bytes.Buffer
	if err := f.svc.WriteCommitPatch(context.Background(), "o", "r", sha.String(), format, &buf); err != nil {
		t.Fatalf("WriteCommitPatch(%s): %v", sha, err)
	}
	return buf.String()
}

func TestWriteCommitPatch_MatchesGolden(t *testing.T) {
	f := newPatchFixture(t)
	for _, tc := range []struct {
		name   string
		sha    plumbing.Hash
		format PatchFormat
	}{
		{"root.patch", f.root, PatchFormatMail},
		{"edit.patch", f.edit, PatchFormatMail},
		{"edit.diff", f.edit, PatchFormatDiff},
		{"binary.diff", f.binary, PatchFormatDiff},
		{"merge.patch", f.merge, PatchFormatMail},
		{"unicode.patch", f.unicode, PatchFormatMail},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := f.patch(t, tc.sha, tc.format)
			path := filepath.Join("testdata", "patch", tc.name+".golden")
			if *updatePatchGolden {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read golden (run with -update-patch-golden): %v", err)
			}
			if got != string(want) {
				t.Errorf("%s differs from %s:\n--- got\n%s\n--- want\n%s", tc.name, path, got, want)
			}
		})
	}
}

func TestWriteCommitPatch_Shape(t *testing.T) {
	f := newPatchFixture(t)

	edit := f.patch(t, f.edit, PatchFormatMail)
	for _, want := range []string{
		"From " + f.edit.String() + " Mon Sep 17 00:00:00 2001\nFrom: Daisy Duke <daisy@example.com>\n",
		"Date: Wed, 29 Apr 2026 13:00:00 +0200\nSubject: [PATCH] Edit, add, delete and rename\n\nTouches four files\nin one commit.\n---\n",
		" 4 files changed, 2 insertions(+), 2 deletions(-)\n",
		"rename from old.txt\nrename to renamed.txt\n",
		"\n-- \n",
	} {
		if !strings.Contains(edit, want) {
			t.Errorf(".patch lacks %q:\n%s", want, edit)
		}
	}

	diff := f.patch(t, f.edit, PatchFormatDiff)
	if !strings.HasPrefix(diff, "diff --git ") || strings.Contains(diff, "Subject:") || strings.Contains(diff, "\n-- \n") {
		t.Errorf(".diff should be the diff alone:\n%s", diff)
	}

	if bin := f.patch(t, f.binary, PatchFormatDiff); !strings.Contains(bin, "Binary files a/logo.bin and b/logo.bin differ\n") {
		t.Errorf("binary change not a Binary files line:\n%s", bin)
	}

	merge := f.patch(t, f.merge, PatchFormatDiff)
	if !strings.Contains(merge, "+++ b/side.txt") || strings.Contains(merge, "logo.bin") || strings.Contains(merge, "a.txt") {
		t.Errorf("merge patch should be the first-parent diff (side.txt only):\n%s", merge)
	}

	root := f.patch(t, f.root, PatchFormatDiff)
	for _, p := range []string{"README.md", "a.txt", "old.txt", "gone.txt", "logo.bin"} {
		if !strings.Contains(root, "new file mode 100644\n") || !strings.Contains(root, "diff --git a/"+p+" b/"+p+"\n") {
			t.Errorf("root patch doesn't add %s:\n%s", p, root)
		}
	}
}

func TestWriteCommitPatch_NotFound(t *testing.T) {
	f := newPatchFixture(t)
	repo, err := gogit.PlainOpen(f.bareDir)
	if err != nil {
		t.Fatal(err)
	}
	c, err := repo.CommitObject(f.edit)
	if err != nil {
		t.Fatal(err)
	}
	for name, sha := range map[string]string{
		"abbreviated": f.edit.String()[:7],
		"unknown":     strings.Repeat("ab", 20),
		"tree":        c.TreeHash.String(),
		"not hex":     strings.Repeat("z", 40),
	} {
		var buf bytes.Buffer
		err := f.svc.WriteCommitPatch(context.Background(), "o", "r", sha, PatchFormatMail, &buf)
		if !errors.Is(err, ErrRefNotFound) {
			t.Errorf("%s: err = %v, want ErrRefNotFound", name, err)
		}
		if buf.Len() != 0 {
			t.Errorf("%s: wrote %d bytes before failing", name, buf.Len())
		}
	}
}

func TestWriteCommitPatch_RefusesOversizedCommits(t *testing.T) {
	f := newPatchFixture(t)
	repo, err := gogit.PlainOpen(f.bareDir)
	if err != nil {
		t.Fatal(err)
	}
	c, err := repo.CommitObject(f.edit)
	if err != nil {
		t.Fatal(err)
	}
	changes, err := firstParentChanges(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	size, err := changedBlobBytes(repo, changes, 1<<62)
	if err != nil {
		t.Fatal(err)
	}
	if size == 0 {
		t.Fatal("fixture commit has no changed blob bytes")
	}

	defer func(prev int64) { maxPatchSourceBytes = prev }(maxPatchSourceBytes)
	maxPatchSourceBytes = size - 1
	var buf bytes.Buffer
	if err := f.svc.WriteCommitPatch(context.Background(), "o", "r", f.edit.String(), PatchFormatMail, &buf); !errors.Is(err, ErrPatchTooLarge) {
		t.Fatalf("err = %v, want ErrPatchTooLarge", err)
	}
	if buf.Len() != 0 {
		t.Errorf("wrote %d bytes before refusing", buf.Len())
	}

	maxPatchSourceBytes = size
	if err := f.svc.WriteCommitPatch(context.Background(), "o", "r", f.edit.String(), PatchFormatMail, &buf); err != nil {
		t.Fatalf("at the cap: %v", err)
	}
}

// TestWriteCommitPatch_GitAppliesIt checks the downloads against native git: `git am` and `git apply` on the parent
// must rebuild the commit's tree.
func TestWriteCommitPatch_GitAppliesIt(t *testing.T) {
	gitBin, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not installed; TestWriteCommitPatch_MatchesGolden covers the output")
	}
	f := newPatchFixture(t)
	git := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command(gitBin, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
			"GIT_COMMITTER_NAME=Committer", "GIT_COMMITTER_EMAIL=committer@example.com",
			"GIT_AUTHOR_NAME=Author", "GIT_AUTHOR_EMAIL=author@example.com")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return strings.TrimSpace(string(out))
	}
	clone := func(at plumbing.Hash) string {
		dir := t.TempDir()
		git(dir, "clone", "-q", f.bareDir, ".")
		git(dir, "checkout", "-q", "--detach", at.String())
		return dir
	}
	save := func(body string) string {
		p := filepath.Join(t.TempDir(), "x.patch")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	parent := map[plumbing.Hash]plumbing.Hash{f.edit: f.root, f.merge: f.binary, f.unicode: f.merge}

	for _, sha := range []plumbing.Hash{f.edit, f.merge, f.unicode} {
		wantTree := git(clone(sha), "rev-parse", "HEAD^{tree}")

		dir := clone(parent[sha])
		git(dir, "am", "-q", save(f.patch(t, sha, PatchFormatMail)))
		if got := git(dir, "rev-parse", "HEAD^{tree}"); got != wantTree {
			t.Errorf("git am of %s: tree %s, want %s", sha, got, wantTree)
		}
		wantMeta := git(clone(sha), "log", "-1", "--format=%an <%ae>%n%ad%n%B", "--date=raw")
		if got := git(dir, "log", "-1", "--format=%an <%ae>%n%ad%n%B", "--date=raw"); got != wantMeta {
			t.Errorf("git am of %s: commit reads\n%s\nwant\n%s", sha, got, wantMeta)
		}

		dir = clone(parent[sha])
		git(dir, "apply", "--index", save(f.patch(t, sha, PatchFormatDiff)))
		if got := git(dir, "write-tree"); got != wantTree {
			t.Errorf("git apply of %s: tree %s, want %s", sha, got, wantTree)
		}
	}

	rootTree := git(clone(f.root), "rev-parse", "HEAD^{tree}")
	empty := t.TempDir()
	git(empty, "init", "-q")
	root := f.patch(t, f.root, PatchFormatDiff)
	// logo.bin's "Binary files … differ" line can't be applied, so the check stops at the text files.
	text := root[:strings.Index(root, "diff --git a/logo.bin")] + root[strings.Index(root, "diff --git a/old.txt"):]
	if strings.Index(root, "diff --git a/logo.bin") > strings.Index(root, "diff --git a/old.txt") {
		t.Fatalf("unexpected file order in root patch:\n%s", root)
	}
	git(empty, "apply", "--index", save(text))
	if err := os.WriteFile(filepath.Join(empty, "logo.bin"), []byte("PNG\x00\x01\x02"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(empty, "add", "logo.bin")
	if got := git(empty, "write-tree"); got != rootTree {
		t.Errorf("root diff + logo.bin: tree %s, want %s", got, rootTree)
	}

	formatPatch := git(clone(f.edit), "format-patch", "-1", "--stdout", f.edit.String())
	ours := f.patch(t, f.edit, PatchFormatMail)
	wantHead, _, _ := strings.Cut(formatPatch, "\n---\n")
	gotHead, _, _ := strings.Cut(ours, "\n---\n")
	if gotHead != wantHead {
		t.Errorf("mail header differs from git format-patch:\n%s\nwant\n%s", gotHead, wantHead)
	}
}
