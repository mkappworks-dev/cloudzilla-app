package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"unicode"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mkappworks-dev/cloudzilla-app/internal/gittransport"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

const maxRefusalText = 200

// PushRuleCheck judges the commits one change brings into a repository, each once, against its push rules. Unlike the
// secret scan it fails closed. It is not safe for concurrent use.
type PushRuleCheck struct {
	svc     *PushRuleService
	repo    *model.Repository
	git     *gogit.Repository
	userID  int64
	load    func() (*compiledPushRules, error)
	noWords bool

	tips     []plumbing.Hash
	walked   bool
	walkErr  error
	unread   map[plumbing.Hash]error
	commits  []*object.Commit
	byHash   map[plumbing.Hash]*object.Commit
	verdicts map[plumbing.Hash]error
	blobSize map[plumbing.Hash]int64
	hidden   map[plumbing.Hash]bool
}

// userID is 0 for a deploy key.
func (s *PushRuleService) Begin(ctx context.Context, repo *model.Repository, gitRepo *gogit.Repository, userID int64) *PushRuleCheck {
	return &PushRuleCheck{
		svc: s, repo: repo, git: gitRepo, userID: userID,
		load:     sync.OnceValues(func() (*compiledPushRules, error) { return s.load(ctx, repo.ID, userID) }),
		byHash:   map[plumbing.Hash]*object.Commit{},
		verdicts: map[plumbing.Hash]error{},
		blobSize: map[plumbing.Hash]int64{},
		hidden:   map[plumbing.Hash]bool{},
	}
}

// WithoutMessages is for commits whose message the server wrote.
func (c *PushRuleCheck) WithoutMessages() *PushRuleCheck {
	c.noWords = true
	return c
}

// Expect names every new value of the push, for Prepare.
func (c *PushRuleCheck) Expect(tips []plumbing.Hash) { c.tips = tips }

// Prepare must run before the push's first ref moves, deletes included: once a branch is gone, its commits look new.
func (c *PushRuleCheck) Prepare() {
	if len(c.tips) == 0 {
		return
	}
	// Check reports either error, for the refs that depend on it.
	if rules, err := c.load(); err == nil && c.applies(rules) {
		_ = c.walk()
	}
}

func (c *PushRuleCheck) applies(rules *compiledPushRules) bool {
	return rules.MaxFileBytes > 0 || len(rules.paths) > 0 || rules.message != nil && !c.noWords
}

// Check must run before ref moves to tip. A pusher sees the error's text, so a failed read is logged and returned as
// ErrRuleCheckFailed.
func (c *PushRuleCheck) Check(ctx context.Context, ref plumbing.ReferenceName, tip plumbing.Hash) error {
	err := c.check(ctx, ref, tip)
	if err != nil && !IsRuleRefusal(err) {
		slog.Error("push rule check failed", "repo_id", c.repo.ID, "ref", ref.String(), "user_id", c.userID, "error", err)
		return ErrRuleCheckFailed
	}
	return err
}

func (c *PushRuleCheck) check(ctx context.Context, ref plumbing.ReferenceName, tip plumbing.Hash) error {
	rules, err := c.load()
	if err != nil {
		return err
	}
	if !c.applies(rules) {
		return nil
	}
	return c.svc.unlessBypassed(ctx, c.repo.ID, c.userID, rules, c.judge(ctx, rules, tip), map[string]any{"ref": ref.String()})
}

func (s *PushRuleService) unlessBypassed(ctx context.Context, repoID, userID int64, rules *compiledPushRules, refusal error, meta map[string]any) error {
	if refusal == nil || !IsRuleRefusal(refusal) || !rules.AllowAdminBypass {
		return refusal
	}
	return s.rules.bypass(ctx, repoID, userID, model.AuditActionPushRulesBypass, refusal, meta)
}

func (c *PushRuleCheck) judge(ctx context.Context, rules *compiledPushRules, tip plumbing.Hash) error {
	obj, err := c.peel(tip)
	if err != nil {
		return err
	}
	if obj.Type() != plumbing.CommitObject {
		return c.judgeLoose(ctx, rules, obj)
	}
	if len(c.tips) == 0 {
		c.tips = []plumbing.Hash{tip}
	}
	if err := c.walk(); err != nil {
		return err
	}
	if err := c.unread[tip]; err != nil {
		return err
	}
	for _, cm := range reachableCommits(c.commits, c.byHash, []plumbing.Hash{obj.Hash()}) {
		verdict, judged := c.verdicts[cm.Hash]
		if !judged {
			verdict = c.judgeCommit(ctx, rules, cm)
			c.verdicts[cm.Hash] = verdict
		}
		if verdict != nil {
			return verdict
		}
	}
	return nil
}

func (c *PushRuleCheck) peel(h plumbing.Hash) (plumbing.EncodedObject, error) {
	for range maxTagDepth {
		obj, err := c.git.Storer.EncodedObject(plumbing.AnyObject, h)
		if err != nil {
			return nil, err
		}
		if obj.Type() != plumbing.TagObject {
			return obj, nil
		}
		tag, err := object.DecodeTag(c.git.Storer, obj)
		if err != nil {
			return nil, err
		}
		h = tag.Target
	}
	return nil, errors.New("tags nested too deep")
}

func (c *PushRuleCheck) walk() error {
	if c.walked {
		return c.walkErr
	}
	c.walked = true
	commits, unread, err := gittransport.AddedCommits(c.git.Storer, c.tips)
	if err != nil {
		c.walkErr = err
		return err
	}
	c.unread = unread
	c.commits = parentsFirstCommits(commits)
	for _, cm := range c.commits {
		c.byHash[cm.Hash] = cm
	}
	return nil
}

// A tag can name a blob or a tree without any commit. Neither has a path to protect.
func (c *PushRuleCheck) judgeLoose(ctx context.Context, rules *compiledPushRules, obj plumbing.EncodedObject) error {
	if rules.MaxFileBytes == 0 {
		return nil
	}
	w := &commitWalk{PushRuleCheck: c, ctx: ctx, rules: rules, name: obj.Hash().String()[:7]}
	switch obj.Type() {
	case plumbing.BlobObject:
		if obj.Size() > rules.MaxFileBytes {
			return fmt.Errorf("%w: the file %s is %s", ErrFileTooLarge, w.name, rules.overLimit(obj.Size(), 1))
		}
		return nil
	case plumbing.TreeObject:
		tree, err := object.DecodeTree(c.git.Storer, obj)
		if err != nil {
			return err
		}
		if err := w.sizes(tree, nil, ""); err != nil {
			return err
		}
		return w.sizeRefusal()
	}
	return fmt.Errorf("unexpected %s object", obj.Type())
}

func (c *PushRuleCheck) judgeCommit(ctx context.Context, rules *compiledPushRules, cm *object.Commit) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	w := &commitWalk{PushRuleCheck: c, ctx: ctx, rules: rules, name: cm.Hash.String()[:7], commit: cm}
	if rules.MaxFileBytes > 0 || len(rules.paths) > 0 {
		tree, err := cm.Tree()
		if err != nil {
			return err
		}
		var parents []*object.Tree
		for _, h := range cm.ParentHashes {
			pc, err := object.GetCommit(c.git.Storer, h)
			if err != nil {
				return err
			}
			t, err := pc.Tree()
			if err != nil {
				return err
			}
			w.parents = append(w.parents, pc)
			parents = append(parents, t)
		}
		w.parentTrees = parents
		if rules.MaxFileBytes > 0 {
			if err := w.sizes(tree, parents, ""); err != nil {
				return err
			}
			if err := w.sizeRefusal(); err != nil {
				return err
			}
		}
		if len(rules.paths) > 0 {
			if len(parents) == 0 {
				parents = []*object.Tree{nil}
			}
			w.visits = 0
			if err := w.changes(tree, parents, ""); err != nil {
				return err
			}
			if w.found > 0 {
				return fmt.Errorf("%w: %s, changed in %s, matches %q%s", ErrProtectedPath, refusalText(w.path), w.name, rules.protecting(w.path), andMore(w.found))
			}
		}
	}
	if rules.message != nil && !c.noWords && len(cm.ParentHashes) < 2 && !rules.message.MatchString(cm.Message) {
		return fmt.Errorf("%w: %s %q doesn't match this repository's pattern %s", ErrCommitMessage, w.name, subjectOf(cm.Message), rules.CommitMessagePattern)
	}
	return nil
}

type commitWalk struct {
	*PushRuleCheck
	ctx     context.Context
	rules   *compiledPushRules
	name    string
	commit  *object.Commit
	parents []*object.Commit
	bases   []*object.Tree
	based   bool

	parentTrees []*object.Tree
	held        map[plumbing.Hash]bool

	visits int
	// The first offence and how many there are.
	path  string
	size  int64
	found int
}

func (w *commitWalk) visit(prefix string) error {
	w.visits++
	if w.visits > maxTreeVisits || len(prefix) > maxTreePath {
		return fmt.Errorf("%w: %s has more folders than this repository's push rules can go through", ErrTooMuchToCheck, w.name)
	}
	return w.ctx.Err()
}

func (w *commitWalk) offends(path string) bool {
	w.found++
	if w.found == 1 {
		w.path = path
	}
	return w.found == 1
}

func (c *compiledPushRules) overLimit(size int64, found int) string {
	limit, got := fileSize(c.MaxFileBytes), fileSize(size)
	if limit == got {
		limit, got = fmt.Sprintf("%d bytes", c.MaxFileBytes), fmt.Sprintf("%d bytes", size)
	}
	return fmt.Sprintf("%s, over this repository's limit of %s%s; remove it from the commit or use Git LFS", got, limit, andMore(found))
}

func (w *commitWalk) sizeRefusal() error {
	if w.found == 0 {
		return nil
	}
	return fmt.Errorf("%w: %s in %s is %s", ErrFileTooLarge, refusalText(w.path), w.name, w.rules.overLimit(w.size, w.found))
}

// refuseHidden refuses an entry that isn't a folder but names one: go-git follows a path through it, so what it holds
// would show up without being judged.
func (w *commitWalk) refuseHidden(e object.TreeEntry, path string) error {
	hidden, known := w.hidden[e.Hash]
	if !known {
		var err error
		if hidden, err = isTree(w.git, e.Hash); err != nil {
			return err
		}
		w.hidden[e.Hash] = hidden
	}
	if hidden {
		return fmt.Errorf("%w: %s lists the folder %s as something else", ErrMalformedTree, w.name, refusalText(path))
	}
	return nil
}

// parentsHold tells whether a parent has the file anywhere, so moving one that predates the limit isn't adding it. It
// is asked only about files over the limit, since it reads the parents' whole trees.
func (w *commitWalk) parentsHold(h plumbing.Hash) (bool, error) {
	if w.held != nil {
		return w.held[h], nil
	}
	w.held = map[plumbing.Hash]bool{}
	seen := map[plumbing.Hash]bool{}
	var todo []plumbing.Hash
	for _, t := range w.parentTrees {
		todo = append(todo, t.Hash)
	}
	for len(todo) > 0 {
		next := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if seen[next] {
			continue
		}
		seen[next] = true
		if err := w.visit(""); err != nil {
			return false, err
		}
		t, err := object.GetTree(w.git.Storer, next)
		if err != nil {
			return false, err
		}
		for _, e := range t.Entries {
			switch e.Mode {
			case filemode.Submodule:
			case filemode.Dir:
				todo = append(todo, e.Hash)
			default:
				w.held[e.Hash] = true
			}
		}
	}
	return w.held[h], nil
}

// sizes looks at the files no parent holds in the same folder. bases are that folder's trees in the parents.
func (w *commitWalk) sizes(tree *object.Tree, bases []*object.Tree, prefix string) error {
	if err := w.visit(prefix); err != nil {
		return err
	}
	// Nothing checks what a submodule entry names, and a file entry can name a tree, so a hash is known only as the kind of
	// entry that was judged.
	type entry struct {
		hash plumbing.Hash
		kind filemode.FileMode
	}
	kindOf := func(e object.TreeEntry) entry {
		if e.Mode == filemode.Dir || e.Mode == filemode.Submodule {
			return entry{e.Hash, e.Mode}
		}
		return entry{e.Hash, filemode.Regular}
	}
	known := map[entry]bool{}
	for _, b := range bases {
		if b.Hash == tree.Hash {
			return nil
		}
		for _, e := range b.Entries {
			known[kindOf(e)] = true
		}
	}
	for _, e := range tree.Entries {
		if known[kindOf(e)] {
			continue
		}
		if e.Mode != filemode.Dir {
			if err := w.refuseHidden(e, prefix+e.Name); err != nil {
				return err
			}
			if e.Mode == filemode.Submodule {
				continue
			}
			size, err := w.sizeOf(e.Hash)
			if err != nil {
				return err
			}
			if size <= w.rules.MaxFileBytes {
				continue
			}
			held, err := w.parentsHold(e.Hash)
			if err != nil {
				return err
			}
			if !held && w.offends(prefix+e.Name) {
				w.size = size
			}
			continue
		}
		sub, err := object.GetTree(w.git.Storer, e.Hash)
		if err != nil {
			return err
		}
		var subBases []*object.Tree
		for _, b := range bases {
			t, err := w.subtree(entryNamed(b, e.Name))
			if err != nil {
				return err
			}
			if t != nil {
				subBases = append(subBases, t)
			}
		}
		if err := w.sizes(sub, subBases, prefix+e.Name+"/"); err != nil {
			return err
		}
	}
	return nil
}

func (w *commitWalk) sizeOf(h plumbing.Hash) (int64, error) {
	if size, ok := w.blobSize[h]; ok {
		return size, nil
	}
	size, err := objectSize(w.git.Storer, h)
	if err == nil {
		w.blobSize[h] = size
	}
	return size, err
}

// changes looks at every path whose value isn't the same in tree and all parents. Any of them may be nil, for a folder
// that side doesn't have.
func (w *commitWalk) changes(tree *object.Tree, parents []*object.Tree, prefix string) error {
	if err := w.visit(prefix); err != nil {
		return err
	}
	now := make(map[string]object.TreeEntry)
	var names []string
	if tree != nil {
		for _, e := range tree.Entries {
			// Readers disagree on which of two entries with one name counts, so neither may hide the other.
			if _, twice := now[e.Name]; twice {
				return fmt.Errorf("%w: %s lists %s twice", ErrMalformedTree, w.name, refusalText(prefix+e.Name))
			}
			now[e.Name] = e
			names = append(names, e.Name)
		}
	}
	was := make([]map[string]object.TreeEntry, len(parents))
	for i, p := range parents {
		was[i] = make(map[string]object.TreeEntry)
		if p == nil {
			continue
		}
		for _, e := range p.Entries {
			if _, listed := now[e.Name]; !listed {
				now[e.Name] = object.TreeEntry{}
				names = append(names, e.Name)
			}
			was[i][e.Name] = e
		}
	}
	for _, name := range names {
		e, olds := now[name], make([]object.TreeEntry, len(parents))
		same, came, folder := true, !e.Hash.IsZero(), e.Mode == filemode.Dir
		for i := range parents {
			olds[i] = was[i][name]
			same = same && sameValue(olds[i], e)
			came = came && !sameValue(olds[i], e)
			folder = folder || olds[i].Mode == filemode.Dir
		}
		if same {
			continue
		}
		path := prefix + name
		if came && e.Mode != filemode.Dir {
			if err := w.refuseHidden(e, path); err != nil {
				return err
			}
			// A later push can bring a tree with the submodule's hash, and go-git would then follow the path into it.
			if pattern := w.rules.standingFor(path); pattern != "" && e.Mode == filemode.Submodule {
				return fmt.Errorf("%w: the submodule %s in %s stands in for %q", ErrProtectedPath, refusalText(path), w.name, pattern)
			}
		}
		if folder {
			sub, err := w.subtree(e)
			if err != nil {
				return err
			}
			subParents := make([]*object.Tree, len(parents))
			for i := range olds {
				if subParents[i], err = w.subtree(olds[i]); err != nil {
					return err
				}
			}
			if err := w.changes(sub, subParents, path+"/"); err != nil {
				return err
			}
		}
		if w.rules.protecting(path) == "" {
			continue
		}
		files := make([]object.TreeEntry, len(olds))
		for i := range olds {
			files[i] = asFile(olds[i])
		}
		changed, err := w.changed(asFile(e), files, path)
		if err != nil {
			return err
		}
		if changed {
			w.offends(path)
		}
	}
	return nil
}

// changed tells whether the commit's author changed the file at path. A merge didn't when it took the side that had
// changed it since the merge base; where that has no single answer it did.
func (w *commitWalk) changed(now object.TreeEntry, was []object.TreeEntry, path string) (bool, error) {
	differs := 0
	for _, old := range was {
		if !sameValue(old, now) {
			differs++
		}
	}
	if differs == 0 {
		return false, nil
	}
	if differs == len(was) || len(was) != 2 {
		return true, nil
	}
	if err := w.loadBases(); err != nil {
		return false, err
	}
	for _, b := range w.bases {
		base, err := w.fileAt(b, path)
		if err != nil {
			return false, err
		}
		var want object.TreeEntry
		switch {
		case sameValue(was[0], base):
			want = was[1]
		case sameValue(was[1], base):
			want = was[0]
		default:
			return true, nil
		}
		if !sameValue(want, now) {
			return true, nil
		}
	}
	return false, nil
}

// loadBases leaves one nil tree for parents with unrelated histories.
func (w *commitWalk) loadBases() error {
	if w.based {
		return nil
	}
	commits, err := mergeBases(w.git, w.parents[0], w.parents[1])
	if err != nil {
		return err
	}
	for _, c := range commits {
		t, err := c.Tree()
		if err != nil {
			return err
		}
		w.bases = append(w.bases, t)
	}
	if len(commits) == 0 {
		w.bases = []*object.Tree{nil}
	}
	w.based = true
	return nil
}

func (w *commitWalk) fileAt(tree *object.Tree, path string) (object.TreeEntry, error) {
	for {
		dir, rest, nested := strings.Cut(path, "/")
		e := entryNamed(tree, dir)
		if !nested {
			return asFile(e), nil
		}
		sub, err := w.subtree(e)
		if err != nil || sub == nil {
			return object.TreeEntry{}, err
		}
		tree, path = sub, rest
	}
}

// subtree is nil for anything but a folder.
func (w *commitWalk) subtree(e object.TreeEntry) (*object.Tree, error) {
	if e.Mode != filemode.Dir {
		return nil, nil
	}
	return object.GetTree(w.git.Storer, e.Hash)
}

func entryNamed(tree *object.Tree, name string) object.TreeEntry {
	if tree != nil {
		for _, e := range tree.Entries {
			if e.Name == name {
				return e
			}
		}
	}
	return object.TreeEntry{}
}

func asFile(e object.TreeEntry) object.TreeEntry {
	if e.Mode == filemode.Dir {
		return object.TreeEntry{}
	}
	return e
}

func sameValue(a, b object.TreeEntry) bool { return a.Hash == b.Hash && a.Mode == b.Mode }

func andMore(found int) string {
	if found < 2 {
		return ""
	}
	return fmt.Sprintf(" (and %d more)", found-1)
}

func fileSize(n int64) string { return strings.Replace(FormatBytes(n), "iB", "B", 1) }

func subjectOf(message string) string {
	subject, _, _ := strings.Cut(strings.TrimSpace(message), "\n")
	return refusalText(subject)
}

// refusalText is safe to print on a pusher's terminal, on one line.
func refusalText(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	if r := []rune(s); len(r) > maxRefusalText {
		return string(r[:maxRefusalText]) + "…"
	}
	return s
}
