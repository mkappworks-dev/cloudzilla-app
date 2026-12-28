package service

import (
	"cmp"
	"context"
	"errors"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/symbols"
)

const (
	SymbolDefinitionsMax = 20
	SymbolReferencesMax  = 200

	// Files read for their definitions' kinds before the best are kept.
	symbolCandidateFiles = 200
	symbolFolderFiles    = 300
	symbolFolderTimeout  = 3 * time.Second
	symbolLineBefore     = 60
	symbolLineMax        = 240
	// One generated file can define a name thousands of times. The best are chosen from this many of them.
	symbolFileDefinitions = 1000
)

// SymbolQuery asks for the name at a place in a file, or for Name. With both a Path and a Name, the name as that file
// uses it is meant.
type SymbolQuery struct {
	Path string
	// 1-based, and 0-based in UTF-16 units. With a Name, they are for a file that knows it by another spelling.
	Line, Col int
	Name      string
	// MayBuild lets the question start reading the commit's files. A visitor may only do that for some commits.
	MayBuild bool
}

type SymbolScope int

const (
	// SymbolsComplete covers every file of the commit, or all of the names's own scope.
	SymbolsComplete SymbolScope = iota
	// SymbolsReading has the open file's places only; asking again gives the rest.
	SymbolsReading
	// SymbolsFolder has the open file's folder only, for Reason.
	SymbolsFolder
)

type SymbolReason int

const (
	SymbolTooLarge SymbolReason = iota + 1
	SymbolBusy
	SymbolVisitor
	SymbolFailed
)

type SymbolPlace struct {
	Path string
	Line int
	// The part of the line that is shown, cut around the name.
	Before, Match, After string
	Kind                 symbols.Kind
	col                  int
}

type SymbolFilePlaces struct {
	Path   string
	Places []SymbolPlace
}

type SymbolAnswer struct {
	// Name is empty when there is no name at the place asked for.
	Name string
	// Here is the place asked for, and has no Line for a query by name.
	Here symbols.Position
	// Local is set for a name that means something in one file only.
	Local           bool
	Definitions     []SymbolPlace
	MoreDefinitions bool
	References      []SymbolFilePlaces
	MoreReferences  bool
	Scope           SymbolScope
	Reason          SymbolReason
	Folder          string
	// FolderCut says that some of the folder's files weren't read.
	FolderCut   bool
	Done, Total int
}

func (a *SymbolAnswer) Reading() bool { return a.Scope == SymbolsReading }

func (a *SymbolAnswer) ReferenceCount() int {
	n := 0
	for _, f := range a.References {
		n += len(f.Places)
	}
	return n
}

// Lookup answers for the files of one commit that v opens. A commit it doesn't open is ErrRefNotFound, as is one that
// isn't there.
func (s *SymbolService) Lookup(ctx context.Context, v RefView, sha string, q SymbolQuery) (*SymbolAnswer, error) {
	hash := plumbing.NewHash(sha)
	repo, err := s.code.openView(ctx, v)
	if err != nil {
		return nil, err
	}
	if !plumbing.IsHash(sha) {
		return nil, ErrRefNotFound
	}
	if sees, err := v.SeesCommit(ctx, hash); err != nil {
		return nil, err
	} else if !sees {
		return nil, ErrRefNotFound
	}
	commit, err := repo.CommitObject(hash)
	if errors.Is(err, plumbing.ErrObjectNotFound) {
		return nil, ErrRefNotFound
	}
	if err != nil {
		return nil, err
	}

	target, found, err := s.target(ctx, commit, q)
	if err != nil {
		return nil, err
	}
	if !found {
		if q.Name == "" {
			return &SymbolAnswer{}, nil
		}
		target = symbols.Target{Name: q.Name}
	}
	l := &symbolLookup{
		svc: s, repo: repo, commit: commit, repoID: v.repoID(), target: target, openPath: q.Path, blobs: map[string]plumbing.Hash{},
		answer: SymbolAnswer{Name: target.Name, Local: target.Local},
	}
	if q.Name == "" {
		l.answer.Here = target.Position
	}
	if target.Local {
		l.openFile()
		return l.finish(ctx)
	}
	if err := l.search(ctx, v.repo, q.MayBuild); err != nil {
		return nil, err
	}
	return l.finish(ctx)
}

func (s *SymbolService) target(ctx context.Context, commit *object.Commit, q SymbolQuery) (symbols.Target, bool, error) {
	if q.Path == "" || symbols.Language(q.Path) == "" {
		return symbols.Target{}, false, nil
	}
	file, err := commit.File(q.Path)
	if errors.Is(err, object.ErrFileNotFound) {
		return symbols.Target{}, false, nil
	}
	if err != nil {
		return symbols.Target{}, false, err
	}
	if file.Size > symbols.MaxBytes {
		return symbols.Target{}, false, nil
	}
	content, err := file.Contents()
	if err != nil {
		return symbols.Target{}, false, err
	}
	var t symbols.Target
	var found bool
	if q.Name != "" {
		t, found, err = symbols.Named(ctx, q.Path, []byte(content), q.Name)
	}
	if err == nil && !found && q.Line > 0 {
		t, found, err = symbols.At(ctx, q.Path, []byte(content), q.Line, q.Col)
	}
	if symbols.Skipped(err) {
		return t, false, nil
	}
	return t, found, err
}

type symbolLookup struct {
	svc      *SymbolService
	repo     *gogit.Repository
	commit   *object.Commit
	repoID   int64
	target   symbols.Target
	openPath string
	answer   SymbolAnswer
	// Content by path, for the files that answered.
	blobs map[string]plumbing.Hash

	definitions []SymbolPlace
	references  []SymbolPlace
}

func (l *symbolLookup) add(filePath string, f symbols.File) {
	for _, d := range f.Definitions[:min(len(f.Definitions), symbolFileDefinitions)] {
		l.definitions = append(l.definitions, SymbolPlace{Path: filePath, Line: d.Line, Kind: d.Kind, col: d.Col})
	}
	if len(l.definitions) > 2*symbolFileDefinitions {
		l.sortDefinitions()
		l.definitions = l.definitions[:SymbolDefinitionsMax+1]
	}
	for _, r := range f.References {
		if len(l.references) > SymbolReferencesMax {
			break
		}
		l.references = append(l.references, SymbolPlace{Path: filePath, Line: r.Line, col: r.Col})
	}
}

func (l *symbolLookup) openFile() {
	l.add(l.openPath, l.target.Places)
}

func (l *symbolLookup) search(ctx context.Context, repo *model.Repository, mayBuild bool) error {
	s := l.svc
	key := symbolCommit{l.repoID, l.commit.Hash}
	listing, err := s.listing(ctx, l.repoID, l.repo, l.commit)
	if err != nil {
		return err
	}
	if listing.tooLarge {
		return l.searchFolder(ctx, SymbolTooLarge)
	}
	build := s.building(key)
	if build == nil && !listing.complete.Load() {
		missing, err := s.store.Missing(ctx, l.repoID, listing.blobs())
		switch {
		case err != nil:
			return err
		case len(missing) == 0:
			listing.complete.Store(true)
		case !mayBuild:
			return l.searchFolder(ctx, SymbolVisitor)
		case s.justFailed(key):
			return l.searchFolder(ctx, SymbolFailed)
		default:
			var room bool
			if build, room = s.start(repo, l.commit.Hash, listing, folderOf(l.openPath), len(missing)); !room {
				return l.searchFolder(ctx, SymbolBusy)
			}
		}
	}
	if build != nil && !build.wait(ctx) {
		l.answer.Scope, l.answer.Total, l.answer.Done = SymbolsReading, build.total, int(build.done.Load())
		l.openFile()
		return nil
	}
	return l.searchListing(ctx, listing)
}

func (b *symbolBuild) wait(ctx context.Context) bool {
	timer := time.NewTimer(symbolBuildWait)
	defer timer.Stop()
	select {
	case <-b.ended:
	case <-timer.C:
	case <-ctx.Done():
	}
	return b.listing.complete.Load()
}

func folderOf(filePath string) string {
	if dir := path.Dir(filePath); dir != "." {
		return dir
	}
	return ""
}

// searchFolder reads what it needs itself, within limits, instead of waiting for a build.
func (l *symbolLookup) searchFolder(ctx context.Context, why SymbolReason) error {
	l.answer.Scope, l.answer.Reason, l.answer.Folder = SymbolsFolder, why, folderOf(l.openPath)
	tree, err := l.commit.Tree()
	if err != nil {
		return err
	}
	if l.answer.Folder != "" {
		if tree, err = tree.Tree(l.answer.Folder); errors.Is(err, object.ErrDirectoryNotFound) {
			return nil
		} else if err != nil {
			return err
		}
	}
	var files []symbolPath
	for i := range tree.Entries {
		e := &tree.Entries[i]
		if b, ok := symbolEntry(e); ok && len(l.answer.Folder)+1+len(e.Name) <= maxTreePath {
			if len(files) == symbolFolderFiles {
				l.answer.FolderCut = true
				break
			}
			files = append(files, symbolPath{path.Join(l.answer.Folder, e.Name), b})
		}
	}
	listing := newSymbolListing(files)
	l.svc.touch(ctx, l.repoID, listing.blobs())
	limited, cancel := context.WithTimeout(ctx, symbolFolderTimeout)
	defer cancel()
	err = l.svc.read(limited, l.repoID, l.repo, listing, l.answer.Folder, func(int, int) {})
	if err != nil {
		if ctx.Err() != nil || limited.Err() == nil {
			return err
		}
		l.answer.FolderCut = true
	}
	return l.searchListing(ctx, listing)
}

func (l *symbolLookup) searchListing(ctx context.Context, listing *symbolListing) error {
	l.openFile()
	keys := l.keys()
	defining, err := l.svc.store.Defining(ctx, l.repoID, keys)
	if err != nil {
		return err
	}
	files, more := l.nearest(listing, defining, symbolCandidateFiles)
	l.answer.MoreDefinitions = more
	if err := l.load(ctx, files, func(p string, f symbols.File) {
		l.add(p, symbols.File{Definitions: f.Definitions})
	}); err != nil {
		return err
	}
	using, err := l.svc.store.Using(ctx, l.repoID, keys)
	if err != nil {
		return err
	}
	// Each file has at least one reference, so more files than this can't be shown.
	files, more = l.nearest(listing, using, SymbolReferencesMax+1)
	l.answer.MoreReferences = more
	const batch = 50
	for len(files) > 0 && len(l.references) <= SymbolReferencesMax {
		n := min(len(files), batch)
		if err := l.load(ctx, files[:n], func(p string, f symbols.File) {
			l.add(p, symbols.File{References: f.References})
		}); err != nil {
			return err
		}
		files = files[n:]
	}
	return nil
}

func (l *symbolLookup) keys() []int64 {
	families := symbols.Families()
	if f := symbols.Family(l.openPath); f != "" {
		families = []string{f}
	}
	keys := make([]int64, len(families))
	for i, f := range families {
		keys[i] = symbols.Key(l.repoID, f, l.target.Name)
	}
	return keys
}

// nearest is where the content found is in this commit, closest to the open file first. Content that isn't in the
// commit is dropped here, which is what keeps another branch's names out of the answer. The open file is left out,
// because its places are known already.
func (l *symbolLookup) nearest(listing *symbolListing, found []store.SymbolBlob, limit int) (files []symbolPath, more bool) {
	for _, b := range found {
		for _, p := range listing.paths[b] {
			if p != l.openPath || len(l.target.Places.Definitions)+len(l.target.Places.References) == 0 {
				files = append(files, symbolPath{p, b})
			}
		}
	}
	slices.SortFunc(files, func(a, b symbolPath) int { return l.byDistance(a.path, b.path) })
	if len(files) > limit {
		return files[:limit], true
	}
	return files, false
}

func (l *symbolLookup) byDistance(a, b string) int {
	return cmp.Or(cmp.Compare(l.distance(a), l.distance(b)), strings.Compare(a, b))
}

func (l *symbolLookup) distance(p string) int {
	switch {
	case l.openPath == "":
		return 0
	case p == l.openPath:
		return 0
	case folderOf(p) == folderOf(l.openPath):
		return 1
	}
	return 2
}

func (l *symbolLookup) load(ctx context.Context, files []symbolPath, each func(string, symbols.File)) error {
	blobs := make([]store.SymbolBlob, len(files))
	for i, f := range files {
		blobs[i] = f.SymbolBlob
	}
	data, err := l.svc.store.Data(ctx, l.repoID, blobs)
	if err != nil {
		return err
	}
	for _, f := range files {
		l.blobs[f.path] = f.Blob
		packed := data[f.SymbolBlob]
		if packed.Data == nil {
			continue
		}
		places, err := packed.Find(l.target.Name, symbolFileDefinitions)
		if err != nil {
			return err
		}
		each(f.path, places)
	}
	return nil
}

func (l *symbolLookup) sortDefinitions() {
	rank := func(p SymbolPlace) int {
		switch {
		case l.target.Use.Matches(p.Kind):
			return 0
		case l.target.Use == symbols.AnyUse && p.Kind != symbols.Declaration:
			return 0
		case p.Kind == symbols.Declaration:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(l.definitions, func(x, y SymbolPlace) int {
		return cmp.Or(cmp.Compare(rank(x), rank(y)), l.byDistance(x.Path, y.Path), cmp.Compare(x.Line, y.Line), cmp.Compare(x.col, y.col))
	})
}

func (l *symbolLookup) finish(ctx context.Context) (*SymbolAnswer, error) {
	a := &l.answer
	l.sortDefinitions()
	if len(l.definitions) > SymbolDefinitionsMax {
		l.definitions, a.MoreDefinitions = l.definitions[:SymbolDefinitionsMax], true
	}
	slices.SortStableFunc(l.references, func(x, y SymbolPlace) int {
		return cmp.Or(l.byDistance(x.Path, y.Path), cmp.Compare(x.Line, y.Line), cmp.Compare(x.col, y.col))
	})
	if len(l.references) > SymbolReferencesMax {
		l.references, a.MoreReferences = l.references[:SymbolReferencesMax], true
	}
	if err := l.fillLines(ctx); err != nil {
		return nil, err
	}
	a.Definitions = l.definitions
	for _, r := range l.references {
		if n := len(a.References); n == 0 || a.References[n-1].Path != r.Path {
			a.References = append(a.References, SymbolFilePlaces{Path: r.Path})
		}
		last := &a.References[len(a.References)-1]
		last.Places = append(last.Places, r)
	}
	return a, nil
}

func (l *symbolLookup) fillLines(ctx context.Context) error {
	byPath := map[string][]*SymbolPlace{}
	for _, list := range [][]SymbolPlace{l.definitions, l.references} {
		for i := range list {
			byPath[list[i].Path] = append(byPath[list[i].Path], &list[i])
		}
	}
	for p, places := range byPath {
		if err := ctx.Err(); err != nil {
			return err
		}
		content, err := l.content(p)
		if err != nil {
			return err
		}
		slices.SortFunc(places, func(a, b *SymbolPlace) int { return cmp.Compare(a.Line, b.Line) })
		line := 1
		for _, place := range places {
			for ; line < place.Line; line++ {
				_, content, _ = strings.Cut(content, "\n")
			}
			text, _, _ := strings.Cut(content, "\n")
			place.cut(text, len(l.target.Name))
		}
	}
	return nil
}

// content reads by hash where it can: go-git refuses to look up some paths that a commit can hold.
func (l *symbolLookup) content(p string) (string, error) {
	hash, ok := l.blobs[p]
	if !ok {
		file, err := l.commit.File(p)
		if err != nil {
			return "", err
		}
		return file.Contents()
	}
	blob, err := l.repo.BlobObject(hash)
	if err != nil {
		return "", err
	}
	return object.NewFile(p, filemode.Regular, blob).Contents()
}

// cut keeps the name in view on a line of any length, such as one in a minified file.
func (p *SymbolPlace) cut(line string, width int) {
	line = strings.TrimSuffix(line, "\r")
	start := min(p.col, len(line))
	end := min(start+width, len(line))
	before, after := strings.TrimLeft(line[:start], " \t"), line[end:]
	if len(before) > symbolLineBefore && len(line) > symbolLineMax {
		i := len(before) - symbolLineBefore
		for i < len(before) && !utf8.RuneStart(before[i]) {
			i++
		}
		before = "…" + before[i:]
	}
	if room := max(symbolLineMax-len(before)-width, 0); len(after) > room {
		for room > 0 && !utf8.RuneStart(after[room]) {
			room--
		}
		after = after[:room] + "…"
	}
	p.Before, p.Match, p.After = before, line[start:end], strings.TrimRight(after, " \t")
}

// VisitorMayBuild says whether sha is the tip of a branch or tag that v shows. Anyone may have such a commit read;
// older ones would let a visitor fill the queue with the whole history.
func (s *SymbolService) VisitorMayBuild(ctx context.Context, v RefView, sha string) (bool, error) {
	repo, err := s.code.openView(ctx, v)
	if err != nil {
		return false, err
	}
	tips, err := refTips(repo, func(n plumbing.ReferenceName) bool { return !n.IsBranch() || v.SeesBranch(n.Short()) })
	if err != nil {
		return false, err
	}
	return slices.Contains(tips, plumbing.NewHash(sha)), nil
}
