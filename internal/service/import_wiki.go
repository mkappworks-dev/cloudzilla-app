package service

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-git/go-billy/v5/osfs"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/storage/filesystem"

	"github.com/mkappworks-dev/cloudzilla-app/internal/markdown"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// wiki brings the whole wiki or nothing: it is prepared aside and moved into place in one rename.
func (r *recordImporter) wiki(ctx context.Context) error {
	it := model.ImportItem{Kind: model.ImportWikiPage, Key: importListingKey}
	settled, err := r.s.items.Settled(ctx, r.repo.ID, it.Kind, []string{it.Key})
	if err != nil || len(settled) > 0 {
		return err
	}
	dir := filepath.Join(r.s.root, importTmpDirName, r.run.job.ID+"-wiki")
	defer func() { _ = os.RemoveAll(dir) }()
	if err := os.RemoveAll(dir); err != nil {
		return err
	}

	to, err := r.s.repo.ownWikiDir(ctx, r.repo.OwnerName, r.repo.Name)
	if err != nil {
		return err
	}
	if to == "" {
		return r.problem(ctx, it, "Another repository here holds this wiki's place.")
	}
	if pathTaken(to) {
		// The cursor is the wiki's last commit, noted before a move that a stop may have hidden from us.
		if r.run.job.Cursor != "" && hasCommit(to, r.run.job.Cursor) {
			return r.s.items.Done(ctx, r.repo.ID, it)
		}
		it.State, it.Reason = model.ImportItemLeftOut, "Someone saved a wiki page here before the wiki arrived."
		return r.s.items.Note(ctx, r.repo.ID, it)
	}

	reason, found, err := r.cloneWiki(ctx, dir)
	switch {
	case err != nil:
		return err
	case reason != "":
		return r.problem(ctx, it, reason)
	case !found:
		return r.s.items.Done(ctx, r.repo.ID, it)
	}
	w, err := r.openImportedWiki(ctx, dir)
	if errors.Is(err, errWikiTooLarge) {
		return r.problem(ctx, it, "It has more files or folders than a wiki can have here.")
	}
	if err != nil {
		return err
	}
	tip, err := w.adapt(ctx)
	if err != nil {
		return err
	}
	size, err := DirSize(dir)
	if err != nil {
		return err
	}
	if reason, err := r.noSpace(ctx, size); err != nil {
		return err
	} else if reason != "" {
		return r.problem(ctx, it, reason)
	}
	for _, note := range w.items {
		if err := r.s.items.Note(ctx, r.repo.ID, note); err != nil {
			return err
		}
	}
	// at also finds out where the repository is by now.
	if err := r.at(ctx, r.run.job.Stage, tip.String()); err != nil {
		return err
	}
	if to, err = r.s.repo.ownWikiDir(ctx, r.repo.OwnerName, r.repo.Name); err != nil {
		return err
	}
	if to == "" || pathTaken(to) {
		it.State, it.Reason = model.ImportItemLeftOut, "Someone saved a wiki page here before the wiki arrived."
		return r.s.items.Note(ctx, r.repo.ID, it)
	}
	if err := os.Rename(dir, to); err != nil {
		return err
	}
	r.s.repo.quota.Recompute(r.repo)
	return r.s.items.Done(ctx, r.repo.ID, it)
}

func hasCommit(dir, sha string) bool {
	repo, err := gogit.PlainOpen(dir)
	if err != nil || !plumbing.IsHash(sha) {
		return false
	}
	_, err = repo.CommitObject(plumbing.NewHash(sha))
	return err == nil
}

// cloneWiki leaves the wiki in dir with nothing but the branch main. found is false when the source has none.
func (r *recordImporter) cloneWiki(ctx context.Context, dir string) (reason string, found bool, err error) {
	job, name := r.run.job, importProviderName(r.run.job.Provider)
	guard := r.s.guard(r.origin)
	cloneCtx, cancel := r.s.jobContext(withImportGuard(ctx, guard))
	defer cancel()
	address := r.origin.String() + r.sourcePath + ".wiki.git"
	branch, err := cloneForImport(cloneCtx, dir, address, importAuth(job.AuthUsername, r.run.token.reveal()), r.run.progress)
	switch {
	case err == nil:
	case ctx.Err() != nil:
		return "", false, context.Cause(ctx)
	case errors.Is(err, ErrImportEmptySource), errors.Is(err, transport.ErrRepositoryNotFound):
		return "", false, nil
	case errors.Is(err, transport.ErrAuthenticationRequired), errors.Is(err, transport.ErrAuthorizationFailed):
		return name + " doesn't let this token read the wiki.", false, nil
	default:
		return r.s.failureMessage(cloneCtx, job, guard, err), false, nil
	}
	repo, err := gogit.PlainOpen(dir)
	if err != nil {
		return "", false, err
	}
	tip, err := repo.Reference(plumbing.NewBranchReferenceName(branch), true)
	if err != nil {
		return "", false, err
	}
	refs, err := repo.References()
	if err != nil {
		return "", false, err
	}
	var drop []plumbing.ReferenceName
	if err := refs.ForEach(func(ref *plumbing.Reference) error {
		if ref.Name() != plumbing.HEAD {
			drop = append(drop, ref.Name())
		}
		return nil
	}); err != nil {
		return "", false, err
	}
	for _, name := range drop {
		if err := repo.Storer.RemoveReference(name); err != nil {
			return "", false, err
		}
	}
	main := plumbing.NewBranchReferenceName("main")
	if err := repo.Storer.SetReference(plumbing.NewHashReference(main, tip.Hash())); err != nil {
		return "", false, err
	}
	return "", true, repo.Storer.SetReference(plumbing.NewSymbolicReference(plumbing.HEAD, main))
}

type importedWiki struct {
	r     *recordImporter
	repo  *gogit.Repository
	tip   *object.Commit
	files map[string]plumbing.Hash
	// The new name of each page by its path at the source.
	slugs map[string]string
	// Slugs by path and by last part, both as a link may spell them.
	byPath, byBase map[string]string
	usedImages     map[string]bool
	items          []model.ImportItem
}

func (r *recordImporter) openImportedWiki(ctx context.Context, dir string) (*importedWiki, error) {
	// Above the threshold go-git reads a blob from the pack instead of holding it in memory.
	repo, err := gogit.Open(filesystem.NewStorageWithOptions(osfs.New(dir), cache.NewObjectLRUDefault(), filesystem.Options{LargeObjectThreshold: importMaxBodyBytes}), nil)
	if err != nil {
		return nil, err
	}
	w := &importedWiki{r: r, repo: repo, byPath: map[string]string{}, byBase: map[string]string{}, usedImages: map[string]bool{}}
	if w.tip, err = wikiHeadCommit(repo); err != nil {
		return nil, err
	}
	if w.files, _, err = wikiFiles(ctx, repo, w.tip); err != nil {
		return nil, err
	}
	for file, hash := range w.files {
		if size, err := repo.Storer.EncodedObjectSize(hash); err != nil {
			return nil, err
		} else if _, page := wikiPageName(file); (page || file == ".order") && size > importMaxBodyBytes {
			delete(w.files, file)
			w.leaveOut(file, "The page is larger than 1 MB.")
		}
	}
	w.slugs = importedWikiSlugs(w.files)
	for _, file := range w.pages() {
		name, _ := wikiPageName(file)
		if key := wikiLinkKey(name); w.byPath[key] == "" {
			w.byPath[key] = w.slugs[file]
		}
		if key := wikiLinkKey(path.Base(name)); w.byBase[key] == "" {
			w.byBase[key] = w.slugs[file]
		}
	}
	return w, nil
}

func (w *importedWiki) leaveOut(file, reason string) {
	w.items = append(w.items, model.ImportItem{Kind: model.ImportWikiPage, Key: importItemKey(file), State: model.ImportItemLeftOut, Reason: reason, SourceURL: w.pageURL(file)})
}

func (w *importedWiki) pages() []string {
	files := make([]string, 0, len(w.slugs))
	for file := range w.slugs {
		files = append(files, file)
	}
	slices.Sort(files)
	return files
}

func wikiLinkKey(name string) string { return strings.ToLower(strings.ReplaceAll(name, " ", "-")) }

const maxWikiSlugLen = 100

var (
	wikiSlugRe    = regexp.MustCompile(`^[A-Za-z0-9_-]{1,100}$`)
	wikiSlugGapRe = regexp.MustCompile(`[^A-Za-z0-9_]+`)
	// The wiki's own addresses, which a page can't have.
	wikiReserved = map[string]bool{"new": true, "order": true}
)

// importedWikiSlugs keeps every name that is valid here and finds a free one for each of the others.
func importedWikiSlugs(files map[string]plumbing.Hash) map[string]string {
	slugs, taken := map[string]string{}, map[string]bool{}
	var others []string
	for file := range files {
		name, page := wikiPageName(file)
		switch {
		case !page:
		case name+".md" == file && wikiSlugRe.MatchString(name) && !wikiReserved[name]:
			slugs[file], taken[name] = name, true
		default:
			others = append(others, file)
		}
	}
	// GitLab's start page.
	if slugs["home.md"] != "" && !taken["Home"] {
		delete(taken, "home")
		slugs["home.md"], taken["Home"] = "Home", true
	}
	slices.Sort(others)
	for _, file := range others {
		name, _ := wikiPageName(file)
		base := strings.Trim(wikiSlugGapRe.ReplaceAllString(name, "-"), "-")
		if base == "" || wikiReserved[base] {
			base = strings.Trim(base+"-page", "-")
		}
		base = clip(base, maxWikiSlugLen)
		slug := base
		for n := 2; taken[slug]; n++ {
			suffix := "-" + strconv.Itoa(n)
			slug = clip(base, maxWikiSlugLen-len(suffix)) + suffix
		}
		slugs[file], taken[slug] = slug, true
	}
	return slugs
}

// adapt adds up to two commits: one that only renames, so that each page's history goes on under its old name, and one
// that changes texts. What is no page leaves the current version and stays in the history.
func (w *importedWiki) adapt(ctx context.Context) (plumbing.Hash, error) {
	r := w.r
	user, err := r.s.repo.users.GetByID(ctx, r.run.job.UserID)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	author := commitAuthorFor(r.s.repo.noreplyHost, user)
	pages := map[string]plumbing.Hash{}
	if order, ok := w.files[".order"]; ok {
		pages[".order"] = order
	}
	for file, slug := range w.slugs {
		pages[slug+".md"] = w.files[file]
	}
	tip, err := w.commit(ctx, w.tip.Hash, w.tip.TreeHash, pages, author, "Adapt page names to this wiki")
	if err != nil {
		return tip, err
	}
	renamed, err := w.repo.CommitObject(tip)
	if err != nil {
		return tip, err
	}
	for _, file := range w.pages() {
		if ctx.Err() != nil {
			return tip, context.Cause(ctx)
		}
		hash, err := w.adaptText(ctx, file)
		if err != nil {
			return tip, err
		}
		pages[w.slugs[file]+".md"] = hash
		w.items = append(w.items, model.ImportItem{Kind: model.ImportWikiPage, Key: importItemKey(file), State: model.ImportItemDone, SourceURL: w.pageURL(file)})
	}
	if tip, err = w.commit(ctx, tip, renamed.TreeHash, pages, author, "Adapt links and images to this wiki"); err != nil {
		return tip, err
	}
	for _, file := range slices.Sorted(maps.Keys(w.files)) {
		if w.slugs[file] == "" && file != ".order" && !w.usedImages[file] {
			w.leaveOut(file, "Only Markdown pages are shown here. The file is in the wiki's history.")
		}
	}
	return tip, w.repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName("main"), tip))
}

func (w *importedWiki) commit(ctx context.Context, parent, parentTree plumbing.Hash, files map[string]plumbing.Hash, author GitAuthor, message string) (plumbing.Hash, error) {
	entries := make([]object.TreeEntry, 0, len(files))
	for name, hash := range files {
		entries = append(entries, object.TreeEntry{Name: name, Mode: filemode.Regular, Hash: hash})
	}
	tree, err := writeTree(w.repo, entries)
	if err != nil || tree == parentTree {
		return parent, err
	}
	return w.r.s.repo.code.commits.store(ctx, w.repo.Storer, &object.Commit{
		Author: author.signature(time.Now()), Message: message, TreeHash: tree, ParentHashes: []plumbing.Hash{parent},
	})
}

func (w *importedWiki) adaptText(ctx context.Context, file string) (plumbing.Hash, error) {
	hash := w.files[file]
	blob, err := w.repo.BlobObject(hash)
	if err != nil {
		return hash, err
	}
	text, err := readBlobString(blob)
	if err != nil {
		return hash, err
	}
	images := &imageCopier{
		r: w.r, in: importWords{kind: model.ImportWikiPage, key: file, url: w.pageURL(file)}, copied: map[string]string{},
		local: func(dest string) (io.ReadCloser, bool) { return w.image(file, dest) },
	}
	rewrites := w.r.rewrites()
	things := rewrites.Link
	rewrites.Link = func(dest string) (string, string, bool) {
		if to, label, ok := things(dest); ok {
			return to, label, true
		}
		to, slug, ok := w.link(file, dest)
		return to, slug, ok && dest != slug
	}
	rewrites.Image = func(dest string, _ bool) (string, bool) { return images.link(ctx, dest) }
	rewrites.Wiki = func(target string) (string, bool, bool) {
		if isImageName(target) {
			to, ok := images.link(ctx, target)
			return to, true, ok
		}
		to, _, ok := w.link(file, target)
		return to, false, ok
	}
	adapted := markdown.Rewrite(text, rewrites)
	if images.err != nil || adapted == text {
		return hash, images.err
	}
	obj := w.repo.Storer.NewEncodedObject()
	if err := rawBlobInto(obj, adapted); err != nil {
		return hash, err
	}
	return w.repo.Storer.SetEncodedObject(obj)
}

func rawBlobInto(obj plumbing.EncodedObject, content string) error {
	obj.SetType(plumbing.BlobObject)
	out, err := obj.Writer()
	if err != nil {
		return err
	}
	if _, err := io.WriteString(out, content); err != nil {
		return err
	}
	return out.Close()
}

// inWiki turns an address into a path in the wiki: relative to the page, to the wiki's root, or a full one at the source.
func (w *importedWiki) inWiki(page, dest string) (candidates []string, fragment string) {
	r := w.r
	u, err := url.Parse(strings.ReplaceAll(dest, " ", "%20"))
	if err != nil || u.User != nil || u.Path == "" {
		return nil, ""
	}
	p := u.Path
	switch {
	case u.Host == "raw.githubusercontent.com" && r.origin.Host == "github.com":
		p = strings.TrimPrefix(p, "/wiki"+r.sourcePath)
		if p == u.Path {
			return nil, ""
		}
	case u.Host != "" && !sameOrigin(u, r.origin), u.Host == "" && u.Scheme != "":
		return nil, ""
	case u.Host != "" || strings.HasPrefix(p, r.sourcePath+"/"):
		rest, ok := strings.CutPrefix(p, r.sourcePath)
		if !ok {
			return nil, ""
		}
		p = ""
		for _, prefix := range []string{"/wiki/", "/wikis/", "/-/wikis/"} {
			if inside, ok := strings.CutPrefix(rest, prefix); ok {
				p = "/" + inside
			}
		}
		if p == "" {
			return nil, ""
		}
	}
	root := strings.TrimPrefix(path.Clean("/"+p), "/")
	if !strings.HasPrefix(p, "/") {
		candidates = append(candidates, strings.TrimPrefix(path.Join("/", path.Dir(page), p), "/"))
	}
	return append(candidates, root), u.Fragment
}

func (w *importedWiki) link(page, dest string) (to, slug string, ok bool) {
	candidates, fragment := w.inWiki(page, dest)
	for _, c := range candidates {
		name, _ := wikiPageName(c)
		if slug = w.byPath[wikiLinkKey(name)]; slug != "" {
			break
		}
	}
	// GitHub finds a page by its name alone, whatever folder it is in.
	if slug == "" && len(candidates) > 0 && w.r.run.job.Provider == model.ImportProviderGitHub {
		name, _ := wikiPageName(path.Base(candidates[0]))
		slug = w.byBase[wikiLinkKey(name)]
	}
	if slug == "" {
		return "", "", false
	}
	to = w.r.localPath + "/wiki/" + slug
	if fragment != "" {
		to += "#" + (&url.URL{Fragment: fragment}).EscapedFragment()
	}
	return to, slug, true
}

func isImageName(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return true
	}
	return false
}

func (w *importedWiki) image(page, dest string) (io.ReadCloser, bool) {
	candidates, _ := w.inWiki(page, dest)
	for _, c := range candidates {
		hash, ok := w.files[c]
		if !ok || !isImageName(c) {
			continue
		}
		blob, err := w.repo.BlobObject(hash)
		if err != nil {
			continue
		}
		body, err := blob.Reader()
		if err != nil {
			slog.Warn("import: wiki image unreadable", "job_id", w.r.run.job.ID, "error", err)
			continue
		}
		w.usedImages[c] = true
		return body, true
	}
	return nil, false
}

func (w *importedWiki) pageURL(file string) string {
	name, _ := wikiPageName(file)
	prefix := "/wiki/"
	if w.r.run.job.Provider == model.ImportProviderGitLab {
		prefix = "/-/wikis/"
	}
	return w.r.origin.String() + w.r.sourcePath + prefix + escapePath(name)
}
