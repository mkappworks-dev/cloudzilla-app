package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mkappworks-dev/cloudzilla-app/internal/markdown"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const (
	importMaxPinned    = 3
	importMaxBodyBytes = 1 << 20
	importMaxNameLen   = 200
	// The source_key of a problem with a whole listing.
	importListingKey = "*"
)

type recordImporter struct {
	s      *ImportService
	run    *importRun
	src    importSource
	repo   *model.Repository
	origin *url.URL
	// The source repository's path, and this one's.
	sourcePath, localPath string
	// How many problems this run has met.
	problems int
	// By record, the images that an earlier run couldn't copy.
	lostImages map[string]map[string]bool
	// Set while the record at hand is here already and only its images are of interest.
	repairing bool
	// Bytes of images and release files this run has stored.
	copiedBytes int64
}

func (s *ImportService) recordImporter(ctx context.Context, run *importRun) (*recordImporter, error) {
	repo, err := s.repo.GetByID(ctx, *run.job.RepoID)
	if err != nil {
		return nil, fmt.Errorf("load imported repo: %w", err)
	}
	src, err := s.source(run)
	if err != nil {
		return nil, err
	}
	origin, err := sourceOrigin(run.job.SourceURL)
	if err != nil {
		return nil, err
	}
	path, err := sourceRepoPath(run.job.SourceURL, run.job.Provider)
	if err != nil {
		return nil, err
	}
	lost, err := s.items.LostImages(ctx, repo.ID)
	if err != nil {
		return nil, err
	}
	return &recordImporter{
		s: s, run: run, lostImages: lost, src: src, repo: repo, origin: origin, sourcePath: "/" + path, localPath: "/" + repo.OwnerName + "/" + repo.Name,
	}, nil
}

type importStage struct {
	name   model.ImportStage
	wanted func(model.Import) bool
	run    func(*recordImporter, context.Context) error
}

func wantsThings(j model.Import) bool { return j.Issues || j.Pulls }

var importStages = []importStage{
	{model.ImportStageLabels, wantsThings, (*recordImporter).labels},
	{model.ImportStageMilestones, wantsThings, (*recordImporter).milestones},
	{model.ImportStageIssues, func(j model.Import) bool { return j.Issues }, (*recordImporter).issues},
	{model.ImportStagePulls, func(j model.Import) bool { return j.Pulls }, (*recordImporter).pulls},
	{model.ImportStageComments, wantsThings, (*recordImporter).comments},
	{model.ImportStageReviews, func(j model.Import) bool { return j.Pulls }, (*recordImporter).reviews},
	{model.ImportStageReleases, func(j model.Import) bool { return j.Releases }, (*recordImporter).releases},
	{model.ImportStageWiki, func(j model.Import) bool { return j.Wiki }, (*recordImporter).wiki},
	{model.ImportStagePeople, model.Import.HasMetadata, (*recordImporter).people},
}

// runStages goes on at the stage and page the job stopped at.
func (r *recordImporter) runStages(ctx context.Context) error {
	job := &r.run.job
	from := slices.IndexFunc(importStages, func(st importStage) bool { return st.name == job.Stage })
	if from < 0 {
		if err := r.s.items.Forget(ctx, r.repo.ID, model.ImportLimit, importListingKey); err != nil {
			return err
		}
	}
	limited := false
	for i, st := range importStages {
		if i < from || !st.wanted(*job) || limited && st.name != model.ImportStagePeople {
			continue
		}
		if i != from {
			if err := r.at(ctx, st.name, ""); err != nil {
				return err
			}
		}
		if err := st.run(r, ctx); errors.Is(err, errRecordLimit) {
			limited = true
			if err := r.problem(ctx, model.ImportItem{Kind: model.ImportLimit, Key: importListingKey},
				fmt.Sprintf("The import stopped after %d records, the most that this server reads (import.max_records). The rest is missing.", r.s.cfg.MaxRecords)); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}
	return nil
}

var errRecordLimit = errors.New("the source has more records than an import may read")

// read counts what the source listed, whatever became of it, so that a source can't go on for ever with records that
// are never kept. It answers with how many of them may be handled.
func (r *recordImporter) read(n int) int {
	limit := r.s.cfg.MaxRecords
	if limit > 0 {
		n = min(n, limit-r.run.job.Records)
	}
	n = max(n, 0)
	r.run.job.Records += n
	return n
}

func (r *recordImporter) at(ctx context.Context, stage model.ImportStage, cursor string) error {
	if err := r.s.imports.SetStage(ctx, r.run.job.ID, r.run.holder, stage, cursor, r.run.job.Records); err != nil {
		return err
	}
	r.run.job.Stage, r.run.job.Cursor = stage, cursor
	return r.reload(ctx)
}

// reload follows a rename or transfer that happens during the import, and stops for someone who has lost the repository.
func (r *recordImporter) reload(ctx context.Context) error {
	repo, err := r.s.repo.GetByID(ctx, r.repo.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return &importPause{msg: "The repository was deleted during the import."}
	}
	if err != nil {
		return fmt.Errorf("load imported repo: %w", err)
	}
	if !r.s.repo.writesOrdinarily(ctx, repo, r.run.job.UserID) {
		return &importPause{msg: "The person who started the import can't write to this repository any more."}
	}
	r.repo, r.localPath = repo, "/"+repo.OwnerName+"/"+repo.Name
	return nil
}

// listing hides a part that is turned off at the source, and reports one that the token may not read.
func (r *recordImporter) listing(ctx context.Context, kind model.ImportKind, err error) error {
	var status *sourceStatusError
	switch {
	case errors.Is(err, errSourceGone):
		return nil
	case errors.As(err, &status):
		return r.problem(ctx, model.ImportItem{Kind: kind, Key: importListingKey},
			importProviderName(r.run.job.Provider)+" refused to list them. Check what the token may read.")
	}
	return err
}

func importPages[T any](ctx context.Context, r *recordImporter, kind model.ImportKind,
	fetch func(context.Context, string) ([]T, string, error), item func(T) model.ImportItem, write func(context.Context, model.ImportItem, T) error) error {
	return eachPage(ctx, r, kind, fetch, func(page []T) error { return importAll(ctx, r, kind, page, item, write) })
}

func eachPage[T any](ctx context.Context, r *recordImporter, kind model.ImportKind, fetch func(context.Context, string) ([]T, string, error), handle func([]T) error) error {
	for {
		page, next, err := fetch(ctx, r.run.job.Cursor)
		if err != nil {
			return r.listing(ctx, kind, err)
		}
		if len(page) == 0 && next != "" && r.read(1) == 0 {
			return errRecordLimit
		}
		if err := handle(page); err != nil {
			return err
		}
		if next == "" {
			return r.s.items.Forget(ctx, r.repo.ID, kind, importListingKey)
		}
		if err := r.at(ctx, r.run.job.Stage, next); err != nil {
			return err
		}
	}
}

func importAll[T any](ctx context.Context, r *recordImporter, kind model.ImportKind, page []T, item func(T) model.ImportItem,
	write func(context.Context, model.ImportItem, T) error) error {
	allowed := r.read(len(page))
	more := allowed < len(page)
	page = page[:allowed]
	keys := make([]string, len(page))
	for i, t := range page {
		keys[i] = importItemKey(item(t).Key)
	}
	settled, err := r.s.items.Settled(ctx, r.repo.ID, kind, keys)
	if err != nil {
		return err
	}
	for i, t := range page {
		_, here := settled[keys[i]]
		if here && len(r.lostImages[string(kind)+":"+keys[i]]) == 0 {
			continue
		}
		it := item(t)
		it.Kind, it.Key, it.SourceURL = kind, keys[i], r.sourceLink(it.SourceURL)
		r.repairing = here
		err := write(ctx, it, t)
		r.repairing = false
		if here && errors.Is(err, errRepaired) {
			continue
		}
		if err := r.record(ctx, it, err); err != nil {
			return err
		}
	}
	if more {
		return errRecordLimit
	}
	return nil
}

// record lets the import go on after a record that the database refused.
func (r *recordImporter) record(ctx context.Context, it model.ImportItem, err error) error {
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	if !store.ImportRecordRefused(err) {
		return err
	}
	slog.Warn("import: record refused", "job_id", r.run.job.ID, "kind", it.Kind, "key", it.Key, "error", err)
	return r.problem(ctx, it, "It couldn't be saved here.")
}

func (r *recordImporter) problem(ctx context.Context, it model.ImportItem, reason string) error {
	it.State, it.Reason = model.ImportItemProblem, reason
	r.problems++
	return r.s.items.Note(ctx, r.repo.ID, it)
}

// sourceLink keeps an address only if it is the source's own, since the report links to it.
func (r *recordImporter) sourceLink(address string) string {
	u, err := url.Parse(address)
	if err != nil || !sameOrigin(u, r.origin) || u.User != nil {
		return ""
	}
	return u.String()
}

// numbered says whether to import what the source calls number. What the source got after the import began is left out:
// its number may be taken here by now.
func (r *recordImporter) numbered(ctx context.Context, it model.ImportItem, number int, created time.Time) (bool, error) {
	switch {
	case number <= 0 || created.After(r.run.job.CreatedAt):
		return false, nil
	case number > r.run.job.NumberFloor:
		return false, r.problem(ctx, it, "Its number is higher than the highest one the source named at the start.")
	}
	return true, nil
}

func (r *recordImporter) person(p sourcePerson) model.SourcePerson {
	if p.login = clip(strings.TrimSpace(oneLine(p.login)), importMaxNameLen); p.id == "" || p.login == "" {
		p = sourceNobody
	}
	return model.SourcePerson{Host: r.origin.Host, AccountID: p.id, Login: p.login}
}

// importItemKey fits a key into the index that keeps it unique.
func importItemKey(s string) string { return clip(cleanText(s), 1000) }

// PostgreSQL's text holds neither a NUL nor broken UTF-8.
func cleanText(s string) string {
	return strings.ToValidUTF8(strings.ReplaceAll(s, "\x00", ""), "\uFFFD")
}

func oneLine(s string) string { return strings.Join(strings.Fields(cleanText(s)), " ") }

// clip cuts s to n bytes without splitting a character.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func (r *recordImporter) withOriginal(body, address string, always bool) string {
	if len(body) <= importMaxBodyBytes && !always {
		return body
	}
	body = clip(body, importMaxBodyBytes)
	if link := r.sourceLink(address); link != "" {
		body += "\n\n[Shortened by the import. Read the original.](<" + link + ">)"
	}
	return body
}

var sourceThingRe = regexp.MustCompile(`^(?:/-)?/(issues|work_items|pull|merge_requests)/(\d{1,9})/?$`)

func (r *recordImporter) rewrites() markdown.Rewrites {
	job := r.run.job
	here := func(kind string, number int) bool {
		return number > 0 && number <= job.NumberFloor && (kind == "issues" && job.Issues || kind == "pulls" && job.Pulls)
	}
	out := markdown.Rewrites{Link: func(dest string) (string, string, bool) {
		u, err := url.Parse(dest)
		if err != nil || !sameOrigin(u, r.origin) || u.RawQuery != "" || len(u.Path) < len(r.sourcePath) ||
			!strings.EqualFold(u.Path[:len(r.sourcePath)], r.sourcePath) {
			return "", "", false
		}
		m := sourceThingRe.FindStringSubmatch(u.Path[len(r.sourcePath):])
		if m == nil {
			return "", "", false
		}
		kind, label := "issues", "#"+m[2]
		switch m[1] {
		case "pull":
			kind = "pulls"
		case "merge_requests":
			kind, label = "pulls", "!"+m[2]
		}
		number, err := strconv.Atoi(m[2])
		if err != nil || !here(kind, number) {
			return "", "", false
		}
		return r.localPath + "/" + kind + "/" + m[2], label, true
	}}
	if job.Provider == model.ImportProviderGitLab {
		// #12 prefers the issue where both exist, so a merge request needs its link spelled out.
		out.Bang = func(n int) (string, bool) { return r.localPath + "/pulls/" + strconv.Itoa(n), here("pulls", n) }
	}
	return out
}

func orTime(t *time.Time, other time.Time) *time.Time {
	if t != nil && !t.IsZero() {
		return t
	}
	return &other
}
