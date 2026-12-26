package service

import (
	"cmp"
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type fileSource interface {
	filePackages(ctx context.Context, cursor string) ([]sourcePackage, string, error)
	filesOf(ctx context.Context, p sourcePackage) ([]sourcePackageFile, error)
	filesPrivate(ctx context.Context) (bool, error)
}

type sourcePackage struct {
	id            int64
	name, version string
	created       time.Time
	url           string
}

type sourcePackageFile struct {
	id      int64
	name    string
	size    int64
	sha256  string
	created time.Time
	address string
}

const (
	importOlderFile    = "Older files that have the same name in the same version aren't imported."
	importFileMismatch = "It doesn't match its digest or size."
)

func (r *recordImporter) packageFiles(ctx context.Context) error {
	src, ok := r.src.(fileSource)
	if !ok || r.s.registry == nil {
		return nil
	}
	if full, err := r.s.items.HasProblem(ctx, r.repo.ID, model.ImportPackageLimit, importListingKey); err != nil || full {
		return err
	}
	err := eachPage(ctx, r, model.ImportPackageFile, listed(src.filePackages), func(page []sourcePackage) error {
		for _, p := range page {
			if r.read(1) == 0 {
				return errRecordLimit
			}
			if err := r.filesOf(ctx, src, p); err != nil {
				return err
			}
		}
		return nil
	})
	return r.endWhenFull(ctx, err)
}

func (r *recordImporter) filesOf(ctx context.Context, src fileSource, p sourcePackage) error {
	it := model.ImportItem{Kind: model.ImportPackage, Key: importItemKey(p.name), SourceURL: r.sourceLink(p.url)}
	err := r.bringFiles(ctx, src, p)
	var problem *packageProblem
	if errors.As(err, &problem) {
		return r.problem(ctx, it, problem.reason)
	}
	if err != nil {
		return err
	}
	return r.s.items.Forget(ctx, r.repo.ID, it.Kind, it.Key)
}

func (r *recordImporter) bringFiles(ctx context.Context, src fileSource, p sourcePackage) error {
	if err := r.mayBring(ctx, src.filesPrivate); err != nil {
		return err
	}
	files, err := src.filesOf(ctx, p)
	if sourceRefused(err) || errors.Is(err, errSourceTooLarge) {
		return &packageProblem{"Not all of its files could be listed."}
	}
	if err != nil {
		return err
	}
	files = slices.DeleteFunc(files, func(f sourcePackageFile) bool { return f.created.After(r.run.job.CreatedAt) })
	slices.SortStableFunc(files, func(a, b sourcePackageFile) int { return cmp.Or(b.created.Compare(a.created), cmp.Compare(b.id, a.id)) })
	prefix := p.name + "/" + p.version + "/"
	named := map[string]bool{}
	for _, f := range files {
		if !named[f.name] {
			named[f.name] = true
			continue
		}
		if err := r.s.items.Note(ctx, r.repo.ID, model.ImportItem{Kind: model.ImportPackageFile, Key: importItemKey(prefix + f.name + ":" + strconv.FormatInt(f.id, 10)),
			State: model.ImportItemLeftOut, Reason: importOlderFile}); err != nil {
			return err
		}
	}
	newest := slices.DeleteFunc(files, func(f sourcePackageFile) bool {
		first := named[f.name]
		delete(named, f.name)
		return !first
	})
	return importAll(ctx, r, model.ImportPackageFile, newest,
		func(f sourcePackageFile) model.ImportItem {
			return model.ImportItem{Key: prefix + f.name, SourceURL: p.url}
		},
		func(ctx context.Context, it model.ImportItem, f sourcePackageFile) error {
			if err := r.mayBring(ctx, src.filesPrivate); err != nil {
				return err
			}
			reason, err := r.packageFile(ctx, &it, p, f)
			switch {
			case err != nil:
				return err
			case reason != "":
				return r.problem(ctx, it, reason)
			}
			return r.s.items.Done(ctx, r.repo.ID, it)
		})
}

func (r *recordImporter) packageFile(ctx context.Context, it *model.ImportItem, p sourcePackage, f sourcePackageFile) (string, error) {
	if f.size < 0 {
		return importFileMismatch, nil
	}
	packages := r.s.registry.packages
	now := r.s.now()
	in := genericFile{name: p.name, version: p.version, filename: f.name, size: f.size, sha256: f.sha256, created: earlier(f.created, now), versionCreated: earlier(p.created, now)}
	var fetched error
	stored, err := packages.addGenericFile(ctx, r.repo, in, func() (io.ReadCloser, error) {
		if err := r.s.registry.repoRoom(ctx, r.repo.ID, 0, f.size, r.s.cfg.MaxPackageBytes); err != nil {
			return nil, err
		}
		resp, err := r.src.api().openFile(ctx, f.address, importFileTries)
		if fetched = err; err != nil {
			return nil, err
		}
		return closeAfter(resp.Body, importFileTimeout), nil
	})
	var pause *importPause
	switch {
	case err == nil:
		it.LocalID = stored.ID
		return "", nil
	case ctx.Err() != nil:
		return "", context.Cause(ctx)
	case errors.As(fetched, &pause) && !pause.down:
		return "", err
	case fetched != nil, errors.Is(err, errSourceRead):
		slog.Info("import: package file not fetched", "job_id", r.run.job.ID, "error", redactURL(err))
		return "It couldn't be fetched.", nil
	case errors.Is(err, ErrPackageFileExists):
		// A stop between storing a file and recording it leaves one without an uploader.
		here, err := packages.GenericFile(ctx, r.repo.ID, p.name, p.version, f.name)
		if err != nil {
			return "", err
		}
		if here.SHA256 == f.sha256 || f.sha256 == "" && here.Size == f.size && here.UploaderID == nil {
			it.LocalID = here.ID
			return "", nil
		}
		return "Another file has its name here.", nil
	case errors.Is(err, ErrPackageName):
		return "Its name or version isn't valid here.", nil
	case errors.Is(err, ErrPackageNameTaken):
		return "", &packageProblem{p.name + " is in use here."}
	case errors.Is(err, ErrPackageFileTooBig):
		return "It is larger than " + formatImportBytes(packages.MaxFileBytes()) + ".", nil
	case errors.Is(err, errPackageFileMismatch):
		return importFileMismatch, nil
	}
	return "", roomProblem(err)
}

func earlier(t, now time.Time) time.Time {
	if t.IsZero() || t.After(now) {
		return now
	}
	return t
}
