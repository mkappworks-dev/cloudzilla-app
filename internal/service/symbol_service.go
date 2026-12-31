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

	symbolCandidateFiles  = 200
	symbolFolderFiles     = 300
	symbolFolderTimeout   = 3 * time.Second
	symbolLineBefore      = 60
	symbolLineMax         = 240
	symbolFileDefinitions = 1000
)

type SymbolQuery struct {
	Path      string
	Line, Col int
	Name      string
	Kind      symbols.Kind
	MayBuild  bool
	// Whose limits this counts towards.
	Person string
}

type SymbolScope int

const (
	SymbolsComplete SymbolScope = iota
	SymbolsReading
	SymbolsFolder
)

type SymbolReason int

const (
	SymbolTooLarge SymbolReason = iota + 1
	SymbolBusy
	SymbolVisitor
	SymbolFailed
	SymbolOwnBusy
)

type SymbolPlace struct {
	Path                 string
	Line                 int
	Before, Match, After string
	Kind                 symbols.Kind
	col                  int
}

type SymbolFilePlaces struct {
	Path   string
	Places []SymbolPlace
}

type SymbolReach struct {
	Scope       SymbolScope
	Reason      SymbolReason
	Folder      string
	FolderCut   bool
	Done, Total int
}

func (r *SymbolReach) Reading() bool { return r.Scope == SymbolsReading }

type SymbolAnswer struct {
	SymbolReach
	Name            string
	Here            symbols.Position
	Local           bool
	Definitions     []SymbolPlace
	MoreDefinitions bool
	References      []SymbolFilePlaces
	MoreReferences  bool
}

func (a *SymbolAnswer) ReferenceCount() int {
	n := 0
	for _, f := range a.References {
		n += len(f.Places)
	}
	return n
}

func (s *SymbolService) Lookup(ctx context.Context, v RefView, sha string, q SymbolQuery) (*SymbolAnswer, error) {
	repo, commit, err := s.commit(ctx, v, sha)
	if err != nil {
		return nil, err
	}
	target, found, err := s.target(ctx, repo, commit, q)
	if err != nil {
		return nil, err
	}
	if !found {
		if q.Name == "" {
			return &SymbolAnswer{}, nil
		}
		target = symbols.Target{Name: q.Name}
	}
	if q.Kind != "" {
		target.Use = symbols.AnyUse
	}
	l := &symbolLookup{
		svc: s, kind: q.Kind, repo: repo, commit: commit, repoID: v.repoID(), target: target, openPath: q.Path, blobs: map[string]plumbing.Hash{},
		answer: SymbolAnswer{Name: target.Name, Local: target.Local},
	}
	if q.Name == "" {
		l.answer.Here = target.Position
	}
	if target.Local {
		l.openFile()
		return l.finish(ctx)
	}
	reach, listing, err := s.cover(ctx, v, repo, commit, q.Path, q.MayBuild, q.Person)
	if err != nil {
		return nil, err
	}
	l.answer.SymbolReach = reach
	if reach.Reading() {
		l.openFile()
	} else if err := l.searchListing(ctx, listing); err != nil {
		return nil, err
	}
	return l.finish(ctx)
}

func (s *SymbolService) commit(ctx context.Context, v RefView, sha string) (*gogit.Repository, *object.Commit, error) {
	hash := plumbing.NewHash(sha)
	repo, err := s.code.openView(ctx, v)
	if err != nil {
		return nil, nil, err
	}
	if !plumbing.IsHash(sha) {
		return nil, nil, ErrRefNotFound
	}
	if sees, err := v.SeesCommit(ctx, hash); err != nil {
		return nil, nil, err
	} else if !sees {
		return nil, nil, ErrRefNotFound
	}
	commit, err := repo.CommitObject(hash)
	if errors.Is(err, plumbing.ErrObjectNotFound) {
		return nil, nil, ErrRefNotFound
	}
	return repo, commit, err
}

func symbolFile(repo *gogit.Repository, commit *object.Commit, filePath string) (plumbing.Hash, error) {
	tree, err := commit.Tree()
	if err != nil {
		return plumbing.ZeroHash, err
	}
	entry, err := tree.FindEntry(filePath)
	if err != nil {
		return plumbing.ZeroHash, object.ErrFileNotFound
	}
	if _, ok := symbolEntry(entry); !ok {
		return plumbing.ZeroHash, symbols.ErrUnsupported
	}
	size, err := objectSize(repo.Storer, entry.Hash)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	if size > symbols.MaxBytes {
		return plumbing.ZeroHash, symbols.ErrTooLarge
	}
	return entry.Hash, nil
}

func (s *SymbolService) target(ctx context.Context, repo *gogit.Repository, commit *object.Commit, q SymbolQuery) (t symbols.Target, found bool, err error) {
	if q.Path == "" || symbols.Language(q.Path) == "" {
		return t, false, nil
	}
	hash, err := symbolFile(repo, commit, q.Path)
	if errors.Is(err, symbols.ErrTooLarge) && q.Name == "" {
		return t, false, err
	}
	if errors.Is(err, object.ErrFileNotFound) || symbols.Skipped(err) {
		return t, false, nil
	}
	if err != nil {
		return t, false, err
	}
	ctx, done, err := s.parseTurn(ctx, symbolLookups, q.Person)
	if err != nil {
		return t, false, err
	}
	defer done()
	content, err := readSymbolBlob(repo, hash)
	if errors.Is(err, errSymbolSkip) {
		return t, false, nil
	}
	if err != nil {
		return t, false, err
	}
	if q.Name != "" {
		t, found, err = symbols.Named(ctx, q.Path, content, q.Name)
	}
	if err == nil && !found && q.Line > 0 {
		t, found, err = symbols.At(ctx, q.Path, content, q.Line, q.Col)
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
	kind     symbols.Kind
	answer   SymbolAnswer
	blobs    map[string]plumbing.Hash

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

func (s *SymbolService) cover(ctx context.Context, v RefView, repo *gogit.Repository, commit *object.Commit, openPath string, mayBuild bool, person string) (SymbolReach, *symbolListing, error) {
	key := symbolCommit{v.repoID(), commit.Hash}
	folder := func(why SymbolReason) (SymbolReach, *symbolListing, error) {
		return s.coverFolder(ctx, v.repo, commit, openPath, why, person)
	}
	listing, err := s.listing(ctx, key.repoID, repo, commit)
	if err != nil {
		return SymbolReach{}, nil, err
	}
	if listing.tooLarge {
		return folder(SymbolTooLarge)
	}
	build := s.building(key)
	if build == nil && !listing.complete.Load() {
		missing, err := s.store.Missing(ctx, key.repoID, listing.blobs())
		switch {
		case err != nil:
			return SymbolReach{}, nil, err
		case len(missing) == 0:
			listing.complete.Store(true)
		case !mayBuild:
			return folder(SymbolVisitor)
		case s.justFailed(key):
			return folder(SymbolFailed)
		default:
			var refused SymbolReason
			if build, refused = s.start(v.repo, commit.Hash, listing, folderOf(openPath), len(missing), person); refused != 0 {
				return folder(refused)
			}
		}
	}
	if build != nil && !build.wait(ctx) {
		return SymbolReach{Scope: SymbolsReading, Total: build.total, Done: int(build.done.Load())}, listing, nil
	}
	return SymbolReach{}, listing, nil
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

func (s *SymbolService) coverFolder(ctx context.Context, repo *model.Repository, commit *object.Commit, openPath string, why SymbolReason, person string) (SymbolReach, *symbolListing, error) {
	reach := SymbolReach{Scope: SymbolsFolder, Reason: why, Folder: folderOf(openPath)}
	tree, err := commit.Tree()
	if err != nil {
		return reach, nil, err
	}
	if reach.Folder != "" {
		if tree, err = tree.Tree(reach.Folder); errors.Is(err, object.ErrDirectoryNotFound) {
			return reach, newSymbolListing(nil), nil
		} else if err != nil {
			return reach, nil, err
		}
	}
	var files []symbolPath
	for i := range tree.Entries {
		e := &tree.Entries[i]
		if b, ok := symbolEntry(e); ok && len(reach.Folder)+1+len(e.Name) <= maxTreePath {
			if len(files) == symbolFolderFiles {
				reach.FolderCut = true
				break
			}
			files = append(files, symbolPath{path.Join(reach.Folder, e.Name), b})
		}
	}
	listing := newSymbolListing(files)
	s.touch(ctx, repo.ID, listing.blobs())
	missing, err := s.store.Missing(ctx, repo.ID, listing.blobs())
	if err != nil || len(missing) == 0 {
		return reach, listing, err
	}
	metered, done, err := s.parseTurn(ctx, symbolFolders, person)
	if err != nil {
		return reach, nil, err
	}
	defer done()
	limited, cancel := context.WithTimeout(metered, symbolFolderTimeout)
	defer cancel()
	objects, err := s.openForReading(ctx, repo)
	if err != nil {
		return reach, nil, err
	}
	err = s.read(limited, repo.ID, objects, listing, reach.Folder, func(int, int) {})
	if err != nil {
		if ctx.Err() != nil || limited.Err() == nil {
			return reach, nil, err
		}
		reach.FolderCut = true
	}
	return reach, listing, nil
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
		case l.kind != "" && p.Kind == l.kind && p.Path == l.openPath:
			return -1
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
