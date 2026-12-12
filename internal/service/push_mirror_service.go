package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	gogit "github.com/go-git/go-git/v5"
	gitconfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/transport"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretbox"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// MaxPushMirrorsPerRepo caps how many remotes one repo pushes to.
const MaxPushMirrorsPerRepo = 10

// divergedNamesShown keeps the note in last_error short for a repo that diverged everywhere.
// go-git insists the options name the remote it was built with.
const pushMirrorRemoteName = "push-mirror"

const divergedNamesShown = 5

var (
	ErrPushMirrorNotFound = errors.New("push mirror not found")
	ErrPushMirrorLimit    = fmt.Errorf("a repository can have at most %d push mirrors", MaxPushMirrorsPerRepo)
)

// PushMirrorURLError is a remote URL refused at save time, worded for the form.
type PushMirrorURLError struct{ Reason string }

func (e *PushMirrorURLError) Error() string { return e.Reason }

// PushMirrorService copies repos' branches and tags to remotes.
type PushMirrorService struct {
	mirrors   *store.PushMirrorStore
	repoStore *store.RepoStore
	secrets   *secretbox.Box
	git       config.GitConfig
	cfg       config.MirrorConfig
	wake      chan struct{}

	// Shutdown cancels stopCtx, under which syncs run, and waits on inflight.
	stopCtx  context.Context
	stop     context.CancelFunc
	stopping atomic.Bool
	inflight sync.WaitGroup
}

func NewPushMirrorService(mirrors *store.PushMirrorStore, repoStore *store.RepoStore, secrets *secretbox.Box,
	git config.GitConfig, cfg config.MirrorConfig) *PushMirrorService {
	stopCtx, stop := context.WithCancel(context.Background())
	return &PushMirrorService{mirrors: mirrors, repoStore: repoStore, secrets: secrets, git: git, cfg: cfg,
		wake: make(chan struct{}, 1), stopCtx: stopCtx, stop: stop}
}

// Enabled reports whether mirror.enabled is set, which runs the push loop too.
func (s *PushMirrorService) Enabled() bool { return s.cfg.Enabled }

func (s *PushMirrorService) Interval(requested time.Duration) (time.Duration, error) {
	return resolveMirrorInterval(s.cfg, requested)
}

func (s *PushMirrorService) IntervalChoices() []MirrorIntervalChoice {
	return mirrorIntervalChoices(s.cfg)
}

func (s *PushMirrorService) List(ctx context.Context, repoID int64) ([]model.PushMirror, error) {
	return s.mirrors.ListByRepo(ctx, repoID)
}

// Get returns ErrPushMirrorNotFound when repoID has no push mirror id.
func (s *PushMirrorService) Get(ctx context.Context, repoID, id int64) (*model.PushMirror, error) {
	m, err := s.mirrors.Get(ctx, repoID, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrPushMirrorNotFound
	}
	return m, err
}

// PushMirrorInput is a new push mirror; a zero Interval means mirror.default_interval.
type PushMirrorInput struct {
	RemoteURL, AuthUsername, AuthToken string
	KeepDivergentRefs, SyncOnPush      bool
	Interval                           time.Duration
}

// Create adds a push mirror, due at once.
func (s *PushMirrorService) Create(ctx context.Context, repoID, actorID int64, in PushMirrorInput) (*model.PushMirror, error) {
	remote, err := s.checkRemote(ctx, in.RemoteURL)
	if err != nil {
		return nil, err
	}
	username := strings.TrimSpace(in.AuthUsername)
	if in.AuthToken != "" && username == "" {
		return nil, ErrImportCredentials
	}
	if err := s.checkTokenTransport(remote, in.AuthToken != ""); err != nil {
		return nil, err
	}
	interval, err := s.Interval(in.Interval)
	if err != nil {
		return nil, err
	}
	m := &model.PushMirror{RepoID: repoID, RemoteURL: remote, AuthUsername: username, KeepDivergentRefs: in.KeepDivergentRefs,
		SyncOnPush: in.SyncOnPush, Interval: interval, CreatedBy: actorID}
	if in.AuthToken != "" {
		if m.AuthTokenEnc, err = sealMirrorToken(s.secrets, in.AuthToken); err != nil {
			return nil, err
		}
	}
	if err := s.mirrors.Create(ctx, m, MaxPushMirrorsPerRepo); err != nil {
		if errors.Is(err, store.ErrPushMirrorLimit) {
			return nil, ErrPushMirrorLimit
		}
		return nil, err
	}
	s.Wake()
	return m, nil
}

// checkRemote parses the URL and, unless local networks are allowed, refuses a
// host that resolves to a private address; dialing re-checks every connection.
func (s *PushMirrorService) checkRemote(ctx context.Context, raw string) (string, error) {
	remote, err := ParseImportURL(raw)
	if err != nil {
		return "", err
	}
	if s.cfg.AllowLocalNetworks {
		return remote, nil
	}
	u, err := url.Parse(remote)
	if err != nil {
		return "", ErrImportURL
	}
	// A host that doesn't resolve yet is left to the dial-time check.
	var blocked *PrivateNetworkError
	if _, err := resolvePublic(ctx, u.Hostname()); errors.As(err, &blocked) {
		return "", &PushMirrorURLError{Reason: blocked.Error() + ". An administrator can allow this with mirror.allow_local_networks."}
	}
	return remote, nil
}

// checkTokenTransport refuses a token bound for a plain-http remote. Pull mirrors allow it, but a push mirror's token
// can write. Local-network mode is for test and lab setups, which have no TLS.
func (s *PushMirrorService) checkTokenTransport(remote string, hasToken bool) error {
	if !hasToken || s.cfg.AllowLocalNetworks || !strings.HasPrefix(remote, "http://") {
		return nil
	}
	return &PushMirrorURLError{Reason: "A token is sent only over https: use an https:// URL."}
}

// PushMirrorUpdate changes a push mirror's settings; a nil field keeps its value, and so does an empty AuthToken.
type PushMirrorUpdate struct {
	RemoteURL, AuthUsername, AuthToken *string
	ClearToken                         bool
	KeepDivergentRefs, SyncOnPush      *bool
	Interval                           *time.Duration
}

// Update saves u and returns the fields it changed. A new remote or new
// credentials are tried at once; a new interval counts from the last sync.
func (s *PushMirrorService) Update(ctx context.Context, repoID, id int64, u PushMirrorUpdate) (*model.PushMirror, []string, error) {
	m, err := s.Get(ctx, repoID, id)
	if err != nil {
		return nil, nil, err
	}
	var changed []string
	if u.RemoteURL != nil {
		remote, err := s.checkRemote(ctx, *u.RemoteURL)
		if err != nil {
			return nil, nil, err
		}
		if remote != m.RemoteURL {
			m.RemoteURL, changed = remote, append(changed, "remote_url")
		}
	}
	if u.AuthUsername != nil {
		if name := strings.TrimSpace(*u.AuthUsername); name != m.AuthUsername {
			m.AuthUsername, changed = name, append(changed, "auth_username")
		}
	}
	switch {
	case u.ClearToken && m.AuthTokenEnc != nil:
		m.AuthTokenEnc, changed = nil, append(changed, "auth_token")
	case !u.ClearToken && u.AuthToken != nil && *u.AuthToken != "":
		if m.AuthTokenEnc, err = sealMirrorToken(s.secrets, *u.AuthToken); err != nil {
			return nil, nil, err
		}
		changed = append(changed, "auth_token")
	}
	if m.AuthTokenEnc != nil && m.AuthUsername == "" {
		return nil, nil, ErrImportCredentials
	}
	if err := s.checkTokenTransport(m.RemoteURL, m.AuthTokenEnc != nil); err != nil {
		return nil, nil, err
	}
	if u.KeepDivergentRefs != nil && *u.KeepDivergentRefs != m.KeepDivergentRefs {
		m.KeepDivergentRefs, changed = *u.KeepDivergentRefs, append(changed, "keep_divergent_refs")
	}
	if u.SyncOnPush != nil && *u.SyncOnPush != m.SyncOnPush {
		m.SyncOnPush, changed = *u.SyncOnPush, append(changed, "sync_on_push")
	}
	intervalChanged := false
	if u.Interval != nil {
		interval, err := s.Interval(*u.Interval)
		if err != nil {
			return nil, nil, err
		}
		if interval != m.Interval {
			m.Interval, intervalChanged, changed = interval, true, append(changed, "interval")
		}
	}

	sched := store.MirrorKeepSchedule
	switch {
	case slices.ContainsFunc(changed, func(f string) bool { return f != "interval" && f != "sync_on_push" }):
		sched = store.MirrorSyncNow
	case intervalChanged:
		sched = store.MirrorFromLastSync
	}
	if err := s.mirrors.Update(ctx, m, sched); err != nil {
		return nil, nil, err
	}
	if sched == store.MirrorSyncNow {
		s.Wake()
	}
	return m, changed, nil
}

func (s *PushMirrorService) Delete(ctx context.Context, repoID, id int64) error {
	deleted, err := s.mirrors.Delete(ctx, repoID, id)
	if err != nil {
		return err
	}
	if !deleted {
		return ErrPushMirrorNotFound
	}
	return nil
}

// SyncNow makes one push mirror due and wakes the loop.
func (s *PushMirrorService) SyncNow(ctx context.Context, repoID, id int64) error {
	found, err := s.mirrors.MarkDue(ctx, repoID, id)
	if err != nil {
		return err
	}
	if !found {
		return ErrPushMirrorNotFound
	}
	s.Wake()
	return nil
}

// OnRefsChanged makes the repo's sync_on_push mirrors due. It only writes the
// schedule, so a push never waits on a remote; the loop does the push.
func (s *PushMirrorService) OnRefsChanged(ctx context.Context, repoID int64) {
	n, err := s.mirrors.MarkDueOnPush(ctx, repoID)
	if err != nil {
		slog.Error("push mirror: queue sync on push failed", "repo_id", repoID, "error", err)
		return
	}
	if n > 0 {
		s.Wake()
	}
}

// OnRefsChangedAsync is OnRefsChanged off the caller's goroutine, for request paths.
func (s *PushMirrorService) OnRefsChangedAsync(repoID int64) {
	concurrency.Go("push_mirror.on_push", func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		s.OnRefsChanged(ctx, repoID)
	})
}

// Sync pushes the repo's branches and tags to the remote. note is "" or the
// diverged refs a keep-divergent mirror left alone, which is not a failure.
// Failures the admins can act on are a *MirrorSyncError.
func (s *PushMirrorService) Sync(ctx context.Context, m *model.PushMirror) (note string, err error) {
	installImportTransport()
	repo, err := s.repoStore.GetByID(ctx, m.RepoID)
	if err != nil {
		return "", fmt.Errorf("push mirror sync: load repo %d: %w", m.RepoID, err)
	}
	auth, err := openMirrorAuth(s.secrets, m.AuthUsername, m.AuthTokenEnc)
	if err != nil {
		return "", err
	}
	gitDir, err := RepoDir(s.git.ReposRoot, repo.OwnerName, repo.Name+".git")
	if err != nil {
		return "", err
	}
	local, err := gogit.PlainOpen(gitDir)
	if err != nil {
		return "", fmt.Errorf("push mirror sync: open repo: %w", err)
	}

	// The responses are a ref advertisement and a short report, so only those two caps apply.
	guard := &importGuard{allowLocal: s.cfg.AllowLocalNetworks, maxRefsBytes: importMaxRefsBytes, maxErrorBytes: importMaxErrorBodyBytes}
	ctx = withImportGuard(ctx, guard)
	localRefs, err := mirroredRefs(local)
	if err != nil {
		return "", err
	}
	// With prune, pushing from a repo with no branches or tags would empty the remote.
	if len(localRefs) == 0 {
		return "", nil
	}
	remote := gogit.NewRemote(local.Storer, &gitconfig.RemoteConfig{Name: pushMirrorRemoteName, URLs: []string{m.RemoteURL}})

	advertised, err := remote.ListContext(ctx, &gogit.ListOptions{Auth: auth})
	if err != nil && !errors.Is(err, transport.ErrEmptyRemoteRepository) {
		return "", s.pushError(ctx, repo, guard, err)
	}
	remoteRefs := map[plumbing.ReferenceName]plumbing.Hash{}
	for _, r := range advertised {
		if r.Type() == plumbing.HashReference && (r.Name().IsBranch() || r.Name().IsTag()) {
			remoteRefs[r.Name()] = r.Hash()
		}
	}
	plan := planPush(local, localRefs, remoteRefs, m.KeepDivergentRefs)
	if len(plan.specs) > 0 {
		err = remote.PushContext(ctx, &gogit.PushOptions{RemoteName: pushMirrorRemoteName, Auth: auth, RefSpecs: plan.specs})
		if err := s.pushResult(ctx, repo, guard, err); err != nil {
			return "", err
		}
	}
	return divergedNote(plan.diverged), nil
}

type pushPlan struct {
	specs    []gitconfig.RefSpec
	diverged []string
}

// planPush spells out every ref to write or delete rather than using go-git's
// wildcard refspecs with Prune: with a "+" refspec its prune reverses the spec
// into a destination that starts with "+", matches no local ref, and deletes
// every remote branch and tag it also pushes.
//
// Overwriting forces each changed ref and deletes remote refs we lack. Keeping
// pushes new refs and fast-forwards only, leaves remote-only refs alone, and
// reports the rest as diverged: a remote tip we don't hold can't be proven an
// ancestor, and a tag that exists elsewhere never moves.
func planPush(local *gogit.Repository, localRefs, remoteRefs map[plumbing.ReferenceName]plumbing.Hash, keep bool) pushPlan {
	var plan pushPlan
	for name, hash := range localRefs {
		theirs, exists := remoteRefs[name]
		switch {
		case !exists:
			plan.specs = append(plan.specs, gitconfig.RefSpec(name.String()+":"+name.String()))
		case theirs == hash:
		case !keep:
			plan.specs = append(plan.specs, gitconfig.RefSpec("+"+name.String()+":"+name.String()))
		case !name.IsTag() && remoteIsAncestor(local, theirs, hash):
			plan.specs = append(plan.specs, gitconfig.RefSpec(name.String()+":"+name.String()))
		default:
			plan.diverged = append(plan.diverged, name.Short())
		}
	}
	if !keep {
		for name := range remoteRefs {
			if _, ok := localRefs[name]; !ok {
				plan.specs = append(plan.specs, gitconfig.RefSpec(":"+name.String()))
			}
		}
	}
	slices.Sort(plan.specs)
	slices.Sort(plan.diverged)
	return plan
}

func remoteIsAncestor(local *gogit.Repository, theirs, ours plumbing.Hash) bool {
	theirCommit, err := local.CommitObject(theirs)
	if err != nil {
		return false
	}
	ourCommit, err := local.CommitObject(ours)
	if err != nil {
		return false
	}
	ok, err := isAncestor(local, theirCommit, ourCommit)
	return err == nil && ok
}

func divergedNote(names []string) string {
	if len(names) == 0 {
		return ""
	}
	shown := names
	if len(shown) > divergedNamesShown {
		shown = shown[:divergedNamesShown]
	}
	list := strings.Join(shown, ", ")
	if more := len(names) - len(shown); more > 0 {
		list += " and " + strconv.Itoa(more) + " more"
	}
	return strconv.Itoa(len(names)) + " " + pluralRefs(len(names)) + " diverged: " + list
}

func pluralRefs(n int) string {
	if n == 1 {
		return "ref"
	}
	return "refs"
}

func (s *PushMirrorService) pushResult(ctx context.Context, repo *model.Repository, guard *importGuard, err error) error {
	if err == nil || errors.Is(err, gogit.NoErrAlreadyUpToDate) {
		return nil
	}
	return s.pushError(ctx, repo, guard, err)
}

const remoteMessageMax = 200

func (s *PushMirrorService) pushError(ctx context.Context, repo *model.Repository, guard *importGuard, err error) error {
	var blocked *PrivateNetworkError
	msg := ""
	switch {
	case errors.As(guard.failure(), &blocked):
		msg = blocked.Host + " resolves to a private network address. An administrator can allow this with mirror.allow_local_networks."
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		msg = "The push took longer than " + formatImportTimeout(s.cfg.Timeout) + " and was stopped."
	case errors.Is(err, transport.ErrAuthenticationRequired), errors.Is(err, transport.ErrAuthorizationFailed),
		errors.Is(err, transport.ErrRepositoryNotFound):
		msg = "The remote repository was not found, or the stored credentials were rejected."
	case errors.Is(err, gogit.ErrDeleteRefNotSupported):
		msg = "The remote can't delete refs, so branches and tags removed here stay there."
	case errors.Is(err, gogit.ErrForceNeeded):
		msg = "A remote branch moved while pushing. The next sync retries."
	case isRemoteRefusal(err):
		msg = "The remote refused the push: " + truncateRunes(err.Error(), remoteMessageMax)
	default:
		slog.Error("push mirror sync failed", "repo_id", repo.ID, "owner", repo.OwnerName, "repo", repo.Name, "error", err)
		msg = "The push failed. Check that the remote is reachable and accepts pushes from the stored credentials."
	}
	return &MirrorSyncError{Msg: msg, Err: err}
}

// isRemoteRefusal spots a report-status rejection, whose text is the remote's own and never carries our token.
func isRemoteRefusal(err error) bool {
	text := err.Error()
	return strings.HasPrefix(text, "command error on ") || strings.HasPrefix(text, "unpack error")
}
