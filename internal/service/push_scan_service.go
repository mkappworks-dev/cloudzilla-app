package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"strings"
	"time"
	"unsafe"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/storer"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/gittransport"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretscan"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// ErrSecretCheckFailed is all a pusher learns of a failure checking a push for secrets: go-git sends a vet error's
// text to the pusher.
var ErrSecretCheckFailed = errors.New("internal error checking for secrets")

const (
	postReceiveMarkBatch = 1000
	maxPushFindingBytes  = 64 << 20
)

type SecretAlertNotifier interface {
	NotifySecretAlert(ctx context.Context, repo *model.Repository, alert *model.SecretScanAlert)
}

// CloudzillaTokenResolver decides whether a czp_ or czs_ value is a live token, revoking the one it finds; without one every
// token is treated as not live and dropped.
type CloudzillaTokenResolver interface {
	ResolveLiveToken(ctx context.Context, repo *model.Repository, value string) (live bool, err error)
}

// Unlike Ruleset.Scan it can fail, so a broken scanner can be told apart from a clean blob.
type SecretScanFunc func(rules *secretscan.Ruleset, path string, content []byte, maxBytes int) ([]secretscan.Finding, error)

type PushScanService struct {
	alerts   *SecretAlertService
	cfg      config.SecretScanningConfig
	baseURL  string
	scan     SecretScanFunc
	notifier SecretAlertNotifier
	tokens   CloudzillaTokenResolver
	rules    SecretRuleSource
	code     *CodeService

	queueHistoryScan func(ctx context.Context, repoID int64) error
	postReceiveDone  func()
	// How many files the scan after the push remembers. Past that it leaves the rest to a history scan.
	maxRemembered int
}

type SecretRuleSource interface {
	For(ctx context.Context, repoID int64) (*secretscan.Ruleset, error)
}

// A push must not go unchecked because its settings could not be read. loaded is false when the defaults stand in for
// them, and the caller must see to a later scan by the real ones.
func rulesOrDefault(ctx context.Context, src SecretRuleSource, repoID int64) (rules *secretscan.Ruleset, loaded bool) {
	if src == nil {
		return secretscan.Default(), true
	}
	rules, err := src.For(ctx, repoID)
	if err != nil {
		slog.Error("secret-scan: load rules, using the built-in defaults", "repo_id", repoID, "error", err)
		return secretscan.Default(), false
	}
	return rules, true
}

func NewPushScanService(alerts *SecretAlertService, cfg config.SecretScanningConfig, baseURL string) *PushScanService {
	d := defaultSecretScanning()
	if cfg.MaxBlobBytes < 1 {
		cfg.MaxBlobBytes = d.MaxBlobBytes
	}
	if cfg.PushTimeout <= 0 {
		cfg.PushTimeout = d.PushTimeout
	}
	if cfg.MaxBlobs < 1 {
		cfg.MaxBlobs = d.MaxBlobs
	}
	return &PushScanService{
		alerts:        alerts,
		cfg:           cfg,
		maxRemembered: 1_000_000,
		baseURL:       strings.TrimRight(baseURL, "/"),
		scan: func(rules *secretscan.Ruleset, path string, content []byte, maxBytes int) ([]secretscan.Finding, error) {
			return rules.Scan(path, content, maxBytes), nil
		},
	}
}

// defaultSecretScanning backs the limits a hand-built Config leaves at zero; config.Load always sets them.
func defaultSecretScanning() config.SecretScanningConfig {
	return config.SecretScanningConfig{MaxBlobBytes: 1 << 20, PushTimeout: 10 * time.Second, MaxBlobs: 5000,
		BackfillTimeout: 5 * time.Minute, BackfillMaxBlobs: 200_000}
}

func (s *PushScanService) WithNotifier(n SecretAlertNotifier) *PushScanService {
	s.notifier = n
	return s
}

func (s *PushScanService) WithRules(r SecretRuleSource) *PushScanService {
	s.rules = r
	return s
}

func (s *PushScanService) WithHistoryScans(queue func(ctx context.Context, repoID int64) error) *PushScanService {
	s.queueHistoryScan = queue
	return s
}

func (s *PushScanService) WithCode(code *CodeService) *PushScanService {
	s.code = code
	return s
}

type singleAlertNotifier struct{ n *NotificationService }

func (a singleAlertNotifier) NotifySecretAlert(ctx context.Context, repo *model.Repository, alert *model.SecretScanAlert) {
	a.n.NotifySecretAlert(ctx, *repo, alert, 1)
}

func (s *PushScanService) WithTokenResolver(r CloudzillaTokenResolver) *PushScanService {
	s.tokens = r
	return s
}

func (s *PushScanService) WithPostReceiveDone(f func()) *PushScanService {
	s.postReceiveDone = f
	return s
}

func (s *PushScanService) WithScanner(f SecretScanFunc) *PushScanService {
	s.scan = f
	return s
}

// SecretDetectedError is the one line a pusher sees for a refused ref.
type SecretDetectedError struct {
	Type, Path string
	Line, More int
	URL        string
	Revoked    bool
}

func (e *SecretDetectedError) Error() string {
	more := ""
	if e.More > 0 {
		more = fmt.Sprintf(" and %d more", e.More)
	}
	if e.Revoked {
		return fmt.Sprintf("secret detected: Cloudzilla access token in %s:%d%s (the token was revoked); see %s",
			e.Path, e.Line, more, e.URL)
	}
	return fmt.Sprintf("secret detected: %s in %s:%d%s; if it is not a live secret, a writer can allow it at %s",
		e.Type, e.Path, e.Line, more, e.URL)
}

type pathFinding struct {
	secretscan.Finding
	Path string
}

func (f pathFinding) key(commit plumbing.Hash) string {
	return fmt.Sprintf("%s|%s|%d|%s", commit, f.Path, f.Line, f.Type)
}

// PushScan is the secret scan of one push, shared by every ref the push updates. Its methods are not safe for
// concurrent use: receive-pack vets refs one at a time, and PostReceive runs after the last.
type PushScan struct {
	svc      *PushScanService
	repo     *model.Repository
	store    storer.Storer
	pusherID int64
	// Loaded once, so a settings change during the push does not split it.
	rules        *secretscan.Ruleset
	defaultRules bool

	tips []plumbing.Hash
	// commits holds the commits no ref reached before the push, parents first.
	commits      []*object.Commit
	byHash       map[plumbing.Hash]*object.Commit
	walked       bool
	unread       map[plumbing.Hash]error
	scanned      map[plumbing.Hash]bool
	findings     map[plumbing.Hash][]pathFinding
	blobs        map[pathKey][]secretscan.Finding
	blobsRead    int
	findingBytes int
	treesVisited int
	// recorded holds the alerts a blocked push already wrote, so a second ref sharing a commit does not repeat them.
	recorded map[string]*model.SecretScanAlert
	// revokedHashes remembers the tokens this push deleted, which no longer resolve, so their other locations are recorded.
	revokedHashes map[string]bool

	incomplete   bool
	skippedTrees bool
	walkFailed   bool
	reason       string
	// unfinished holds the applied commits the push-time scan stopped before reaching; only their findings are flagged.
	unfinished map[plumbing.Hash]bool
	deadline   time.Time
	// budgeted is false for the scan after the push, which only the context bounds.
	budgeted bool
}

// Call Expect with the push's commands before the first ref is vetted.
func (s *PushScanService) Begin(repo *model.Repository, gitRepo *gogit.Repository, pusherID int64) *PushScan {
	return &PushScan{
		svc:           s,
		repo:          repo,
		store:         gitRepo.Storer,
		pusherID:      pusherID,
		byHash:        make(map[plumbing.Hash]*object.Commit),
		scanned:       make(map[plumbing.Hash]bool),
		findings:      make(map[plumbing.Hash][]pathFinding),
		blobs:         make(map[pathKey][]secretscan.Finding),
		recorded:      make(map[string]*model.SecretScanAlert),
		revokedHashes: make(map[string]bool),
		budgeted:      true,
	}
}

// A commit made in the browser: nothing has scanned it yet, and it has one parent at most.
func (s *PushScanService) ForCommit(repo *model.Repository, gitRepo *gogit.Repository, pusherID int64, commit plumbing.Hash) *PushScan {
	p := s.Begin(repo, gitRepo, pusherID)
	p.walked = true
	if c, err := object.GetCommit(p.store, commit); err == nil {
		p.commits = []*object.Commit{c}
		p.byHash[c.Hash] = c
	}
	return p
}

func (p *PushScan) Expect(cmds []*packp.Command) {
	p.tips = newValues(cmds)
}

// It fails open (nil) when the scan cannot finish; PostReceive then scans what is left.
func (p *PushScan) Check(ctx context.Context, cmd *packp.Command) error {
	if cmd.Action() == packp.Delete {
		return nil
	}
	if len(p.tips) == 0 {
		p.tips = []plumbing.Hash{cmd.New}
	}
	// The walk runs even with protection off: once the refs move, what the push added can no longer be told apart.
	p.walkTo(cmd.New)
	if !p.svc.cfg.PushProtection {
		return nil
	}
	if !p.incomplete {
		p.scanCommits(ctx, p.commits)
	}

	tip, ok := peelToCommit(p.store, cmd.New)
	if !ok {
		return nil
	}
	var blocking []blockedFinding
	seen := make(map[string]bool)
	for _, c := range p.reachable([]plumbing.Hash{tip}) {
		for _, f := range p.findings[c.Hash] {
			if f.Mode != secretscan.Block {
				continue
			}
			block, revoked := p.blocks(ctx, cmd, c.Hash, f)
			if !block {
				continue
			}
			hash := secretscan.Hash(p.repo.ID, f.Value)
			if revoked {
				blocking = append(blocking, blockedFinding{c.Hash, f, true})
				continue
			}
			k := fmt.Sprintf("%s|%s|%d", hash, f.Path, f.Line)
			if seen[k] {
				continue
			}
			seen[k] = true
			blocking = append(blocking, blockedFinding{c.Hash, f, false})
		}
	}
	if len(blocking) == 0 {
		return nil
	}
	first, err := p.recordBlocked(ctx, cmd, blocking[0])
	if err != nil {
		return err
	}
	for _, b := range blocking[1:] {
		if _, err := p.recordBlocked(ctx, cmd, b); err != nil {
			return err
		}
	}
	return &SecretDetectedError{
		Type: blocking[0].Label(), Path: blocking[0].Path, Line: blocking[0].Line, More: len(blocking) - 1,
		Revoked: blocking[0].revoked,
		URL:     fmt.Sprintf("%s/%s/%s/security/secrets/%d", p.svc.baseURL, p.repo.OwnerName, p.repo.Name, first.Number),
	}
}

// revoked marks a token deleted just now. A failed read fails open: it is logged and the scan marked incomplete, and
// PostReceive settles f.
func (p *PushScan) blocks(ctx context.Context, cmd *packp.Command, commit plumbing.Hash, f pathFinding) (block, revoked bool) {
	revoked, handled, err := p.revokeLeakedToken(ctx, cmd, commit, f)
	if err != nil {
		p.stop("revoke token", err)
		return false, false
	}
	if handled {
		return revoked, revoked
	}
	live, err := p.worthBlocking(ctx, f)
	if err != nil {
		p.stop("resolve token", err)
		return false, false
	}
	if !live {
		return false, false
	}
	closed, err := p.svc.alerts.IsClosed(ctx, p.repo.ID, secretscan.Hash(p.repo.ID, f.Value))
	if err != nil {
		p.stop("look up alert", err)
		return false, false
	}
	if closed {
		if err := p.noteClosed(ctx, f, p.sightingOf(cmd, commit, f), model.SecretEventBlocked); err != nil {
			slog.Error("push-protection: append location", "repo_id", p.repo.ID, "error", err)
		}
		return false, false
	}
	return true, false
}

func (p *PushScan) sightingOf(cmd *packp.Command, commit plumbing.Hash, f pathFinding) model.SecretSighting {
	return model.SecretSighting{CommitSHA: commit.String(), FilePath: f.Path, Ref: cmd.Name.String(), ActorID: p.pusherID}
}

// At check time the push may still be refused, so only the location is added; the scan after the push adds the event.
func (p *PushScan) noteClosed(ctx context.Context, f pathFinding, sg model.SecretSighting, kind string) error {
	if kind == model.SecretEventBlocked {
		if sg.CommitSHA == plumbing.ZeroHash.String() {
			return nil
		}
		return p.svc.alerts.AppendLocation(ctx, p.repo.ID, f.Finding, sg)
	}
	_, _, err := p.svc.alerts.Record(ctx, p.repo.ID, f.Finding, sg, kind)
	return err
}

type blockedFinding struct {
	commit plumbing.Hash
	pathFinding
	revoked bool
}

func (p *PushScan) recordBlocked(ctx context.Context, cmd *packp.Command, b blockedFinding) (*model.SecretScanAlert, error) {
	k := b.key(b.commit)
	if alert, ok := p.recorded[k]; ok {
		return alert, nil
	}
	alert, _, err := p.svc.alerts.Record(ctx, p.repo.ID, b.Finding, model.SecretSighting{
		CommitSHA: b.commit.String(), FilePath: b.Path, Ref: cmd.Name.String(), ActorID: p.pusherID,
	}, model.SecretEventBlocked)
	if err != nil {
		slog.Error("push-protection: record alert", "repo_id", p.repo.ID, "error", err)
		return nil, ErrSecretCheckFailed
	}
	if b.revoked {
		if err := p.svc.alerts.AutoRevoke(ctx, alert.ID); err != nil && !errors.Is(err, store.ErrSecretAlertState) {
			slog.Error("push-protection: close revoked alert", "repo_id", p.repo.ID, "error", err)
			return nil, ErrSecretCheckFailed
		}
	}
	p.recorded[k] = alert
	return alert, nil
}

// handled is false for any finding but a Cloudzilla token; revoked means the token was deleted just now and its alert is still to
// be recorded and closed.
func (p *PushScan) revokeLeakedToken(ctx context.Context, cmd *packp.Command, commit plumbing.Hash, f pathFinding) (revoked, handled bool, err error) {
	if f.Type != model.SecretTypeCloudzillaToken {
		return false, false, nil
	}
	r, ok := p.svc.tokens.(TokenOutcomeResolver)
	if !ok {
		return false, false, nil
	}
	hash := secretscan.Hash(p.repo.ID, f.Value)
	if p.revokedHashes[hash] {
		return true, true, nil
	}
	sg := p.sightingOf(cmd, commit, f)
	out, err := p.settleToken(ctx, r, f, sg, model.SecretEventBlocked)
	if out == TokenRevoked && err == nil {
		p.revokedHashes[hash] = true
	}
	return out == TokenRevoked, true, err
}

// A revoke is left for the caller to record.
func (p *PushScan) settleToken(ctx context.Context, r TokenOutcomeResolver, f pathFinding, sg model.SecretSighting, kind string) (TokenOutcome, error) {
	hash := secretscan.Hash(p.repo.ID, f.Value)
	closed, err := p.svc.alerts.IsClosed(ctx, p.repo.ID, hash)
	if err != nil {
		return TokenUnknown, err
	}
	if closed {
		return TokenUnknown, p.noteClosed(ctx, f, sg, kind)
	}
	out, err := r.ResolveToken(ctx, p.repo, f.Value)
	if err != nil || out == TokenUnknown || out == TokenRevoked {
		return out, err
	}
	alert, _, err := p.svc.alerts.Record(ctx, p.repo.ID, f.Finding, sg, kind)
	if err != nil {
		return out, err
	}
	if err := p.svc.alerts.Close(ctx, alert.ID, 0, model.SecretResolutionRevoked); err != nil && !errors.Is(err, store.ErrSecretAlertState) {
		return out, err
	}
	return TokenExpired, nil
}

func (p *PushScan) worthBlocking(ctx context.Context, f pathFinding) (bool, error) {
	if f.Type != model.SecretTypeCloudzillaToken {
		return true, nil
	}
	if p.svc.tokens == nil {
		return false, nil
	}
	return p.svc.tokens.ResolveLiveToken(ctx, p.repo, f.Value)
}

func (p *PushScan) walkTo(tip plumbing.Hash) {
	p.walk()
	if err := p.unread[tip]; err != nil {
		p.walkFailed = true
		p.stop("walk failed", err)
	}
}

func (p *PushScan) walk() {
	if p.walked {
		return
	}
	p.walked = true
	p.deadline = time.Now().Add(p.svc.cfg.PushTimeout)
	commits, unread, err := gittransport.AddedCommits(p.store, p.tips)
	if err != nil {
		p.walkFailed = true
		p.stop("walk failed", err)
		return
	}
	p.unread = unread
	p.commits = parentsFirstCommits(commits)
	for _, c := range p.commits {
		p.byHash[c.Hash] = c
	}
}

func (p *PushScan) ruleset(ctx context.Context) *secretscan.Ruleset {
	if p.rules == nil {
		rules, loaded := rulesOrDefault(ctx, p.svc.rules, p.repo.ID)
		p.rules, p.defaultRules = rules, !loaded
	}
	return p.rules
}

func (p *PushScan) scanCommits(ctx context.Context, commits []*object.Commit) (finished bool) {
	for _, c := range commits {
		if p.scanned[c.Hash] {
			continue
		}
		if !p.scanCommit(ctx, c) {
			return false
		}
		p.scanned[c.Hash] = true
	}
	return true
}

func (p *PushScan) scanCommit(ctx context.Context, c *object.Commit) bool {
	// A commit a stopped scan left half done is scanned again from the start.
	delete(p.findings, c.Hash)
	p.treesVisited = 0
	tree, err := c.Tree()
	if err != nil {
		p.stop("read tree", err)
		return false
	}
	var bases []*object.Tree
	for _, ph := range c.ParentHashes {
		if pc, err := object.GetCommit(p.store, ph); err == nil {
			if t, err := pc.Tree(); err == nil {
				bases = append(bases, t)
			}
		}
	}
	return p.scanTree(ctx, c.Hash, tree, bases, "")
}

// bases are the same directory's trees in the commit's parents.
func (p *PushScan) scanTree(ctx context.Context, commit plumbing.Hash, tree *object.Tree, bases []*object.Tree, prefix string) bool {
	if descend, ok := p.visitTree(ctx, prefix); !descend {
		return ok
	}
	known := make(map[plumbing.Hash][]object.TreeEntry)
	for _, b := range bases {
		if b.Hash == tree.Hash {
			return true
		}
		for _, e := range b.Entries {
			if e.Mode != filemode.Submodule {
				known[e.Hash] = append(known[e.Hash], e)
			}
		}
	}
	for _, e := range tree.Entries {
		if was, ok := sameKind(known[e.Hash], e); ok {
			if was.Name != e.Name && p.ruleset(ctx).HasPaths() && !p.scanMoved(ctx, commit, e, prefix+was.Name, prefix+e.Name) {
				return false
			}
			continue
		}
		switch e.Mode {
		case filemode.Submodule, filemode.Symlink:
		case filemode.Dir:
			sub, err := object.GetTree(p.store, e.Hash)
			if err != nil {
				p.stop("read tree", err)
				return false
			}
			var subBases []*object.Tree
			for _, b := range bases {
				for _, be := range b.Entries {
					if be.Name == e.Name && be.Mode == filemode.Dir {
						if bt, err := object.GetTree(p.store, be.Hash); err == nil {
							subBases = append(subBases, bt)
						}
					}
				}
			}
			if !p.scanTree(ctx, commit, sub, subBases, prefix+e.Name+"/") {
				return false
			}
		default:
			if !p.scanBlob(ctx, commit, prefix+e.Name, e.Hash) {
				return false
			}
		}
	}
	return true
}

func sameKind(known []object.TreeEntry, e object.TreeEntry) (was object.TreeEntry, ok bool) {
	for _, k := range known {
		if (k.Mode == filemode.Dir) != (e.Mode == filemode.Dir) {
			continue
		}
		if k.Name == e.Name {
			return k, true
		}
		was, ok = k, true
	}
	return was, ok
}

// scanMoved checks only what a rename brought out of an ignored or alert-only path: the rest was checked where it was.
func (p *PushScan) scanMoved(ctx context.Context, commit plumbing.Hash, e object.TreeEntry, from, to string) bool {
	switch e.Mode {
	case filemode.Submodule, filemode.Symlink:
		return true
	case filemode.Dir:
		if descend, ok := p.visitTree(ctx, to); !descend {
			return ok
		}
		tree, err := object.GetTree(p.store, e.Hash)
		if err != nil {
			p.stop("read tree", err)
			return false
		}
		for _, sub := range tree.Entries {
			if !p.scanMoved(ctx, commit, sub, from+"/"+sub.Name, to+"/"+sub.Name) {
				return false
			}
		}
		return true
	}
	rules := p.ruleset(ctx)
	return rules.PathMode(from) >= rules.PathMode(to) || p.scanBlob(ctx, commit, to, e.Hash)
}

// visitTree bounds the walk itself: one tree can sit at exponentially many paths without a new blob to read. Past its
// tree limits it skips the tree and not the push, so one commit cannot hide the others from the scan.
func (p *PushScan) visitTree(ctx context.Context, path string) (descend, ok bool) {
	p.treesVisited++
	switch {
	case ctx.Err() != nil || p.budgeted && time.Now().After(p.deadline):
		p.stop("timeout", nil)
		return false, false
	case p.treesVisited > maxTreeVisits || len(path) > maxTreePath:
		p.skippedTrees = true
		p.stop("max_trees", nil)
		return false, true
	}
	return true, true
}

func (p *PushScan) scanBlob(ctx context.Context, commit plumbing.Hash, path string, h plumbing.Hash) bool {
	at := pathKeyOf(path, h)
	fs, ok := p.blobs[at]
	if !ok {
		if p.budgeted {
			switch {
			case ctx.Err() != nil || time.Now().After(p.deadline):
				p.stop("timeout", nil)
				return false
			case p.blobsRead >= p.svc.cfg.MaxBlobs:
				p.stop("max_blobs", nil)
				return false
			}
		} else if ctx.Err() != nil {
			p.stop("canceled", ctx.Err())
			return false
		} else if len(p.blobs) >= p.svc.maxRemembered {
			p.stop("max_remembered", nil)
			return false
		}
		obj, err := p.store.EncodedObject(plumbing.BlobObject, h)
		if err != nil {
			p.stop("read blob", err)
			return false
		}
		if obj.Size() > int64(p.svc.cfg.MaxBlobBytes) {
			p.blobs[at] = nil
			return true
		}
		content, err := readBlob(obj)
		if err != nil {
			p.stop("read blob", err)
			return false
		}
		p.blobsRead++
		if fs, err = p.svc.scan(p.ruleset(ctx), path, content, p.svc.cfg.MaxBlobBytes); err != nil {
			p.stop("scanner error", err)
			return false
		}
		p.blobs[at] = fs
	}
	for _, f := range fs {
		if p.findingBytes += len(path) + len(f.Value) + int(unsafe.Sizeof(pathFinding{})); p.findingBytes > maxPushFindingBytes {
			p.stop("max_findings", nil)
			return false
		}
		p.findings[commit] = append(p.findings[commit], pathFinding{Finding: f, Path: path})
	}
	return true
}

func readBlob(obj plumbing.EncodedObject) ([]byte, error) {
	r, err := obj.Reader()
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	return io.ReadAll(r)
}

func (p *PushScan) stop(reason string, err error) {
	if p.incomplete {
		return
	}
	p.incomplete = true
	p.reason = reason
	attrs := []any{"repo_id", p.repo.ID, "reason", reason, "blobs", p.blobsRead,
		"commits_scanned", len(p.scanned), "commits_total", len(p.commits)}
	if err != nil {
		attrs = append(attrs, "error", err)
	}
	slog.Warn("push-protection: scan incomplete", attrs...)
}

func (p *PushScan) reachable(tips []plumbing.Hash) []*object.Commit {
	return reachableCommits(p.commits, p.byHash, tips)
}

// reachableCommits keeps the order of commits.
func reachableCommits(commits []*object.Commit, byHash map[plumbing.Hash]*object.Commit, tips []plumbing.Hash) []*object.Commit {
	in := make(map[plumbing.Hash]bool)
	stack := append([]plumbing.Hash(nil), tips...)
	for len(stack) > 0 {
		h := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		c, ok := byHash[h]
		if !ok || in[h] {
			continue
		}
		in[h] = true
		stack = append(stack, c.ParentHashes...)
	}
	var out []*object.Commit
	for _, c := range commits {
		if in[c.Hash] {
			out = append(out, c)
		}
	}
	return out
}

func (p *PushScan) PostReceive(ctx context.Context, commands []*packp.Command) {
	if p.svc.postReceiveDone != nil {
		defer p.svc.postReceiveDone()
	}
	if p.svc.code != nil && p.svc.code.refAccess != nil {
		defer p.svc.code.refAccess.ReleaseSecrets(ctx, p.repo)
	}
	var tips []plumbing.Hash
	refOf := make(map[plumbing.Hash]string)
	for _, cmd := range commands {
		if cmd.Action() == packp.Delete {
			continue
		}
		if tip, ok := peelToCommit(p.store, cmd.New); ok {
			tips = append(tips, tip)
			if _, dup := refOf[tip]; !dup {
				refOf[tip] = cmd.Name.String()
			}
		}
	}
	if p.walkFailed {
		p.scanHistory(ctx)
	}
	applied := p.reachable(tips)
	if len(applied) == 0 {
		return
	}
	p.budgeted = false
	p.unfinished = make(map[plumbing.Hash]bool)
	for _, c := range applied {
		p.unfinished[c.Hash] = p.incomplete && !p.scanned[c.Hash]
	}
	p.scanRest(ctx, applied)

	repoID := p.repo.ID
	blocked := p.blockedBeforeRecording(ctx, applied)
	for _, c := range applied {
		if len(p.findings[c.Hash]) == 0 {
			continue
		}
		ref := p.refFor(c, refOf)
		for _, f := range p.findings[c.Hash] {
			if !p.recordAfterPush(ctx, c, f, ref) {
				return
			}
		}
	}
	shas := make([]string, 0, len(applied))
	for _, c := range applied {
		shas = append(shas, c.Hash.String())
	}
	for len(shas) > 0 {
		n := min(len(shas), postReceiveMarkBatch)
		if err := p.svc.alerts.MarkReached(ctx, repoID, shas[:n]); err != nil {
			slog.Error("secret-scan: mark reached", "repo_id", repoID, "error", err)
			return
		}
		shas = shas[n:]
	}
	p.notifyReached(ctx, blocked)
}

// scanRest keeps back part of ctx's time to record what it finds, and leaves what it cannot finish to a history scan.
func (p *PushScan) scanRest(ctx context.Context, applied []*object.Commit) {
	scanCtx := ctx
	if deadline, ok := ctx.Deadline(); ok {
		var cancel context.CancelFunc
		scanCtx, cancel = context.WithTimeout(ctx, time.Until(deadline)*3/4)
		defer cancel()
	}
	p.incomplete = false
	finished := p.scanCommits(scanCtx, applied)
	// The history scan skips the same trees, but it marks the repository as not fully scanned.
	if finished && !p.skippedTrees && !p.defaultRules {
		return
	}
	p.scanHistory(ctx)
}

func (p *PushScan) scanHistory(ctx context.Context) {
	if p.svc.queueHistoryScan == nil {
		return
	}
	if err := p.svc.queueHistoryScan(ctx, p.repo.ID); err != nil {
		slog.Error("secret-scan: queue history scan", "repo_id", p.repo.ID, "error", err)
	}
}

func (p *PushScan) blockedBeforeRecording(ctx context.Context, applied []*object.Commit) []model.SecretScanAlert {
	if p.svc.notifier == nil {
		return nil
	}
	seen := make(map[string]bool)
	var hashes []string
	for _, c := range applied {
		for _, f := range p.findings[c.Hash] {
			if h := secretscan.Hash(p.repo.ID, f.Value); !seen[h] {
				seen[h] = true
				hashes = append(hashes, h)
			}
		}
	}
	alerts, err := p.svc.alerts.BlockedOpen(ctx, p.repo.ID, hashes)
	if err != nil {
		slog.Error("secret-scan: look up blocked alerts", "repo_id", p.repo.ID, "error", err)
	}
	return alerts
}

// This is the first time admins hear of these alerts, since a blocked push notifies no one.
func (p *PushScan) notifyReached(ctx context.Context, was []model.SecretScanAlert) {
	for i := range was {
		now, err := p.svc.alerts.Get(ctx, FullView(p.repo), was[i].Number)
		if err != nil {
			slog.Error("secret-scan: reload alert", "repo_id", p.repo.ID, "error", err)
			continue
		}
		if !now.Blocked {
			p.svc.notifier.NotifySecretAlert(ctx, p.repo, now)
		}
	}
}

func (p *PushScan) refFor(c *object.Commit, refOf map[plumbing.Hash]string) string {
	refs := make([]string, 0, len(refOf))
	for tip, ref := range refOf {
		for _, r := range p.reachable([]plumbing.Hash{tip}) {
			if r.Hash == c.Hash {
				refs = append(refs, ref)
				break
			}
		}
	}
	sort.Strings(refs)
	if len(refs) == 0 {
		return ""
	}
	return refs[0]
}

// recordAfterPush reports false when the database fails.
func (p *PushScan) recordAfterPush(ctx context.Context, c *object.Commit, f pathFinding, ref string) bool {
	if f.Type == model.SecretTypeCloudzillaToken {
		if r, ok := p.svc.tokens.(TokenOutcomeResolver); ok {
			return p.revokeAfterPush(ctx, r, c, f, ref)
		}
	}
	live, err := p.worthBlocking(ctx, f)
	if err != nil {
		slog.Error("secret-scan: resolve token", "repo_id", p.repo.ID, "error", err)
		return true
	}
	if !live {
		return true
	}
	alert, created, err := p.svc.alerts.Record(ctx, p.repo.ID, f.Finding, model.SecretSighting{
		CommitSHA: c.Hash.String(), FilePath: f.Path, Ref: ref, ActorID: p.pusherID, Incomplete: p.unfinished[c.Hash],
	}, model.SecretEventFound)
	if err != nil {
		slog.Error("secret-scan: record alert", "repo_id", p.repo.ID, "error", err)
		return false
	}
	if created && p.svc.notifier != nil {
		p.svc.notifier.NotifySecretAlert(ctx, p.repo, alert)
	}
	return true
}

func (p *PushScan) revokeAfterPush(ctx context.Context, r TokenOutcomeResolver, c *object.Commit, f pathFinding, ref string) bool {
	sg := model.SecretSighting{CommitSHA: c.Hash.String(), FilePath: f.Path, Ref: ref, ActorID: p.pusherID, Incomplete: p.unfinished[c.Hash]}
	out, err := p.settleToken(ctx, r, f, sg, model.SecretEventFound)
	if err != nil {
		slog.Error("secret-scan: settle token", "repo_id", p.repo.ID, "error", err)
		return false
	}
	if out != TokenRevoked {
		return true
	}
	alert, _, err := p.svc.alerts.Record(ctx, p.repo.ID, f.Finding, sg, model.SecretEventFound)
	if err == nil {
		err = p.svc.alerts.AutoRevoke(ctx, alert.ID)
		if errors.Is(err, store.ErrSecretAlertState) {
			err = nil
		}
	}
	if err != nil {
		slog.Error("secret-scan: record revoked token", "repo_id", p.repo.ID, "error", err)
		return false
	}
	return true
}

func peelToCommit(s storer.EncodedObjectStorer, h plumbing.Hash) (plumbing.Hash, bool) {
	for range 16 {
		if _, err := object.GetCommit(s, h); err == nil {
			return h, true
		}
		tag, err := object.GetTag(s, h)
		if err != nil {
			return plumbing.ZeroHash, false
		}
		h = tag.Target
	}
	return plumbing.ZeroHash, false
}

func parentsFirstCommits(cs []*object.Commit) []*object.Commit {
	in := make(map[plumbing.Hash]*object.Commit, len(cs))
	for _, c := range cs {
		in[c.Hash] = c
	}
	done := make(map[plumbing.Hash]bool, len(cs))
	out := make([]*object.Commit, 0, len(cs))
	for _, c := range cs {
		stack := []*object.Commit{c}
		for len(stack) > 0 {
			top := stack[len(stack)-1]
			if done[top.Hash] {
				stack = stack[:len(stack)-1]
				continue
			}
			ready := true
			for _, ph := range top.ParentHashes {
				if pc, ok := in[ph]; ok && !done[ph] {
					stack = append(stack, pc)
					ready = false
				}
			}
			if ready {
				done[top.Hash] = true
				out = append(out, top)
				stack = stack[:len(stack)-1]
			}
		}
	}
	return out
}
