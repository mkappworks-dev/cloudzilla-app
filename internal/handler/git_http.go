package handler

import (
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/format/pktline"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/gittransport"
	"github.com/mkappworks-dev/cloudzilla-app/internal/metrics"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/requester"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func validGitName(name string) bool {
	return service.ValidateName(name) == nil
}

type gitUser struct {
	ID       int64
	Username string
	Targets  []string // the repos and orgs the user's token is limited to, if any
	ReadOnly bool
}

// Claims are set by the auth middleware after it enforced token scopes. Auth never sees a Basic PAT, so its scopes and
// targets are enforced here: the error says what the token lacks for r. Callers answer it with 403, not 401, because on a
// 401 git's credential helper erases the token.
func (h *Handler) resolveGitUser(r *http.Request) (*gitUser, error) {
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		return &gitUser{ID: claims.UserID, Username: claims.Username, Targets: claims.Targets, ReadOnly: !middleware.AllowsRepoWrite(claims)}, nil
	}
	_, password, ok := r.BasicAuth()
	if !ok || !strings.HasPrefix(password, "czp_") {
		return nil, nil
	}
	token, user, err := middleware.ValidatePAT(r, h.Services.AccessToken, password)
	if errors.Is(err, service.ErrAccountSuspended) {
		return nil, err
	}
	if err != nil {
		return nil, nil
	}
	if token.SigningKey != "" {
		return nil, fmt.Errorf("personal access token %q is bound to a signing key, which git can't sign with; use a token without one", token.Name)
	}
	tokenID := token.ID
	concurrency.Go("access_token.update_last_used", func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := h.Services.AccessToken.UpdateLastUsed(ctx, tokenID); err != nil {
			slog.Warn("access token last_used update failed", "token_id", tokenID, "error", err)
		}
	})
	claims := middleware.PATClaims(token, user)
	if !middleware.ScopeAllows(claims, r) {
		return nil, fmt.Errorf("personal access token lacks the %s scope", middleware.RequiredScope(r))
	}
	if len(claims.Targets) > 0 && !middleware.TargetAllows(claims.Targets, r) {
		return nil, errors.New("personal access token isn't allowed for this repository")
	}
	return &gitUser{ID: user.ID, Username: user.Username, Targets: token.Targets, ReadOnly: !middleware.AllowsRepoWrite(claims)}, nil
}

func gitAuthChallenge(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
	http.Error(w, "authentication required", http.StatusUnauthorized)
}

// gitReadableRepo resolves the caller and loads a repo they may read, or push one branch of by a maintainer's grant. Everything
// that can fail without revealing the repo (path, token) is checked first, and a
// caller who can't read the repo gets exactly what a missing repo gets: a 401
// challenge when anonymous, so git prompts for credentials, otherwise a 404.
func (h *Handler) gitReadableRepo(w http.ResponseWriter, r *http.Request, owner, repoName string) (*model.Repository, *gitUser, *service.JobToken, bool) {
	if !validGitName(owner) || !validGitName(repoName) {
		http.Error(w, "invalid repository path", http.StatusBadRequest)
		return nil, nil, nil, false
	}
	if _, password, ok := r.BasicAuth(); ok && strings.HasPrefix(password, service.JobTokenPrefix) {
		repo, job, ok := h.gitJobTokenRepo(w, r, owner, repoName, password)
		return repo, nil, job, ok
	}
	gu, err := h.resolveGitUser(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return nil, nil, nil, false
	}
	var uid *int64
	if gu != nil {
		uid = &gu.ID
	}
	repo, err := h.Services.Repo.Get(r.Context(), owner, repoName)
	if err == nil && (h.Services.Repo.CanRead(r.Context(), repo, uid) || gu != nil && h.Services.HeadGrant.Any(r.Context(), repo, gu.ID)) {
		return repo, gu, nil, true
	}
	if err != nil {
		// Only a caller who can read the target is told the repo moved.
		if moved, aerr := h.Services.Repo.ResolveAlias(r.Context(), owner, repoName); aerr == nil &&
			(h.Services.Repo.CanRead(r.Context(), moved, uid) || gu != nil && h.Services.HeadGrant.Any(r.Context(), moved, gu.ID)) {
			gitMovedRedirect(w, r, moved)
			return nil, nil, nil, false
		}
	}
	if gu == nil {
		gitAuthChallenge(w)
	} else {
		http.Error(w, "repository not found", http.StatusNotFound)
	}
	return nil, nil, nil, false
}

func isUploadPackRequest(r *http.Request) bool {
	switch {
	case strings.HasSuffix(r.URL.Path, "/info/refs"):
		return r.URL.Query().Get("service") == "git-upload-pack"
	case strings.HasSuffix(r.URL.Path, "/git-upload-pack"):
		return true
	}
	return false
}

// gitJobTokenRepo authorises a runner's per-job token: fetch from the one repo its Job runs in, nothing else. The
// token bypasses user permissions on purpose, since the Job's triggering user may be gone, so every other path
// (push, another repo) must be refused here. A repo other than the Job's looks missing, as an unreadable one does.
func (h *Handler) gitJobTokenRepo(w http.ResponseWriter, r *http.Request, owner, repoName, token string) (*model.Repository, *service.JobToken, bool) {
	if !isUploadPackRequest(r) {
		http.Error(w, "a job token can only fetch", http.StatusForbidden)
		return nil, nil, false
	}
	jt, err := h.Services.CIRunner.VerifyJobToken(r.Context(), token)
	if errors.Is(err, service.ErrRunnerUnauthorized) {
		gitAuthChallenge(w)
		return nil, nil, false
	}
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return nil, nil, false
	}
	repo, err := h.Services.Repo.Get(r.Context(), owner, repoName)
	if err != nil || repo.ID != jt.CloneRepoID {
		http.Error(w, "repository not found", http.StatusNotFound)
		return nil, nil, false
	}
	return repo, jt, true
}

// info/refs is a GET, so 301 lets git rebase its remote onto the new URL; the POSTs get 308 so the body is replayed.
func gitMovedRedirect(w http.ResponseWriter, r *http.Request, moved *model.Repository) {
	parts := strings.SplitN(strings.TrimPrefix(r.URL.EscapedPath(), "/"), "/", 3)
	if len(parts) != 3 {
		http.Error(w, "repository not found", http.StatusNotFound)
		return
	}
	loc := "/" + url.PathEscape(moved.OwnerName) + "/" + url.PathEscape(moved.Name)
	if strings.HasSuffix(parts[1], ".git") {
		loc += ".git"
	}
	loc += "/" + parts[2]
	if r.URL.RawQuery != "" {
		loc += "?" + r.URL.RawQuery
	}
	code := http.StatusPermanentRedirect
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		code = http.StatusMovedPermanently
	}
	http.Redirect(w, r, loc, code)
}

// A reader gets a 403, not a 401, so git's credential helper keeps their credential.
func (h *Handler) gitCanPush(w http.ResponseWriter, r *http.Request, repo *model.Repository, gu *gitUser) bool {
	switch {
	case gu == nil:
		gitAuthChallenge(w)
	case !h.Services.Repo.CanWrite(r.Context(), repo, gu.ID) && !h.Services.HeadGrant.Any(r.Context(), repo, gu.ID):
		http.Error(w, h.Services.Contribution.WriteRefusal(r.Context(), repo, gu.ID), http.StatusForbidden)
	default:
		if err := service.CheckContentWritable(repo); err != nil {
			http.Error(w, service.PushRefusal(err), http.StatusForbidden)
			return false
		}
		return true
	}
	return false
}

func (h *Handler) gitRefView(w http.ResponseWriter, r *http.Request, repo *model.Repository, gu *gitUser, job *service.JobToken) (service.RefView, bool) {
	var refs service.RefView
	var err error
	switch {
	case job != nil:
		refs, err = h.Services.RefAccess.JobView(r.Context(), repo, job)
	case gu != nil:
		refs, err = h.Services.HeadGrant.TransportView(r.Context(), repo, gu.ID)
	default:
		refs, err = h.Services.RefAccess.PublicView(r.Context(), repo)
	}
	if err != nil {
		slog.Error("git-http: ref view", "repo_id", repo.ID, "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return service.RefView{}, false
	}
	return refs, true
}

func (h *Handler) GitInfoRefs(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := strings.TrimSuffix(chi.URLParam(r, "repo"), ".git")

	svc := r.URL.Query().Get("service")
	if svc != "git-upload-pack" && svc != "git-receive-pack" {
		http.Error(w, "invalid service", http.StatusBadRequest)
		return
	}

	repo, gu, job, ok := h.gitReadableRepo(w, r, owner, repoName)
	if !ok {
		return
	}
	if svc == "git-receive-pack" && !h.gitCanPush(w, r, repo, gu) {
		return
	}
	refs, ok := h.gitRefView(w, r, repo, gu, job)
	if !ok {
		return
	}
	liftDeadlines(w)

	repoPath, err := service.RepoDir(h.Cfg.Git.ReposRoot, owner, repoName+".git")
	if err != nil {
		http.Error(w, "repository not found", http.StatusNotFound)
		return
	}
	gitRepo, err := gogit.PlainOpen(repoPath)
	if err != nil {
		http.Error(w, "failed to open repository", http.StatusInternalServerError)
		return
	}

	ep, err := transport.NewEndpoint("/")
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	st, sees := refs.Transport(r.Context(), gitRepo)
	srv := gittransport.NewServer(st, gittransport.Hooks{SeesCommit: sees})

	w.Header().Set("Content-Type", fmt.Sprintf("application/x-git-%s-advertisement", strings.TrimPrefix(svc, "git-")))

	// Smart-HTTP preamble required before the advertisement.
	pe := pktline.NewEncoder(w)
	if err := pe.Encodef("# service=%s\n", svc); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if err := pe.Flush(); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	if svc == "git-upload-pack" {
		sess, err := srv.NewUploadPackSession(ep, nil)
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		ar, err := sess.AdvertisedReferences()
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		ar.Encode(w) //nolint:errcheck
	} else {
		sess, err := srv.NewReceivePackSession(ep, nil)
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		ar, err := sess.AdvertisedReferences()
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		ar.Encode(w) //nolint:errcheck
	}
}

func (h *Handler) GitUploadPack(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := strings.TrimSuffix(chi.URLParam(r, "repo"), ".git")

	repo, gu, job, ok := h.gitReadableRepo(w, r, owner, repoName)
	if !ok {
		return
	}
	refs, ok := h.gitRefView(w, r, repo, gu, job)
	if !ok {
		return
	}

	repoPath, err := service.RepoDir(h.Cfg.Git.ReposRoot, owner, repoName+".git")
	if err != nil {
		http.Error(w, "repository not found", http.StatusNotFound)
		return
	}
	gitRepo, err := gogit.PlainOpen(repoPath)
	if err != nil {
		http.Error(w, "failed to open repository", http.StatusInternalServerError)
		return
	}

	var sent *gittransport.CountingWriter
	exchanged := false
	defer func() {
		var n int64
		if sent != nil {
			n = sent.Bytes()
		}
		metrics.GitOp("http", "upload-pack", exchanged, n)
	}()

	body := io.Reader(r.Body)
	if r.Header.Get("Content-Encoding") == "gzip" {
		gr, err := gzip.NewReader(body)
		if err != nil {
			http.Error(w, "failed to decompress", http.StatusBadRequest)
			return
		}
		defer func() { _ = gr.Close() }()
		body = gr
	}

	ep, err := transport.NewEndpoint("/")
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	st, sees := refs.Transport(r.Context(), gitRepo)
	sess, err := gittransport.NewServer(st, gittransport.Hooks{SeesCommit: sees}).NewUploadPackSession(ep, nil)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	// AdvertisedReferences must be called to initialise session capabilities
	if _, err := sess.AdvertisedReferences(); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	req := packp.NewUploadPackRequest()
	if err := req.Decode(body); err != nil {
		http.Error(w, "failed to decode request", http.StatusBadRequest)
		return
	}
	// Lifted only now: the request is small, so reading it under the server's deadline stops a reader that never
	// finishes it. A read deadline left in place would cancel r.Context() mid-pack once it passed.
	liftDeadlines(w)

	resp, err := sess.UploadPack(r.Context(), req)
	if err != nil {
		slog.Error("git-http: upload-pack failed", "owner", owner, "repo", repoName, "error", err)
		http.Error(w, "upload-pack failed", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/x-git-upload-pack-result")
	sent = gittransport.NewCountingWriter(w)
	if err := resp.Encode(sent); err != nil {
		return
	}
	exchanged = true
}

func (h *Handler) GitReceivePack(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := strings.TrimSuffix(chi.URLParam(r, "repo"), ".git")

	repo, gu, job, ok := h.gitReadableRepo(w, r, owner, repoName)
	if !ok || !h.gitCanPush(w, r, repo, gu) {
		return
	}
	r = r.WithContext(requester.WithUser(r.Context(), gu.ID))
	refs, ok := h.gitRefView(w, r, repo, gu, job)
	if !ok {
		return
	}
	liftDeadlines(w)

	repoPath, err := service.RepoDir(h.Cfg.Git.ReposRoot, owner, repoName+".git")
	if err != nil {
		http.Error(w, "repository not found", http.StatusNotFound)
		return
	}
	gitRepo, err := gogit.PlainOpen(repoPath)
	if err != nil {
		http.Error(w, "failed to open repository", http.StatusInternalServerError)
		return
	}

	var counter *gittransport.ByteCounter
	exchanged, probe := false, false
	defer func() {
		if probe {
			return
		}
		var n int64
		if counter != nil {
			n = counter.Bytes()
		}
		metrics.GitOp("http", "receive-pack", exchanged, n)
	}()

	body := io.ReadCloser(r.Body)
	if r.Header.Get("Content-Encoding") == "gzip" {
		gr, err := gzip.NewReader(r.Body)
		if err != nil {
			http.Error(w, "failed to decompress", http.StatusBadRequest)
			return
		}
		defer func() { _ = gr.Close() }()
		body = io.NopCloser(gr)
	}

	buffered := bufio.NewReader(body)
	if gittransport.IsFlushOnly(buffered) {
		probe = true
		w.Header().Set("Content-Type", "application/x-git-receive-pack-result")
		w.WriteHeader(http.StatusOK)
		return
	}

	// Cap pack size after decompression, so the limit also bounds a gzip bomb.
	limiter := gittransport.NewLimitedReadCloser(io.NopCloser(buffered), h.Cfg.Git.MaxPackBytes)
	counter = gittransport.NewByteCounter(limiter)
	body = counter

	ep, err := transport.NewEndpoint("/")
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	vet := h.Services.PushVet.Begin(r.Context(), repo, gitRepo, gu.ID, refs)
	sess, err := vet.Server().NewReceivePackSession(ep, nil)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	// AdvertisedReferences must be called to initialise session capabilities
	if _, err := sess.AdvertisedReferences(); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	req := packp.NewReferenceUpdateRequest()
	if err := req.Decode(body); err != nil {
		http.Error(w, "failed to decode request", http.StatusBadRequest)
		return
	}

	// go-git rejects empty command lists; treat as up-to-date.
	if len(req.Commands) == 0 {
		exchanged = true
		w.Header().Set("Content-Type", "application/x-git-receive-pack-result")
		w.WriteHeader(http.StatusOK)
		return
	}

	options, err := gittransport.ReadPushOptions(req)
	if err != nil {
		http.Error(w, "failed to read push options", http.StatusBadRequest)
		return
	}
	vet.Options(options)
	vet.Expect(req.Commands)
	quotaRefusal, err := h.Services.Quota.CapPush(r.Context(), repo, req.Commands, limiter)
	if err != nil {
		slog.Error("git-http: check storage quota", "owner", owner, "repo", repoName, "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	start := time.Now()
	status, err := sess.ReceivePack(r.Context(), req)
	if err != nil {
		if limiter.Exceeded() && quotaRefusal != nil {
			slog.Warn("git-http: receive-pack rejected: storage quota",
				"owner", owner, "repo", repoName, "quota_bytes", quotaRefusal.Limit)
			http.Error(w, quotaRefusal.Error(), http.StatusRequestEntityTooLarge)
			return
		}
		if limiter.Exceeded() {
			slog.Warn("git-http: receive-pack rejected: pack too large",
				"owner", owner, "repo", repoName, "limit_bytes", h.Cfg.Git.MaxPackBytes)
			http.Error(w, "pack exceeds maximum allowed size", http.StatusRequestEntityTooLarge)
			return
		}
		if errors.Is(err, service.ErrQuotaReached) {
			slog.Warn("git-http: receive-pack rejected: storage quota", "owner", owner, "repo", repoName, "reason", err)
			http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
			return
		}
		var limit *gittransport.PackLimitError
		if errors.As(err, &limit) {
			slog.Warn("git-http: receive-pack rejected: object limit",
				"owner", owner, "repo", repoName, "limit_bytes", limit.Limit, "reason", err)
			// git shows the reason only from a status, and reads it only once it has sent the whole pack.
			_, _ = io.Copy(io.Discard, body)
			w.Header().Set("Content-Type", "application/x-git-receive-pack-result")
			_ = gittransport.WriteStatus(w, req.Capabilities, status, vet.Messages())
			return
		}
		slog.Error("git-http: receive-pack failed", "owner", owner, "repo", repoName, "error", err)
		http.Error(w, "receive-pack failed: "+err.Error(), http.StatusInternalServerError)
		return
	}
	exchanged = true
	refsOK, refsFailed := gittransport.CountRefStatus(status)
	slog.Info("git-http: receive-pack complete",
		"owner", owner,
		"repo", repoName,
		"pusher", gu.Username,
		"commands", len(req.Commands),
		"refs_ok", refsOK,
		"refs_failed", refsFailed,
		"pack_bytes", counter.Bytes(),
		"duration_ms", time.Since(start).Milliseconds(),
	)

	w.Header().Set("Content-Type", "application/x-git-receive-pack-result")
	_ = gittransport.WriteStatus(w, req.Capabilities, status, vet.Messages())

	// Run side effects only for refs go-git applied — a per-ref failure
	// surfaces in status, not as a ReceivePack error.
	commands := gittransport.AppliedCommands(status, req.Commands)

	h.Services.Push.AfterPush(repo, gitRepo,
		service.CloseActor{UserID: gu.ID, Username: gu.Username, Targets: gu.Targets, Grants: vet.Grants()}, commands, vet.Scan(), vet.PrivateRefs())
}
