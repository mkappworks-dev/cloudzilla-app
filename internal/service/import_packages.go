package service

import (
	"cmp"
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// The source may be hostile, so one image can't make the import read manifests without end.
const (
	importMaxManifests     = 1000
	importMaxManifestBytes = 64 << 20
	importMaxManifestDepth = 4
	importSweptTries       = 3
)

type packageSource interface {
	images(ctx context.Context, cursor string) ([]sourceImage, string, error)
	imageTags(ctx context.Context, img sourceImage, cursor string) ([]sourceTag, string, error)
	imageRegistry(ctx context.Context, img sourceImage) (registryAccess, error)
	imagePrivate(ctx context.Context, img sourceImage) (bool, error)
	// tagDate is asked for a tag that was listed without one.
	tagDate(ctx context.Context, img sourceImage, tag string) (time.Time, error)
	// otherLists names the lists that hold the packages an import leaves out.
	otherLists() []string
	otherPackages(ctx context.Context, list, cursor string) ([]otherPackage, string, error)
}

type sourceImage struct {
	key string
	// registryName is the whole path at the registry, name the part below the owner.
	registryName, name string
	url                string
	// The rest is filled in as each source needs it.
	private  bool
	id       int64
	location string
	created  time.Time
}

type sourceTag struct {
	name    string
	created time.Time
}

type otherPackage struct{ key, kind string }

// imageProblem concerns one tag, packageProblem the package and so all of its tags.
type (
	imageProblem   struct{ reason string }
	packageProblem struct{ reason string }
)

func (e *imageProblem) Error() string   { return e.reason }
func (e *packageProblem) Error() string { return e.reason }

// packagesFull ends the package stages.
type packagesFull struct{ reason string }

func (e *packagesFull) Error() string { return e.reason }

func (r *recordImporter) images(ctx context.Context) error {
	src, ok := r.src.(packageSource)
	if !ok {
		return nil
	}
	if r.run.job.Cursor == "" {
		if err := r.s.items.Forget(ctx, r.repo.ID, model.ImportPackageLimit, importListingKey); err != nil {
			return err
		}
		if err := r.leaveOutPackages(ctx, src); err != nil {
			return err
		}
	}
	if r.s.registry == nil || !r.s.registry.cfg.Enabled {
		return r.problem(ctx, model.ImportItem{Kind: model.ImportPackage, Key: importListingKey},
			"The container registry is turned off on this server (registry.enabled), so no images were brought.")
	}
	err := eachPage(ctx, r, model.ImportPackage, listed(src.images), func(page []sourceImage) error {
		for _, img := range page {
			if r.read(1) == 0 {
				return errRecordLimit
			}
			if err := r.image(ctx, src, img); err != nil {
				return err
			}
		}
		return nil
	})
	return r.endWhenFull(ctx, err)
}

// listed turns a missing list, which eachPage takes for an empty one, into a refusal: a token that may not see packages
// can get a 404.
func listed[T any](fetch func(context.Context, string) ([]T, string, error)) func(context.Context, string) ([]T, string, error) {
	return func(ctx context.Context, cursor string) ([]T, string, error) {
		page, next, err := fetch(ctx, cursor)
		if errors.Is(err, errSourceGone) {
			err = &sourceStatusError{http.StatusNotFound}
		}
		return page, next, err
	}
}

func (r *recordImporter) endWhenFull(ctx context.Context, err error) error {
	var full *packagesFull
	if !errors.As(err, &full) {
		return err
	}
	return r.problem(ctx, model.ImportItem{Kind: model.ImportPackageLimit, Key: importListingKey}, full.reason+" The rest of the packages is missing.")
}

func roomProblem(err error) error {
	var most *repoLimitError
	switch {
	case errors.As(err, &most):
		return &packagesFull{"The packages of this repository would hold more than " + FormatBytes(most.limit) + ", the most that an import may fill (import.max_package_bytes)."}
	case errors.Is(err, ErrPackageQuota):
		return &packagesFull{"The owner's package storage quota is used up."}
	}
	return err
}

func (r *recordImporter) leaveOutPackages(ctx context.Context, src packageSource) error {
	for _, list := range src.otherLists() {
		refused := model.ImportItem{Kind: model.ImportPackage, Key: "list:" + list}
		for cursor := ""; ; {
			page, next, err := src.otherPackages(ctx, list, cursor)
			if sourceRefused(err) {
				if err := r.problem(ctx, refused, importProviderName(r.run.job.Provider)+" refused to list the "+packageKindName(list)+"packages."); err != nil {
					return err
				}
				break
			}
			if err != nil {
				return err
			}
			n := len(page)
			if n == 0 && next != "" {
				n = 1
			}
			if r.read(n) < n {
				return errRecordLimit
			}
			for _, p := range page {
				if err := r.s.items.Note(ctx, r.repo.ID, model.ImportItem{Kind: model.ImportPackage, Key: importItemKey(p.kind + ":" + p.key),
					State: model.ImportItemLeftOut, Reason: packageKindName(p.kind) + "packages aren't imported."}); err != nil {
					return err
				}
			}
			if cursor = next; cursor == "" {
				if err := r.s.items.Forget(ctx, r.repo.ID, refused.Kind, refused.Key); err != nil {
					return err
				}
				break
			}
		}
	}
	return nil
}

var packageKindNames = map[string]string{"maven": "Maven", "rubygems": "RubyGems", "nuget": "NuGet", "docker": "Docker", "pypi": "PyPI", "composer": "Composer", "conan": "Conan", "golang": "Go",
	"helm": "Helm", "debian": "Debian", "rpm": "RPM", "terraform_module": "Terraform module", "ml_model": "machine learning model"}

func packageKindName(kind string) string {
	if kind = clip(oneLine(kind), importMaxNameLen); kind == "" {
		return ""
	}
	return cmp.Or(packageKindNames[kind], kind) + " "
}

func (r *recordImporter) image(ctx context.Context, src packageSource, img sourceImage) error {
	it := model.ImportItem{Kind: model.ImportPackage, Key: importItemKey(img.key), SourceURL: r.sourceLink(img.url)}
	c := &packageCopier{r: r, src: src, img: img}
	err := c.copy(ctx)
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	var problem *packageProblem
	refused := errors.As(err, &problem)
	var full *packagesFull
	if errors.Is(err, store.ErrImportPackageGone) {
		err = nil
	}
	// A paused job keeps the layers it has, in a package that is still pending.
	if c.packageID != 0 && (err == nil || refused || errors.As(err, &full) || errors.Is(err, errRecordLimit)) {
		if err := r.s.registry.registry.DropPending(ctx, c.packageID); err != nil {
			return err
		}
	}
	switch {
	case refused:
		return r.problem(ctx, it, problem.reason)
	case err != nil:
		return err
	}
	return r.s.items.Forget(ctx, r.repo.ID, it.Kind, it.Key)
}

// packageCopier brings the tags of one image, each with all that its manifest names.
type packageCopier struct {
	r         *recordImporter
	src       packageSource
	img       sourceImage
	packageID int64
	puller    *registryPuller
}

func (c *packageCopier) copy(ctx context.Context) error {
	if err := c.allowed(ctx); err != nil {
		return err
	}
	if err := c.target(ctx); err != nil {
		return err
	}
	access, err := c.src.imageRegistry(ctx, c.img)
	if err != nil {
		return err
	}
	c.puller = newRegistryPuller(c.r.src.api(), access, c.img.registryName)
	for cursor := ""; ; {
		tags, next, err := c.src.imageTags(ctx, c.img, cursor)
		if sourceRefused(err) || errors.Is(err, errSourceTooLarge) {
			return &packageProblem{"Not all of its tags could be listed."}
		}
		if err != nil {
			return err
		}
		if len(tags) == 0 && next != "" && c.r.read(1) == 0 {
			return errRecordLimit
		}
		err = importAll(ctx, c.r, model.ImportImageTag, tags,
			func(t sourceTag) model.ImportItem {
				return model.ImportItem{Key: c.img.key + ":" + t.name, SourceURL: c.img.url}
			}, c.tag)
		if err != nil || next == "" {
			return err
		}
		cursor = next
	}
}

func (c *packageCopier) allowed(ctx context.Context) error {
	return c.r.mayBring(ctx, func(ctx context.Context) (bool, error) { return c.src.imagePrivate(ctx, c.img) })
}

// mayBring reads the repository again: its visibility and the importer's rights may change during a long import.
func (r *recordImporter) mayBring(ctx context.Context, isPrivate func(context.Context) (bool, error)) error {
	if err := r.reload(ctx); err != nil {
		return err
	}
	if r.repo.Private || r.run.job.SourcePrivate && r.run.job.PublicConfirmed {
		return nil
	}
	private, err := isPrivate(ctx)
	if err == nil && private {
		err = &packageProblem{"It is private at the source and this repository is public."}
	}
	return err
}

func (c *packageCopier) target(ctx context.Context) error {
	r := c.r
	id, err := r.s.items.ImportedPackage(ctx, r.repo.ID, c.img.key)
	if err != nil {
		return err
	}
	if id != 0 {
		c.packageID = id
		return nil
	}
	name := r.localImage(c.img.name)
	here := clip(strings.ToLower(r.repo.OwnerName)+"/"+oneLine(name), importMaxNameLen)
	c.packageID, err = r.s.registry.importTarget(ctx, r.repo, r.run.job.UserID, name)
	switch {
	case errors.Is(err, errImageNameInvalid):
		return &packageProblem{here + " isn't a valid image name here."}
	case errors.Is(err, errImageNameTaken):
		return &packageProblem{here + " is in use here."}
	case errors.Is(err, errImageNeedsAdmin):
		return &packageProblem{"Only an admin of this repository can add " + here + ", which isn't under the repository's own name."}
	}
	return err
}

// localImage lets an import under another name claim that name and not the one it had at the source.
func (r *recordImporter) localImage(name string) string {
	first, rest, nested := strings.Cut(name, "/")
	if strings.EqualFold(first, path.Base(r.sourcePath)) {
		first = r.repo.Name
	}
	if nested {
		first += "/" + rest
	}
	return strings.ToLower(first)
}

func (c *packageCopier) tag(ctx context.Context, it model.ImportItem, tag sourceTag) error {
	err := c.bring(ctx, it, tag)
	var problem *imageProblem
	if ctx.Err() == nil && errors.As(err, &problem) {
		return c.r.problem(ctx, it, problem.reason)
	}
	return err
}

func (c *packageCopier) bring(ctx context.Context, it model.ImportItem, tag sourceTag) error {
	r := c.r
	if !registryTagRe.MatchString(tag.name) {
		return &imageProblem{"Its tag isn't valid here."}
	}
	if err := c.allowed(ctx); err != nil {
		return err
	}
	tree := imageTree{seen: map[string]bool{}, layers: map[string]int64{}}
	if err := c.walk(ctx, &tree, tag.name, -1, 1); err != nil {
		return err
	}
	if err := r.s.registry.importRoom(ctx, r.repo, c.packageID, tree.layers, int64(tree.bytes), r.s.cfg.MaxPackageBytes); err != nil {
		return layerProblem(err)
	}
	if tag.created.IsZero() {
		var err error
		if tag.created, err = c.src.tagDate(ctx, c.img, tag.name); err != nil {
			return err
		}
	}
	image := store.ImportedImage{PackageID: c.packageID, SourceKey: c.img.key, Tag: tag.name, Created: earlier(tag.created, r.s.now()), Manifests: tree.manifests}
	for range importSweptTries {
		if err := c.layers(ctx, tree.layers); err != nil {
			return err
		}
		err := r.s.items.AddImage(ctx, r.repo.ID, it, image)
		var missing *store.MissingLayersError
		switch {
		case errors.As(err, &missing):
			continue
		case errors.Is(err, store.ErrImportTagTaken):
			return &imageProblem{"The tag names another image here."}
		case errors.Is(err, store.ErrImageNameTaken):
			return &packageProblem{"Its name is in use here."}
		}
		return err
	}
	return &imageProblem{"It couldn't be saved here."}
}

type imageTree struct {
	seen      map[string]bool
	bytes     int
	manifests []store.ManifestRecord
	layers    map[string]int64
}

var (
	errImageFormat   = &imageProblem{"It has a format or a digest that can't be stored here."}
	errImageMismatch = &imageProblem{"A part of it doesn't match its digest or size."}
	errImageMissing  = &imageProblem{"It, or a part of it, is missing at the source."}
	errImageTooBig   = &imageProblem{"It has more manifests than an image may have here."}
	errImageUnread   = &imageProblem{"It couldn't be fetched."}
)

// walk reads the manifest and what it names, and puts children before their parents. size is -1 when none was named.
func (c *packageCopier) walk(ctx context.Context, tree *imageTree, ref string, size int64, depth int) error {
	if depth > importMaxManifestDepth || len(tree.seen) >= importMaxManifests || tree.bytes >= importMaxManifestBytes {
		return errImageTooBig
	}
	mediaType, content, err := c.puller.manifest(ctx, ref)
	if err != nil {
		return manifestProblem(err)
	}
	if tree.bytes += len(content); tree.bytes > importMaxManifestBytes {
		return errImageTooBig
	}
	if size >= 0 && int64(len(content)) != size {
		return errImageMismatch
	}
	if !isManifestType(mediaType) {
		return errImageFormat
	}
	rec, doc, err := parseManifest(mediaType, content)
	if err != nil {
		return errImageFormat
	}
	rec.Digest = sha256Digest(content)
	tree.seen[rec.Digest] = true
	if isIndexType(mediaType) {
		for _, d := range doc.Manifests {
			if tree.seen[d.Digest] || len(d.URLs) > 0 {
				continue
			}
			if err := c.walk(ctx, tree, d.Digest, max(d.Size, 0), depth+1); err != nil {
				return err
			}
		}
	} else {
		for _, d := range append([]descriptor{*doc.Config}, doc.Layers...) {
			if len(d.URLs) > 0 {
				continue
			}
			if known, ok := tree.layers[d.Digest]; ok && known != d.Size {
				return errImageMismatch
			}
			tree.layers[d.Digest] = d.Size
		}
	}
	tree.manifests = append(tree.manifests, rec)
	return nil
}

func manifestProblem(err error) error {
	var status *sourceStatusError
	var pause *importPause
	switch {
	case errors.As(err, &pause) && pause.down:
		return &packageProblem{"The source's registry couldn't be reached."}
	case errors.Is(err, errSourceGone):
		return errImageMissing
	case errors.Is(err, errSourceTooLarge):
		return errImageTooBig
	case errors.Is(err, errRegistryManifest):
		return errImageMismatch
	case errors.Is(err, errSourceRead):
		return errImageUnread
	case errors.As(err, &status):
		return &packageProblem{"The source's registry refused to give it out. Check what the token may read."}
	case permanentRequestError(err), errors.Is(err, errSourceUnreadable):
		slog.Info("import: registry not usable", "error", redactURL(err))
		return &packageProblem{"The source's registry can't be used from here."}
	}
	return err
}

func (c *packageCopier) layers(ctx context.Context, sizes map[string]int64) error {
	for _, digest := range slices.Sorted(maps.Keys(sizes)) {
		size, fetched := sizes[digest], error(nil)
		err := c.r.s.registry.importLayer(ctx, c.r.repo, c.packageID, digest, size, func(f *os.File) error {
			fetched = c.puller.layer(ctx, digest, size, f)
			return fetched
		})
		switch {
		case err == nil:
		case ctx.Err() != nil:
			return context.Cause(ctx)
		case fetched != nil:
			return fetchProblem(fetched)
		default:
			return layerProblem(err)
		}
	}
	return nil
}

func layerProblem(err error) error {
	switch {
	case errors.Is(err, errLayerTooBig):
		return &imageProblem{"One of its layers is larger than this server takes (registry.max_blob_bytes)."}
	case errors.Is(err, errLayerMismatch):
		return errImageMismatch
	}
	return roomProblem(err)
}

func fetchProblem(err error) error {
	var status *sourceStatusError
	var pause *importPause
	switch {
	case errors.Is(err, errSourceGone):
		return errImageMissing
	case errors.Is(err, errLayerTooLong):
		return errImageMismatch
	case errors.As(err, &status), errors.As(err, &pause) && pause.down, permanentRequestError(err), errors.Is(err, errSourceRead), errors.Is(err, errSourceUnreadable),
		errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, context.DeadlineExceeded):
		slog.Info("import: layer not fetched", "error", redactURL(err))
		return errImageUnread
	}
	return err
}
