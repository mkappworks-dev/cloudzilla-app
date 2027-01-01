package ssh

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"strings"
	"time"

	"github.com/gliderlabs/ssh"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/gittransport"
	"github.com/mkappworks-dev/cloudzilla-app/internal/metrics"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/requester"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	gossh "golang.org/x/crypto/ssh"
)

// Resets on any transfer, so it bounds slow-loris connections without cutting an active push.
const sshIdleTimeout = 60 * time.Second

type Server struct {
	cfg      config.GitConfig
	services *service.Services
	srv      *ssh.Server
}

func New(cfg config.GitConfig, services *service.Services) *Server {
	s := &Server{
		cfg:      cfg,
		services: services,
	}

	hostKey, err := s.loadOrGenerateHostKey()
	if err != nil {
		panic(fmt.Sprintf("failed to load/generate host key: %v", err))
	}

	s.srv = &ssh.Server{
		Addr:             fmt.Sprintf(":%d", cfg.SSHPort),
		Handler:          s.sessionHandler,
		PublicKeyHandler: s.publicKeyHandler,
		HostSigners:      []ssh.Signer{hostKey},
		IdleTimeout:      sshIdleTimeout,
		MaxTimeout:       cfg.SSHMaxSession,
	}

	return s
}

func (s *Server) ListenAndServe() error {
	return s.srv.ListenAndServe()
}

func (s *Server) Shutdown(ctx context.Context) error {
	return s.srv.Close()
}

func (s *Server) loadOrGenerateHostKey() (ssh.Signer, error) {
	keyPath := s.cfg.SSHHostKey

	keyData, err := os.ReadFile(keyPath)
	if err == nil {
		signer, err := gossh.ParsePrivateKey(keyData)
		if err == nil {
			return signer, nil
		}
	}

	_, privKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate ed25519 key: %w", err)
	}

	privKeyBlock, err := gossh.MarshalPrivateKey(privKey, "")
	if err != nil {
		return nil, fmt.Errorf("marshal private key: %w", err)
	}

	privKeyBytes := pem.EncodeToMemory(privKeyBlock)

	if err := os.WriteFile(keyPath, privKeyBytes, 0600); err != nil {
		return nil, fmt.Errorf("write key file: %w", err)
	}

	signer, err := gossh.NewSignerFromKey(privKey)
	if err != nil {
		return nil, fmt.Errorf("create signer: %w", err)
	}

	return signer, nil
}

func (s *Server) publicKeyHandler(ctx ssh.Context, key ssh.PublicKey) bool {
	if !s.addressAllowed(ctx) {
		return false
	}
	gosshKey, err := gossh.ParsePublicKey(key.Marshal())
	if err != nil {
		return false
	}

	user, err := s.services.SSHKey.AuthenticatePublicKey(ctx, gosshKey)
	if err == nil {
		ctx.SetValue("cloudzilla_user", user)
		return true
	}
	// The same key may also be registered as a deploy key, which mustn't let a suspended owner back in.
	if errors.Is(err, service.ErrAccountSuspended) {
		return false
	}

	dk, err := s.services.DeployKey.AuthenticatePublicKey(ctx, gosshKey)
	if err == nil {
		keyID := dk.ID
		concurrency.Go("deploy_key.update_last_used", func() {
			bg, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := s.services.DeployKey.UpdateLastUsed(bg, keyID); err != nil {
				slog.Warn("deploy key last_used update failed", "key_id", keyID, "error", err)
			}
		})
		ctx.SetValue("cloudzilla_deploy_key", dk)
		return true
	}

	return false
}

// There is no PROXY protocol support, so behind a TCP proxy this is the proxy's address.
func (s *Server) addressAllowed(ctx ssh.Context) bool {
	var addr netip.Addr
	if tcp, ok := ctx.RemoteAddr().(*net.TCPAddr); ok {
		addr = tcp.AddrPort().Addr()
	}
	ok, err := s.services.IPGate.Allows(ctx, addr)
	if err != nil {
		return false
	}
	if !ok {
		slog.Warn("ip allowlist refused an SSH key", "remote", ctx.RemoteAddr().String(), "user", ctx.User())
	}
	return ok
}

func (s *Server) sessionHandler(session ssh.Session) {
	cmd := session.Command()
	if len(cmd) == 0 {
		exitWithError(session, "no git command provided\n")
		return
	}

	gitCmd := cmd[0]
	if gitCmd == "git-lfs-authenticate" {
		s.lfsAuthenticate(session, cmd[1:])
		return
	}
	// git-lfs tries git-lfs-transfer first and falls back to git-lfs-authenticate on any failure.
	if gitCmd != "git-upload-pack" && gitCmd != "git-receive-pack" {
		exitWithError(session, "unsupported git command: %s\n", gitCmd)
		return
	}

	var repoPath string
	if len(cmd) > 1 {
		repoPath = cmd[1]
		repoPath = strings.Trim(repoPath, "'\"")
		if !strings.HasSuffix(repoPath, ".git") {
			repoPath = repoPath + ".git"
		}
	} else {
		exitWithError(session, "git command requires repository path\n")
		return
	}

	userVal := session.Context().Value("cloudzilla_user")
	dkVal := session.Context().Value("cloudzilla_deploy_key")

	if userVal == nil && dkVal == nil {
		exitWithError(session, "authentication required\n")
		return
	}

	pathParts := strings.Trim(repoPath, "/")
	pathParts = strings.TrimSuffix(pathParts, ".git")
	parts := strings.Split(pathParts, "/")
	if len(parts) != 2 {
		exitWithError(session, "invalid repository path format\n")
		return
	}

	owner, repoName := parts[0], parts[1]

	ctx := session.Context()
	repo, err := s.services.Repo.Get(ctx, owner, repoName)
	moved := false
	if err != nil {
		repo, err = s.services.Repo.ResolveAlias(ctx, owner, repoName)
		moved = true
	}
	if err != nil || !s.canSee(ctx, repo, userVal, dkVal) && !s.maintains(ctx, repo, userVal) {
		exitWithError(session, "repository not found\n")
		return
	}
	// Everything below, including the disk path and log lines, uses the repo's real path.
	owner, repoName = repo.OwnerName, repo.Name

	var pusherName string
	var pusherID int64

	if dkVal != nil {
		dk := dkVal.(*model.DeployKey)

		if repo.ID != dk.RepoID {
			exitWithError(session, "deploy key not authorized for this repository\n")
			return
		}

		// deploy_keys records no creator, so a personal repo's owner is the only
		// person a key can be traced to; a suspended owner could otherwise keep pushing.
		if repo.OwnerID != 0 {
			if owner, err := s.services.User.GetByID(ctx, repo.OwnerID); err != nil || owner.Suspended() {
				exitWithError(session, "repository owner's account is suspended\n")
				return
			}
		}

		if gitCmd == "git-receive-pack" && dk.ReadOnly {
			exitWithError(session, "deploy key is read-only\n")
			return
		}
	} else {
		user := userVal.(*model.User)
		pusherName = user.Username
		pusherID = user.ID

		if gitCmd == "git-receive-pack" && !s.services.Repo.CanWrite(ctx, repo, user.ID) && !s.maintains(ctx, repo, user) {
			exitWithError(session, "%s\n", s.services.Contribution.WriteRefusal(ctx, repo, user.ID))
			return
		}
	}

	if gitCmd == "git-receive-pack" {
		if err := service.CheckContentWritable(repo); err != nil {
			exitWithError(session, "%s\n", service.PushRefusal(err))
			return
		}
	}

	diskRepoPath, err := service.RepoDir(s.cfg.ReposRoot, owner, repoName+".git")
	if err != nil {
		exitWithError(session, "repository not found\n")
		return
	}
	gitRepo, err := gogit.PlainOpen(diskRepoPath)
	if err != nil {
		exitWithError(session, "failed to open repository\n")
		return
	}

	if moved {
		_, _ = fmt.Fprintf(session.Stderr(), "warning: repository moved to %s/%s; update your remote\n", owner, repoName)
	}

	var refs service.RefView
	if pusherID != 0 {
		refs, err = s.services.HeadGrant.TransportView(ctx, repo, pusherID)
	} else {
		refs, err = s.services.RefAccess.PublicView(ctx, repo)
	}
	if err != nil {
		slog.Error("ssh: ref view", "repo_id", repo.ID, "error", err)
		exitWithError(session, "internal error\n")
		return
	}
	from := requester.Requester{UserID: pusherID, UserAgent: session.Context().ClientVersion()}
	if tcp, ok := session.RemoteAddr().(*net.TCPAddr); ok {
		from.IP = tcp.AddrPort().Addr().Unmap().String()
	}
	vet := s.services.PushVet.Begin(requester.With(ctx, from), repo, gitRepo, pusherID, refs)
	commands, err := s.execGitService(session, gitCmd, repo, gitRepo, vet, owner, repoName, pusherName)
	if err != nil {
		exitWithError(session, "error: %v\n", err)
		return
	}

	if gitCmd == "git-receive-pack" {
		s.services.Push.AfterPush(repo, gitRepo, service.CloseActor{UserID: pusherID, Username: pusherName, Grants: vet.Grants()}, commands, vet.Scan(), vet.PrivateRefs())
	}

	_ = session.Exit(0)
}

// Anyone who can't read the repo, and holds no deploy key for it, is told it doesn't exist, so a private repo's
// existence isn't confirmed.
func (s *Server) canSee(ctx context.Context, repo *model.Repository, userVal, dkVal any) bool {
	if dkVal != nil {
		return repo.ID == dkVal.(*model.DeployKey).RepoID || s.services.Repo.CanRead(ctx, repo, nil)
	}
	return s.services.Repo.CanRead(ctx, repo, &userVal.(*model.User).ID)
}

// maintains stays out of canSee, which also opens Git LFS.
func (s *Server) maintains(ctx context.Context, repo *model.Repository, userVal any) bool {
	user, ok := userVal.(*model.User)
	return ok && s.services.HeadGrant.Any(ctx, repo, user.ID)
}

// Uses stderr, which git prints as-is: stdout carries the pack protocol, where git would read the message's first four
// bytes as a pkt-line length. Write and Exit fail only once the client has gone, so their errors are dropped.
func exitWithError(session ssh.Session, format string, args ...any) {
	_, _ = fmt.Fprintf(session.Stderr(), format, args...)
	_ = session.Exit(1)
}

// The commands are the ones go-git applied (non-nil only for git-receive-pack).
func (s *Server) execGitService(session ssh.Session, svc string, repo *model.Repository, gitRepo *gogit.Repository, vet *service.PushVet, ownerName, repoName, pusherName string) (applied []*packp.Command, err error) {
	var transferred func() int64
	defer func() {
		var n int64
		if transferred != nil {
			n = transferred()
		}
		metrics.GitOp("ssh", strings.TrimPrefix(svc, "git-"), err == nil, n)
	}()

	ep, err := transport.NewEndpoint("/")
	if err != nil {
		return nil, fmt.Errorf("create endpoint: %w", err)
	}

	srv := vet.Server()

	if svc == "git-upload-pack" {
		sess, err := srv.NewUploadPackSession(ep, nil)
		if err != nil {
			return nil, fmt.Errorf("create upload pack session: %w", err)
		}

		ar, err := sess.AdvertisedReferences()
		if err != nil {
			return nil, fmt.Errorf("get advertised references: %w", err)
		}

		var buf bytes.Buffer
		if err := ar.Encode(&buf); err != nil {
			return nil, fmt.Errorf("encode advertised refs: %w", err)
		}
		if _, err := buf.WriteTo(session); err != nil {
			return nil, fmt.Errorf("write advertised refs: %w", err)
		}

		in := bufio.NewReader(session)
		if gittransport.IsFlushOnly(in) {
			return nil, nil
		}
		req := packp.NewUploadPackRequest()
		if err := req.Decode(in); err != nil {
			return nil, fmt.Errorf("decode upload-pack request: %w", err)
		}

		resp, err := sess.UploadPack(session.Context(), req)
		if err != nil {
			return nil, fmt.Errorf("upload-pack: %w", err)
		}

		sent := gittransport.NewCountingWriter(session)
		transferred = sent.Bytes
		if err := resp.Encode(sent); err != nil {
			return nil, fmt.Errorf("encode upload-pack response: %w", err)
		}

		return nil, nil

	} else {
		sess, err := srv.NewReceivePackSession(ep, nil)
		if err != nil {
			return nil, fmt.Errorf("create receive pack session: %w", err)
		}

		ar, err := sess.AdvertisedReferences()
		if err != nil {
			return nil, fmt.Errorf("get advertised references: %w", err)
		}

		var buf bytes.Buffer
		if err := ar.Encode(&buf); err != nil {
			return nil, fmt.Errorf("encode advertised refs: %w", err)
		}
		if _, err := buf.WriteTo(session); err != nil {
			return nil, fmt.Errorf("write advertised refs: %w", err)
		}

		// Nothing reading the request may close the session: go-git closes
		// the packfile reader after ingestion, and sessionHandler still
		// writes the status and the exit code.
		// The limiter sits over the buffer, not under it: a buffer that read
		// ahead would count pack bytes before the quota cap is set.
		watch := &readWatch{r: session}
		in := bufio.NewReader(watch)
		limiter := gittransport.NewLimitedReadCloser(io.NopCloser(in), s.cfg.MaxPackBytes)
		counter := gittransport.NewByteCounter(limiter)
		transferred = counter.Bytes
		if gittransport.IsFlushOnly(in) {
			return nil, nil
		}

		req := packp.NewReferenceUpdateRequest()
		if err := req.Decode(counter); err != nil {
			return nil, fmt.Errorf("decode receive-pack request: %w", err)
		}

		options, err := gittransport.ReadPushOptions(req)
		if err != nil {
			return nil, fmt.Errorf("read push options: %w", err)
		}
		vet.Options(options)
		vet.Expect(req.Commands)
		quotaRefusal, err := s.services.Quota.CapPush(session.Context(), repo, req.Commands, limiter)
		if err != nil {
			return nil, fmt.Errorf("check storage quota: %w", err)
		}

		start := time.Now()
		stop := keepAlive(session, watch, s.srv.IdleTimeout/3)
		status, err := sess.ReceivePack(session.Context(), req)
		stop()
		if err != nil {
			if limiter.Exceeded() && quotaRefusal != nil {
				slog.Warn("ssh: receive-pack rejected: storage quota", "owner", ownerName, "repo", repoName, "quota", quotaRefusal.Limit)
				return nil, quotaRefusal
			}
			if limiter.Exceeded() {
				return nil, fmt.Errorf("pack exceeds maximum allowed size (%d bytes)", s.cfg.MaxPackBytes)
			}
			if errors.Is(err, service.ErrQuotaReached) {
				slog.Warn("ssh: receive-pack rejected: storage quota", "owner", ownerName, "repo", repoName, "reason", err)
				return nil, err
			}
			return nil, fmt.Errorf("receive-pack: %w", err)
		}
		refsOK, refsFailed := gittransport.CountRefStatus(status)
		slog.Info("ssh: receive-pack complete",
			"owner", ownerName,
			"repo", repoName,
			"pusher", pusherName,
			"commands", len(req.Commands),
			"refs_ok", refsOK,
			"refs_failed", refsFailed,
			"pack_bytes", counter.Bytes(),
			"duration_ms", time.Since(start).Milliseconds(),
		)

		if err := gittransport.WriteStatus(session, req.Capabilities, status, vet.Messages()); err != nil {
			return nil, fmt.Errorf("encode receive-pack status: %w", err)
		}

		return gittransport.AppliedCommands(status, req.Commands), nil
	}
}
