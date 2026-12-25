package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// SourceError says why a Run may not use a source. Any other error is the server's own and is never shown.
type SourceError struct{ err error }

func (e *SourceError) Error() string { return e.err.Error() }
func (e *SourceError) Unwrap() error { return e.err }

func sourceErrorf(format string, a ...any) error { return &SourceError{fmt.Errorf(format, a...)} }

type ActionSourceService struct {
	runs    *store.WorkflowRunStore
	copies  *store.CIActionSourceStore
	repos   *store.RepoStore
	users   *store.UserStore
	repoSvc *RepoService
	code    *CodeService
	audit   *AuditService
	backend storage.Backend
	cfg     config.CIConfig
	ownHost string
	fetches chan struct{}
	// Only a test changes these: a source is always https and never on a private network.
	scheme     string
	allowLocal bool
}

func NewActionSourceService(runs *store.WorkflowRunStore, copies *store.CIActionSourceStore, repos *store.RepoStore, users *store.UserStore, repoSvc *RepoService, code *CodeService,
	audit *AuditService, cfg config.CIConfig, baseURL string) *ActionSourceService {
	installImportTransport()
	d := config.DefaultCI()
	cfg.MaxActionBytes = cmp.Or(cfg.MaxActionBytes, d.MaxActionBytes)
	cfg.ActionRetention = cmp.Or(cfg.ActionRetention, d.ActionRetention)
	own := ""
	if u, err := url.Parse(baseURL); err == nil {
		own = u.Host
	}
	return &ActionSourceService{runs: runs, copies: copies, repos: repos, users: users, repoSvc: repoSvc, code: code, audit: audit, cfg: cfg,
		ownHost: own, scheme: "https", fetches: make(chan struct{}, maxActionFetches)}
}

func (s *ActionSourceService) WithBackend(b storage.Backend) *ActionSourceService {
	s.backend = b
	return s
}

func (s *ActionSourceService) Shares(ctx context.Context, repoID int64) (bool, error) {
	return s.runs.SharesSources(ctx, repoID)
}

func (s *ActionSourceService) SetSharing(ctx context.Context, repo *model.Repository, userID int64, on bool) error {
	if !s.repoSvc.CanManage(ctx, repo, userID) {
		return ErrWorkflowForbidden
	}
	if err := s.runs.SetSharesSources(ctx, repo.ID, on); err != nil {
		return err
	}
	name := strconv.FormatInt(userID, 10)
	if names, err := s.users.UsernamesByIDs(ctx, []int64{userID}); err == nil && names[userID] != "" {
		name = names[userID]
	}
	if err := s.audit.RecordAs(ctx, userID, name, model.AuditActionCISourceSharing, model.AuditTargetRepo, repo.ID, repo.OwnerName+"/"+repo.Name,
		map[string]any{"shared": on}); err != nil {
		slog.Error("ci source sharing not audited", "repo_id", repo.ID, "user_id", userID, "error", err)
	}
	return nil
}

// sourceCaller is the Run that names a source.
type sourceCaller struct {
	repo *model.Repository
	// The repository whose git holds the Run's commit.
	commits *model.Repository
	sha     string
	// The author of a fork pull request, who must be able to read what its Run shows; nil for any other Run.
	forkAuthor *int64
}

func sameOwner(a, b *model.Repository) bool {
	return a.OrgID == b.OrgID && a.OwnerID == b.OwnerID
}

func (s *ActionSourceService) mayUse(ctx context.Context, c sourceCaller, src *model.Repository) (bool, error) {
	if !src.Private {
		return true, nil
	}
	if !c.repo.Private || !sameOwner(c.repo, src) {
		return false, nil
	}
	if c.forkAuthor != nil && !s.repoSvc.ReadsOrdinarily(ctx, src, *c.forkAuthor) {
		return false, nil
	}
	if src.ID == c.repo.ID {
		return true, nil
	}
	return s.runs.SharesSources(ctx, src.ID)
}

// A private repository the Run may not use gets the same answer as one that does not exist.
func errSourceNotFound(owner, name string) error {
	return sourceErrorf("there is no repository %s/%s that this one may use. A name without https:// means this Instance", owner, name)
}

func (s *ActionSourceService) findRepo(ctx context.Context, c sourceCaller, owner, name string) (*model.Repository, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, name)
	if isNoRows(err) {
		repo, err = s.repoSvc.ResolveAlias(ctx, owner, name)
	}
	if isNoRows(err) {
		return nil, errSourceNotFound(owner, name)
	}
	if err != nil {
		return nil, err
	}
	ok, err := s.mayUse(ctx, c, repo)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errSourceNotFound(owner, name)
	}
	return repo, nil
}

func (s *ActionSourceService) resolveSourceRef(ctx context.Context, c sourceCaller, src *model.Repository, u workflow.Uses) (*object.Commit, error) {
	name := src.OwnerName + "/" + src.Name
	if u.Pinned() {
		repo, err := s.code.openRepo(ctx, src.OwnerName, src.Name)
		if errors.Is(err, gogit.ErrRepositoryNotExists) {
			return nil, sourceErrorf("%s has no commits", name)
		}
		if err != nil {
			return nil, err
		}
		return reachableCommit(ctx, repo, plumbing.NewHash(u.Ref), name)
	}
	if !sameOwner(c.repo, src) {
		return nil, sourceErrorf("%s belongs to another owner, so it needs a full commit SHA (40 characters) in place of %q", name, u.Ref)
	}
	commit, _, err := s.code.ResolveBranchOrTag(ctx, src.OwnerName, src.Name, u.Ref)
	if errors.Is(err, ErrRefNotFound) || errors.Is(err, gogit.ErrRepositoryNotExists) {
		return nil, sourceErrorf("%s has no branch or tag %q", name, u.Ref)
	}
	return commit, err
}

// The object store also holds the commits of pull requests, which anyone can open: only a branch or a tag vouches for
// the repository.
func reachableCommit(ctx context.Context, repo *gogit.Repository, sha plumbing.Hash, name string) (*object.Commit, error) {
	unreachable := sourceErrorf("no branch or tag of %s contains the commit %.7s", name, sha.String())
	commit, err := repo.CommitObject(sha)
	if errors.Is(err, plumbing.ErrObjectNotFound) {
		return nil, unreachable
	}
	if err != nil {
		return nil, err
	}
	refs, err := repo.References()
	if err != nil {
		return nil, err
	}
	w := newPaintWalk(repo)
	target := w.start(commit, fromA)
	err = refs.ForEach(func(r *plumbing.Reference) error {
		if r.Type() != plumbing.HashReference || !r.Name().IsBranch() && !r.Name().IsTag() {
			return nil
		}
		// A tag can point to a tree or a blob.
		if tip, err := repo.CommitObject(peelTag(repo, r.Hash())); err == nil {
			w.start(tip, fromB)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for i := 0; target.flags&fromB == 0; i++ {
		// Looking through the queue for a live tip costs as much as many steps.
		if len(w.queue) == 0 || i%1024 == 0 && !w.hasLive(fromB) {
			return nil, unreachable
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := w.step(); err != nil {
			return nil, err
		}
	}
	return commit, nil
}

func sourceFile(repo *gogit.Repository, commit *object.Commit, p string) ([]byte, error) {
	e, err := treeEntryAt(repo, commit.TreeHash, p)
	if err != nil {
		return nil, err
	}
	if e.Mode == filemode.Symlink || !e.Mode.IsFile() {
		return nil, errNoFile
	}
	blob, err := repo.BlobObject(e.Hash)
	if err != nil {
		return nil, err
	}
	if blob.Size > maxWorkflowFileBytes {
		return nil, sourceErrorf("%s is over 1 MiB", p)
	}
	return readWorkflowBlob(blob)
}

func sourceFiles(u workflow.Uses, wantWorkflow bool) []string {
	files := []string{u.Path}
	if !wantWorkflow {
		dir := u.Path
		if dir != "" {
			dir += "/"
		}
		files = []string{dir + "action.yml", dir + "action.yaml"}
	}
	return files
}

func readSource(repo *gogit.Repository, commit *object.Commit, name string, u workflow.Uses, wantWorkflow bool) (string, []byte, error) {
	files := sourceFiles(u, wantWorkflow)
	for _, f := range files {
		content, err := sourceFile(repo, commit, f)
		if errors.Is(err, errNoFile) {
			continue
		}
		return f, content, err
	}
	return "", nil, sourceErrorf("%s has no %s at %.7s", name, files[0], commit.Hash.String())
}

// runSources resolves what one Run names, and keeps what it found.
type runSources struct {
	svc    *ActionSourceService
	ctx    context.Context
	caller sourceCaller
	repos  map[workflow.Origin]*model.Repository
	// The CI files of the outside sources opened so far.
	outside map[workflow.Origin]map[string][]byte
	missing []workflow.Origin
	stored  map[[2]string]model.RunSource
	found   []model.RunSource
	// The server's own error, which is not the Workflow's fault.
	failure error
}

func originKey(o workflow.Origin) string {
	if o.Own() {
		return ""
	}
	return o.Name() + "@" + o.SHA
}

func (r *runSources) replaying(stored []model.RunSource) *runSources {
	r.stored = map[[2]string]model.RunSource{}
	for _, s := range stored {
		if s.File != "" {
			r.stored[[2]string{s.Parent, s.Written}] = s
		}
	}
	return r
}

func (r *runSources) Resolve(u workflow.Uses, wantWorkflow bool) (*workflow.Source, error) {
	parent := originKey(u.From)
	if s, ok := r.stored[[2]string{parent, u.Written}]; ok {
		r.found = append(r.found, s)
		return &workflow.Source{Origin: workflow.Origin{Host: s.Host, Owner: s.Owner, Repo: s.Repo, SHA: s.SHA}, File: s.File, Content: s.Content, SameOwner: s.SameOwner}, nil
	}
	src, err := r.resolve(u, wantWorkflow)
	var said *SourceError
	switch {
	case errors.Is(err, workflow.ErrPending):
		o := r.missing[len(r.missing)-1]
		r.found = append(r.found, model.RunSource{Parent: parent, Written: u.Written, Host: o.Host, Owner: o.Owner, Repo: o.Repo, SHA: o.SHA, Ref: u.Ref})
	case err != nil && !errors.As(err, &said):
		r.failure = cmp.Or(r.failure, err)
	case err == nil:
		o := src.Origin
		row := model.RunSource{Parent: parent, Written: u.Written, Host: o.Host, Owner: o.Owner, Repo: o.Repo, SHA: o.SHA, Ref: u.Ref,
			File: src.File, Content: src.Content, SameOwner: src.SameOwner}
		if repo := r.repos[o]; repo != nil {
			row.RepoID = repo.ID
		}
		r.found = append(r.found, row)
	}
	return src, err
}

func (s *ActionSourceService) resolver(ctx context.Context, c sourceCaller) *runSources {
	return &runSources{svc: s, ctx: ctx, caller: c, repos: map[workflow.Origin]*model.Repository{},
		outside: map[workflow.Origin]map[string][]byte{}}
}

func (r *runSources) resolve(u workflow.Uses, wantWorkflow bool) (*workflow.Source, error) {
	if u.Origin.Host != "" {
		return r.resolveOutside(u, wantWorkflow)
	}
	src, sha := r.caller.commits, r.caller.sha
	origin := u.Origin
	name := "this repository"
	var commit *object.Commit
	if !origin.Own() {
		var err error
		if u.Local {
			sha = origin.SHA
			if src = r.repos[origin]; src == nil {
				if src, err = r.svc.findRepo(r.ctx, r.caller, origin.Owner, origin.Repo); err != nil {
					return nil, err
				}
			}
		} else if src, err = r.svc.findRepo(r.ctx, r.caller, origin.Owner, origin.Repo); err != nil {
			return nil, err
		} else if commit, err = r.svc.resolveSourceRef(r.ctx, r.caller, src, u); err != nil {
			return nil, err
		} else {
			sha = commit.Hash.String()
		}
		origin = workflow.Origin{Owner: src.OwnerName, Repo: src.Name, SHA: sha}
		r.repos[origin] = src
		name = src.OwnerName + "/" + src.Name
	}
	repo, err := r.svc.code.openRepo(r.ctx, src.OwnerName, src.Name)
	if err != nil {
		return nil, err
	}
	if commit == nil {
		if commit, err = repo.CommitObject(plumbing.NewHash(sha)); err != nil {
			return nil, err
		}
	}
	file, content, err := readSource(repo, commit, name, u, wantWorkflow)
	if err != nil {
		return nil, err
	}
	return &workflow.Source{Origin: origin, File: file, Content: content, SameOwner: origin.Own() || sameOwner(r.caller.repo, src)}, nil
}
